package analyzer

import (
	"fmt"
	"strings"

	"owift/internal/ast"
	"owift/internal/bridge"
	"owift/internal/diagnostic"
	"owift/internal/token"
	"owift/internal/util"
)

// Result holds the analyzed program state for codegen.
type Result struct {
	Modules *util.OrderedMap[string, *ModuleInfo]
}

// Checker performs semantic analysis across one or more Owift modules.
type Checker struct {
	diags   *diagnostic.Bag
	bridge  *bridge.Registry
	modules *util.OrderedMap[string, *ModuleInfo]
}

// NewChecker creates a semantic Checker.
func NewChecker(diags *diagnostic.Bag, reg *bridge.Registry) *Checker {
	if diags == nil {
		diags = diagnostic.NewBag()
	}
	if reg == nil {
		reg = bridge.NewRegistry("12.0", "10.9")
		bridge.ApplyBuiltins(reg)
	}
	return &Checker{
		diags:   diags,
		bridge:  reg,
		modules: util.NewOrderedMap[string, *ModuleInfo](),
	}
}

// CheckFiles analyzes a list of parsed files (single or multi-module).
func (c *Checker) CheckFiles(files []*ast.File) *Result {
	// Pass 1: Register modules & detect normalized module name collisions
	for _, f := range files {
		modName := DeriveModuleName(f.Path)
		if existing, exists := c.modules.Get(modName); exists {
			c.diags.Errorf(f.Span(), "normalized module name %q collides with %q", modName, existing.RelPath)
			continue
		}
		mod := &ModuleInfo{
			Name:    modName,
			RelPath: f.Path,
			File:    f,
			Scope:   NewScope(nil),
			Aliases: make(map[string]string),
		}
		c.modules.Set(modName, mod)
		c.collectTopLevel(mod)
	}

	// Pass 2: Validate imports, module aliases, and import DAG
	multiModule := c.modules.Len() > 1
	c.modules.Range(func(_ string, mod *ModuleInfo) bool {
		c.checkImports(mod, multiModule)
		return true
	})
	for _, cycle := range CheckModuleDAG(c.modules) {
		c.diags.Errorf(token.Pos{}, "%s", cycle)
	}

	// Pass 3: Detailed semantic checks per module
	c.modules.Range(func(_ string, mod *ModuleInfo) bool {
		c.checkModule(mod)
		return true
	})

	return &Result{Modules: c.modules}
}

func (c *Checker) collectTopLevel(mod *ModuleInfo) {
	define := func(sym *Symbol) {
		if existing, ok := mod.Scope.Define(sym); !ok {
			c.diags.Errorf(sym.Pos, "duplicate symbol %q in module %q (previously declared at %s)", sym.Name, mod.Name, existing.Pos.String())
		}
	}

	for _, d := range mod.File.Decls {
		switch n := d.(type) {
		case *ast.ImportDecl:
			target := ImportPathToModule(n.Path)
			mod.Imports = append(mod.Imports, target)
			if n.Alias != "" {
				if _, dup := mod.Aliases[n.Alias]; dup {
					c.diags.Errorf(n.AliasPos, "alias '%s' is already declared in this file", n.Alias)
				} else {
					mod.Aliases[n.Alias] = target
				}
			}
		case *ast.FuncDecl:
			define(&Symbol{Name: n.Name, Kind: SymFunc, Exported: n.Exported, NoARC: n.NoARC, Type: n.ReturnType, Decl: n, Pos: n.NamePos})
		case *ast.ClassDecl:
			define(&Symbol{Name: n.Name, Kind: SymClass, Exported: n.Exported, Decl: n, Pos: n.NamePos})
		case *ast.ObjectDecl:
			define(&Symbol{Name: n.Name, Kind: SymObject, Exported: n.Exported, Decl: n, Pos: n.NamePos})
		case *ast.ProtocolDecl:
			define(&Symbol{Name: n.Name, Kind: SymProtocol, Exported: n.Exported, Decl: n, Pos: n.NamePos})
		case *ast.EnumDecl:
			define(&Symbol{Name: n.Name, Kind: SymEnum, Exported: n.Exported, Decl: n, Pos: n.NamePos})
		case *ast.VarDecl:
			define(&Symbol{Name: n.Name, Kind: SymVar, Exported: n.Exported, IsLet: n.IsLet, Type: n.Type, Decl: n, Pos: n.NamePos})
		case *ast.ExternFuncDecl:
			define(&Symbol{Name: n.Name, Kind: SymExternFunc, Exported: n.Exported, NoARC: true, Type: n.ReturnType, Decl: n, Pos: n.NamePos})
		}
	}
}

func (c *Checker) checkImports(mod *ModuleInfo, verifyMissing bool) {
	// Check alias vs top-level symbol collisions (Module Alias Spec §4.3)
	mod.Scope.Symbols.Range(func(name string, sym *Symbol) bool {
		if _, isAlias := mod.Aliases[name]; isAlias {
			c.diags.Errorf(sym.Pos, "name '%s' conflicts with module alias '%s'", name, name)
		}
		return true
	})

	if verifyMissing {
		for _, d := range mod.File.Decls {
			imp, ok := d.(*ast.ImportDecl)
			if !ok {
				continue
			}
			target := ImportPathToModule(imp.Path)
			if !c.modules.Has(target) {
				c.diags.Errorf(imp.Pos, "module '%s' not found", strings.Join(imp.Path, "."))
			}
		}
	}
}

func (c *Checker) checkModule(mod *ModuleInfo) {
	for _, d := range mod.File.Decls {
		switch n := d.(type) {
		case *ast.ObjectDecl:
			c.checkObjectDecl(mod, n)
		case *ast.ClassDecl:
			c.checkClassDecl(mod, n)
		case *ast.ProtocolDecl:
			c.checkProtocolDecl(mod, n)
		case *ast.FuncDecl:
			c.checkFuncDecl(mod, n, false, n.NoARC)
		}
	}
}

// checkObjectDecl enforces SPEC §4.3: 100% pure POD object (no ARC in fields or methods).
func (c *Checker) checkObjectDecl(mod *ModuleInfo, obj *ast.ObjectDecl) {
	memberNames := make(map[string]token.Pos)
	for _, m := range obj.Members {
		switch mem := m.(type) {
		case *ast.VarDecl:
			if prev, dup := memberNames[mem.Name]; dup {
				c.diags.Errorf(mem.NamePos, "duplicate member %q in object %q (previously declared at %s)", mem.Name, obj.Name, prev.String())
			}
			memberNames[mem.Name] = mem.NamePos
			if mem.Type != nil && c.typeContainsARC(mod, mem.Type) {
				c.diags.ErrorWithHint(
					mem.NamePos,
					fmt.Sprintf("object '%s' field '%s' cannot hold ARC type", obj.Name, mem.Name),
					"object is a 100% pure POD value type; use 'class' for ARC fields",
				)
			}
		case *ast.FuncDecl:
			if prev, dup := memberNames[mem.Name]; dup {
				c.diags.Errorf(mem.NamePos, "duplicate member %q in object %q (previously declared at %s)", mem.Name, obj.Name, prev.String())
			}
			memberNames[mem.Name] = mem.NamePos
			if mem.ReturnType != nil && c.typeContainsARC(mod, mem.ReturnType) {
				c.diags.ErrorWithHint(
					mem.NamePos,
					fmt.Sprintf("object '%s' method '%s' cannot return ARC type", obj.Name, mem.Name),
					"object methods must remain 100% pure POD",
				)
			}
			for _, p := range mem.Params {
				if p.Type != nil && c.typeContainsARC(mod, p.Type) {
					c.diags.Errorf(p.Pos, "object '%s' method '%s' parameter '%s' cannot be ARC type", obj.Name, mem.Name, p.Name)
				}
			}
			c.checkFuncDecl(mod, mem, true, mem.NoARC)
		}
	}
}

// checkClassDecl enforces single inheritance, override rules, and protocol conformance (SPEC §4.2).
func (c *Checker) checkClassDecl(mod *ModuleInfo, cls *ast.ClassDecl) {
	var superName string
	var protocols []string

	for _, base := range cls.Bases {
		if c.isProtocol(mod, base) {
			protocols = append(protocols, base)
		} else {
			if superName != "" {
				c.diags.ErrorWithHint(
					cls.NamePos,
					fmt.Sprintf("class '%s' cannot inherit multiple classes ('%s' and '%s')", cls.Name, superName, base),
					"Owift supports single class inheritance plus multiple protocols",
				)
			} else {
				superName = base
			}
		}
	}

	// Collect class member names & check duplicates
	memberMethods := make(map[string]*ast.FuncDecl)
	memberNames := make(map[string]token.Pos)
	for _, m := range cls.Members {
		switch mem := m.(type) {
		case *ast.VarDecl:
			if prev, dup := memberNames[mem.Name]; dup {
				c.diags.Errorf(mem.NamePos, "duplicate member %q in class %q (previously declared at %s)", mem.Name, cls.Name, prev.String())
			}
			memberNames[mem.Name] = mem.NamePos
		case *ast.FuncDecl:
			if prev, dup := memberNames[mem.Name]; dup {
				c.diags.Errorf(mem.NamePos, "duplicate member %q in class %q (previously declared at %s)", mem.Name, cls.Name, prev.String())
			}
			memberNames[mem.Name] = mem.NamePos
			memberMethods[mem.Name] = mem

			// Check override rules against user-defined superclass
			inSuper := c.superHasMethod(mod, superName, mem.Name)
			if inSuper && !mem.Override {
				c.diags.Errorf(mem.NamePos, "method '%s' overrides superclass method and must be marked 'override'", mem.Name)
			}
			if mem.Override && !inSuper && !c.cocoaOrProtoHasMethod(superName, protocols, mem.Name) {
				c.diags.Errorf(mem.NamePos, "method '%s' marked 'override' does not override any superclass method", mem.Name)
			}

			c.checkFuncDecl(mod, mem, false, mem.NoARC)
		case *ast.InitDecl:
			c.checkBlock(mod, mem.Body, false, mem.NoARC, NewScopeStack())
		case *ast.DeinitDecl:
			c.checkBlock(mod, mem.Body, false, false, NewScopeStack())
		}
	}

	// Check required methods of adopted user-defined protocols
	for _, pName := range protocols {
		if sym, ok := mod.Scope.Lookup(pName); ok && sym.Kind == SymProtocol {
			if pDecl, ok := sym.Decl.(*ast.ProtocolDecl); ok {
				for _, pm := range pDecl.Members {
					if reqFn, ok := pm.(*ast.FuncDecl); ok {
						if _, implemented := memberMethods[reqFn.Name]; !implemented {
							c.diags.Errorf(
								cls.NamePos,
								"class '%s' does not conform to protocol '%s': missing required method '%s'",
								cls.Name, pName, reqFn.Name,
							)
						}
					}
				}
			}
		}
	}
}

func (c *Checker) checkProtocolDecl(mod *ModuleInfo, proto *ast.ProtocolDecl) {
	seen := make(map[string]token.Pos)
	for _, m := range proto.Members {
		if fn, ok := m.(*ast.FuncDecl); ok {
			if prev, dup := seen[fn.Name]; dup {
				c.diags.Errorf(fn.NamePos, "duplicate method %q in protocol %q (previously declared at %s)", fn.Name, proto.Name, prev.String())
			}
			seen[fn.Name] = fn.NamePos
		}
	}
}

func (c *Checker) checkFuncDecl(mod *ModuleInfo, fn *ast.FuncDecl, inObject bool, inNoARC bool) {
	if inNoARC {
		if fn.ReturnType != nil && c.typeContainsARC(mod, fn.ReturnType) {
			c.diags.Errorf(fn.NamePos, "@noarc function '%s' cannot return ARC type", fn.Name)
		}
		for _, p := range fn.Params {
			if p.Type != nil && c.typeContainsARC(mod, p.Type) {
				c.diags.Errorf(p.Pos, "@noarc function '%s' parameter '%s' cannot be ARC type", fn.Name, p.Name)
			}
		}
	}
	for _, p := range fn.Params {
		if cs, ok := p.Type.(*ast.CSliceType); ok && c.typeContainsARC(mod, cs.Elem) {
			c.diags.Errorf(p.Pos, "@cSlice element type cannot contain ARC objects")
		}
		if cp, ok := p.Type.(*ast.CPtrType); ok && c.typeContainsARC(mod, cp.Elem) {
			c.diags.Errorf(p.Pos, "@cPtr element type cannot contain ARC objects")
		}
	}
	if fn.Body == nil {
		return
	}
	ss := NewScopeStack()
	for _, p := range fn.Params {
		if _, isAlias := mod.Aliases[p.Name]; isAlias {
			c.diags.Errorf(p.Pos, "name '%s' conflicts with module alias '%s'", p.Name, p.Name)
		}
		ss.Current().Define(&Symbol{Name: p.Name, Kind: SymVar, IsLet: !p.IsVar && !p.IsInout, IsInout: p.IsInout, Type: p.Type, Pos: p.Pos})
	}
	c.checkBlock(mod, fn.Body, inObject, inNoARC, ss)
}

func (c *Checker) checkBlock(mod *ModuleInfo, blk *ast.BlockStmt, inObject, inNoARC bool, ss *ScopeStack) {
	if blk == nil {
		return
	}
	ss.Push()
	defer ss.Pop()
	for _, s := range blk.Stmts {
		c.checkStmt(mod, s, inObject, inNoARC, ss)
	}
}

func (c *Checker) checkStmt(mod *ModuleInfo, stmt ast.Stmt, inObject, inNoARC bool, ss *ScopeStack) {
	switch s := stmt.(type) {
	case *ast.VarDecl:
		// Module alias collision check (Module Alias Spec §4.3)
		if _, isAlias := mod.Aliases[s.Name]; isAlias {
			c.diags.Errorf(s.NamePos, "name '%s' conflicts with module alias '%s'", s.Name, s.Name)
		}
		if existing, ok := ss.Current().Define(&Symbol{Name: s.Name, Kind: SymVar, IsLet: s.IsLet, Type: s.Type, Pos: s.NamePos}); !ok {
			c.diags.Errorf(s.NamePos, "duplicate local variable %q (previously declared at %s)", s.Name, existing.Pos.String())
		}
		if (inObject || inNoARC) && s.Type != nil && c.typeContainsARC(mod, s.Type) {
			ctx := "@noarc"
			if inObject {
				ctx = "object method"
			}
			c.diags.Errorf(s.NamePos, "ARC variable '%s' is forbidden inside %s", s.Name, ctx)
		}
		if s.Init != nil {
			c.checkExpr(mod, s.Init, inObject, inNoARC, ss)
		}

	case *ast.TupleDestructDecl:
		for _, name := range s.Names {
			if _, isAlias := mod.Aliases[name]; isAlias {
				c.diags.Errorf(s.Pos, "name '%s' conflicts with module alias '%s'", name, name)
			}
			ss.Current().Define(&Symbol{Name: name, Kind: SymVar, IsLet: s.IsLet, Pos: s.Pos})
		}
		if s.Init != nil {
			c.checkExpr(mod, s.Init, inObject, inNoARC, ss)
		}

	case *ast.DeferStmt:
		if inNoARC {
			c.diags.ErrorWithHint(
				s.Pos,
				"'defer' statement is forbidden inside @noarc function",
				"release C resources explicitly before returning in @noarc code",
			)
		}
		c.checkBlock(mod, s.Body, inObject, inNoARC, ss)

	case *ast.RawObjCStmt:
		if inNoARC {
			c.diags.ErrorWithHint(
				s.Pos,
				"'@objc { ... }' block is forbidden inside @noarc function",
				"use extern \"C\" or @cFn for C interop inside @noarc functions",
			)
		}
		if inObject {
			c.diags.Errorf(s.Pos, "'@objc { ... }' block is forbidden inside pure POD object method")
		}

	case *ast.IfStmt:
		if s.IfLetName != "" {
			if _, isAlias := mod.Aliases[s.IfLetName]; isAlias {
				c.diags.Errorf(s.Pos, "name '%s' conflicts with module alias '%s'", s.IfLetName, s.IfLetName)
			}
			c.checkExpr(mod, s.IfLetExpr, inObject, inNoARC, ss)
			ss.Push()
			ss.Current().Define(&Symbol{Name: s.IfLetName, Kind: SymVar, IsLet: true, Pos: s.Pos})
			c.checkBlock(mod, s.Then, inObject, inNoARC, ss)
			ss.Pop()
		} else {
			c.checkExpr(mod, s.Cond, inObject, inNoARC, ss)
			c.checkBlock(mod, s.Then, inObject, inNoARC, ss)
		}
		if s.Else != nil {
			c.checkStmt(mod, s.Else, inObject, inNoARC, ss)
		}

	case *ast.ForStmt:
		c.checkExpr(mod, s.Iter, inObject, inNoARC, ss)
		ss.Push()
		ss.Current().Define(&Symbol{Name: s.VarName, Kind: SymVar, IsLet: true, Pos: s.Pos})
		c.checkBlock(mod, s.Body, inObject, inNoARC, ss)
		ss.Pop()

	case *ast.WhileStmt:
		c.checkExpr(mod, s.Cond, inObject, inNoARC, ss)
		c.checkBlock(mod, s.Body, inObject, inNoARC, ss)

	case *ast.BlockStmt:
		c.checkBlock(mod, s, inObject, inNoARC, ss)

	case *ast.AssignStmt:
		if idxExpr, ok := s.Target.(*ast.IndexExpr); ok {
			if objID, ok := idxExpr.Object.(*ast.IdentExpr); ok {
				if sym, found := ss.Current().Lookup(objID.Name); found && sym.IsLet {
					c.diags.ErrorWithHint(
						s.Pos,
						fmt.Sprintf("cannot mutate immutable collection '%s'", objID.Name),
						fmt.Sprintf("declare '%s' with 'var' (or mark the parameter as 'var %s: ...')", objID.Name, objID.Name),
					)
				}
			}
		}
		c.checkExpr(mod, s.Target, inObject, inNoARC, ss)
		c.checkExpr(mod, s.Value, inObject, inNoARC, ss)

	case *ast.ReturnStmt:
		if s.Value != nil {
			c.checkExpr(mod, s.Value, inObject, inNoARC, ss)
		}

	case *ast.ExprStmt:
		c.checkExpr(mod, s.Expr, inObject, inNoARC, ss)
	}
}

func (c *Checker) checkExpr(mod *ModuleInfo, expr ast.Expr, inObject, inNoARC bool, ss *ScopeStack) {
	if expr == nil {
		return
	}
	ctx := "@noarc function"
	if inObject {
		ctx = "pure POD object method"
	}

	switch e := expr.(type) {
	case *ast.StringLit:
		if inObject || inNoARC {
			c.diags.Errorf(e.Pos, "String literal is forbidden inside %s", ctx)
		}
	case *ast.InterpStringExpr:
		if inObject || inNoARC {
			c.diags.Errorf(e.Pos, "string interpolation is forbidden inside %s", ctx)
		}
		for _, part := range e.Parts {
			c.checkExpr(mod, part, inObject, inNoARC, ss)
		}
	case *ast.FormattedExpr:
		c.checkExpr(mod, e.Expr, inObject, inNoARC, ss)
	case *ast.ArrayLit:
		if inObject || inNoARC {
			c.diags.Errorf(e.Pos, "array literal (heap/ARC allocation) is forbidden inside %s", ctx)
		}
		for _, el := range e.Elems {
			c.checkExpr(mod, el, inObject, inNoARC, ss)
		}
	case *ast.CSliceInitExpr:
		if c.typeContainsARC(mod, e.Elem) {
			c.diags.Errorf(e.Pos, "@cSlice element type cannot contain ARC objects")
		}
		c.checkExpr(mod, e.Ptr, inObject, inNoARC, ss)
		c.checkExpr(mod, e.Count, inObject, inNoARC, ss)
	case *ast.DictLit:
		if inObject || inNoARC {
			c.diags.Errorf(e.Pos, "dictionary literal (heap/ARC allocation) is forbidden inside %s", ctx)
		}
		for _, ent := range e.Entries {
			c.checkExpr(mod, ent.Key, inObject, inNoARC, ss)
			c.checkExpr(mod, ent.Value, inObject, inNoARC, ss)
		}
	case *ast.ClosureExpr:
		if inNoARC {
			c.diags.Errorf(e.Pos, "closure is forbidden inside @noarc function")
		}
		c.checkClosureNoInoutCapture(e.Body, ss)
		c.checkBlock(mod, e.Body, inObject, inNoARC, ss)
	case *ast.UnaryExpr:
		if e.Op == token.AMP {
			c.checkInoutOperand(mod, e.Pos, e.Operand, ss)
		}
		c.checkExpr(mod, e.Operand, inObject, inNoARC, ss)
	case *ast.BinaryExpr:
		c.checkExpr(mod, e.Left, inObject, inNoARC, ss)
		c.checkExpr(mod, e.Right, inObject, inNoARC, ss)
	case *ast.CastExpr:
		c.checkExpr(mod, e.Expr, inObject, inNoARC, ss)
	case *ast.TupleExpr:
		for _, el := range e.Elems {
			c.checkExpr(mod, el, inObject, inNoARC, ss)
		}
	case *ast.IndexExpr:
		c.checkExpr(mod, e.Object, inObject, inNoARC, ss)
		c.checkExpr(mod, e.Index, inObject, inNoARC, ss)
	case *ast.ForceUnwrapExpr:
		c.checkExpr(mod, e.Expr, inObject, inNoARC, ss)
	case *ast.MemberExpr:
		// Check cross-module visibility: modOrAlias.symbol
		if id, ok := e.Object.(*ast.IdentExpr); ok {
			if targetModName, isAlias := mod.Aliases[id.Name]; isAlias {
				c.checkImportedSymbolVisibility(targetModName, e.Member, e.Pos)
			} else if c.modules.Has(id.Name) {
				c.checkImportedSymbolVisibility(id.Name, e.Member, e.Pos)
			}
		}
		c.checkExpr(mod, e.Object, inObject, inNoARC, ss)
	case *ast.CallExpr:
		c.checkCallExpr(mod, e, inObject, inNoARC, ss)
	}
}

func (c *Checker) checkCallExpr(mod *ModuleInfo, call *ast.CallExpr, inObject, inNoARC bool, ss *ScopeStack) {
	if id, ok := call.Callee.(*ast.IdentExpr); ok {
		// Forbid ARC print/nslog/args/file I/O inside object methods and @noarc
		switch id.Name {
		case "print", "nslog", "args", "readFile", "writeFile", "fileExists":
			if inObject || inNoARC {
				ctx := "@noarc function"
				if inObject {
					ctx = "pure POD object method"
				}
				c.diags.Errorf(call.Pos, "ARC-based '%s' is forbidden inside %s", id.Name, ctx)
			}
		}

		// Forbid memcpy/memset on ARC-containing tuple variables (SPEC §4.3)
		if id.Name == "memcpy" || id.Name == "memset" {
			for _, arg := range call.Args {
				if argID, ok := arg.Value.(*ast.IdentExpr); ok {
					if sym, found := ss.Current().Lookup(argID.Name); found && sym.Type != nil {
						if _, isTup := sym.Type.(*ast.TupleType); isTup && c.typeContainsARC(mod, sym.Type) {
							c.diags.Errorf(arg.Pos, "cannot pass ARC-containing tuple '%s' to '%s'", argID.Name, id.Name)
						}
					}
				}
			}
		}

		// Inside @noarc: forbid calling non-@noarc Owift functions and class constructors
		if inNoARC {
			if sym, found := mod.Scope.Lookup(id.Name); found {
				if sym.Kind == SymFunc && !sym.NoARC {
					c.diags.Errorf(call.Pos, "@noarc function cannot call non-@noarc function '%s'", id.Name)
				}
				if sym.Kind == SymClass {
					c.diags.Errorf(call.Pos, "@noarc function cannot allocate ARC class '%s'", id.Name)
				}
			}
		}
		if inObject {
			if sym, found := mod.Scope.Lookup(id.Name); found && sym.Kind == SymClass {
				c.diags.Errorf(call.Pos, "pure POD object method cannot allocate ARC class '%s'", id.Name)
			}
		}

		// Check passing immutable variable to a `var` parameter
		if sym, found := mod.Scope.Lookup(id.Name); found && sym.Kind == SymFunc {
			if fnDecl, ok := sym.Decl.(*ast.FuncDecl); ok {
				for i, p := range fnDecl.Params {
					if p.IsVar && i < len(call.Args) {
						if argID, ok := call.Args[i].Value.(*ast.IdentExpr); ok {
							if argSym, ok := ss.Current().Lookup(argID.Name); ok && argSym.IsLet {
								c.diags.ErrorWithHint(
									call.Args[i].Pos,
									fmt.Sprintf("cannot pass immutable '%s' to 'var' parameter '%s'", argID.Name, p.Name),
									fmt.Sprintf("declare '%s' with 'var' instead of 'let'", argID.Name),
								)
							}
						}
					}
				}
			}
		}
	}

	// Check mutating collection methods on immutable collection
	if mem, ok := call.Callee.(*ast.MemberExpr); ok {
		switch mem.Member {
		case "append", "pop", "removeAt", "insert", "remove", "clear":
			if objID, ok := mem.Object.(*ast.IdentExpr); ok {
				if sym, found := ss.Current().Lookup(objID.Name); found && sym.IsLet {
					// `String.remove(target)` is non-mutating (returns a new String);
					// only block `remove` on Dict collections.
					if mem.Member == "remove" {
						if _, isDict := sym.Type.(*ast.DictType); !isDict {
							break
						}
					}
					c.diags.ErrorWithHint(
						call.Pos,
						fmt.Sprintf("cannot call '%s' on immutable collection '%s'", mem.Member, objID.Name),
						fmt.Sprintf("declare '%s' with 'var' (or mark the parameter as 'var %s: ...')", objID.Name, objID.Name),
					)
				}
			}
		}
	}

	// Check mutating object method called on immutable `let` object
	if mem, ok := call.Callee.(*ast.MemberExpr); ok {
		if objID, ok := mem.Object.(*ast.IdentExpr); ok {
			if sym, found := ss.Current().Lookup(objID.Name); found && sym.IsLet {
				if nt, ok := sym.Type.(*ast.NamedType); ok {
					if objSym, ok := mod.Scope.Lookup(nt.Name); ok && objSym.Kind == SymObject {
						if objDecl, ok := objSym.Decl.(*ast.ObjectDecl); ok {
							for _, m := range objDecl.Members {
								if fn, ok := m.(*ast.FuncDecl); ok && fn.Name == mem.Member && fn.Mutating {
									c.diags.ErrorWithHint(
										call.Pos,
										fmt.Sprintf("cannot call mutating method '%s' on immutable object '%s'", mem.Member, objID.Name),
										fmt.Sprintf("declare '%s' with 'var' instead of 'let'", objID.Name),
									)
								}
							}
						}
					}
				}
			}
		}
	}

	c.checkInoutCallArgs(mod, call)

	c.checkExpr(mod, call.Callee, inObject, inNoARC, ss)
	for _, arg := range call.Args {
		c.checkExpr(mod, arg.Value, inObject, inNoARC, ss)
	}
}

func (c *Checker) checkInoutOperand(mod *ModuleInfo, pos token.Pos, operand ast.Expr, ss *ScopeStack) {
	switch op := operand.(type) {
	case *ast.IdentExpr:
		if sym, ok := ss.Current().Lookup(op.Name); ok {
			if sym.IsLet {
				c.diags.ErrorWithHint(
					pos,
					fmt.Sprintf("cannot pass immutable value '%s' as inout argument", op.Name),
					"declare it with 'var' instead of 'let'",
				)
			}
			return
		}
		if sym, ok := mod.Scope.Lookup(op.Name); ok && sym.Kind == SymVar && sym.IsLet {
			c.diags.ErrorWithHint(
				pos,
				fmt.Sprintf("cannot pass immutable value '%s' as inout argument", op.Name),
				"declare it with 'var' instead of 'let'",
			)
		}
	case *ast.MemberExpr:
		// Check root receiver of field chain (e.g. &state.sub)
		root := op.Object
		for {
			if m, ok := root.(*ast.MemberExpr); ok {
				root = m.Object
			} else {
				break
			}
		}
		if id, ok := root.(*ast.IdentExpr); ok {
			if sym, ok := ss.Current().Lookup(id.Name); ok && sym.IsLet {
				c.diags.ErrorWithHint(
					pos,
					fmt.Sprintf("cannot pass field of immutable value '%s' as inout argument", id.Name),
					"declare it with 'var' instead of 'let'",
				)
			}
		}
	default:
		c.diags.Errorf(pos, "inout '&' operand must be a mutable variable or field")
	}
}

func (c *Checker) checkInoutCallArgs(mod *ModuleInfo, call *ast.CallExpr) {
	var targetFn *ast.FuncDecl
	switch cal := call.Callee.(type) {
	case *ast.IdentExpr:
		if sym, ok := mod.Scope.Lookup(cal.Name); ok {
			if fn, ok := sym.Decl.(*ast.FuncDecl); ok {
				targetFn = fn
			}
		}
	case *ast.MemberExpr:
		if objID, ok := cal.Object.(*ast.IdentExpr); ok {
			tModName := objID.Name
			if resolved, isAlias := mod.Aliases[objID.Name]; isAlias {
				tModName = resolved
			}
			if targetMod, ok := c.modules.Get(tModName); ok {
				if sym, ok := targetMod.Scope.Lookup(cal.Member); ok {
					if fn, ok := sym.Decl.(*ast.FuncDecl); ok {
						targetFn = fn
					}
				}
			}
		}
	}
	if targetFn == nil {
		return
	}
	for i, p := range targetFn.Params {
		if i >= len(call.Args) {
			break
		}
		arg := call.Args[i]
		u, isAmp := arg.Value.(*ast.UnaryExpr)
		isAmp = isAmp && u.Op == token.AMP
		if p.IsInout && !isAmp {
			c.diags.ErrorWithHint(
				arg.Pos,
				fmt.Sprintf("parameter '%s' is inout and requires '&'", p.Name),
				fmt.Sprintf("pass '&%s' or '&<var>'", p.Name),
			)
		} else if !p.IsInout && isAmp {
			c.diags.Errorf(arg.Pos, "unexpected '&' for non-inout parameter '%s'", p.Name)
		}
	}
}

func (c *Checker) checkClosureNoInoutCapture(blk *ast.BlockStmt, ss *ScopeStack) {
	if blk == nil {
		return
	}
	var walkExpr func(expr ast.Expr)
	var walkStmt func(stmt ast.Stmt)

	walkExpr = func(expr ast.Expr) {
		if expr == nil {
			return
		}
		switch e := expr.(type) {
		case *ast.IdentExpr:
			if sym, ok := ss.Current().Lookup(e.Name); ok {
				if sym.IsInout {
					c.diags.ErrorWithHint(
						e.Pos,
						fmt.Sprintf("inout parameter '%s' cannot be captured by a closure", e.Name),
						"copy it into a local variable before the closure, or keep mutation synchronous",
					)
				} else if _, isCSlice := sym.Type.(*ast.CSliceType); isCSlice {
					c.diags.ErrorWithHint(
						e.Pos,
						fmt.Sprintf("@cSlice view '%s' cannot be captured by a closure", e.Name),
						"process the slice synchronously or copy needed values into a POD object before crossing async boundaries",
					)
				}
			}
		case *ast.UnaryExpr:
			walkExpr(e.Operand)
		case *ast.BinaryExpr:
			walkExpr(e.Left)
			walkExpr(e.Right)
		case *ast.CastExpr:
			walkExpr(e.Expr)
		case *ast.MemberExpr:
			walkExpr(e.Object)
		case *ast.IndexExpr:
			walkExpr(e.Object)
			walkExpr(e.Index)
		case *ast.ForceUnwrapExpr:
			walkExpr(e.Expr)
		case *ast.FormattedExpr:
			walkExpr(e.Expr)
		case *ast.CallExpr:
			walkExpr(e.Callee)
			for _, a := range e.Args {
				walkExpr(a.Value)
			}
		case *ast.TupleExpr:
			for _, el := range e.Elems {
				walkExpr(el)
			}
		case *ast.ArrayLit:
			for _, el := range e.Elems {
				walkExpr(el)
			}
		case *ast.CSliceInitExpr:
			walkExpr(e.Ptr)
			walkExpr(e.Count)
		case *ast.DictLit:
			for _, ent := range e.Entries {
				walkExpr(ent.Key)
				walkExpr(ent.Value)
			}
		case *ast.InterpStringExpr:
			for _, part := range e.Parts {
				walkExpr(part)
			}
		case *ast.ClosureExpr:
			if e.Body != nil {
				for _, s := range e.Body.Stmts {
					walkStmt(s)
				}
			}
		}
	}

	walkStmt = func(stmt ast.Stmt) {
		if stmt == nil {
			return
		}
		switch s := stmt.(type) {
		case *ast.VarDecl:
			walkExpr(s.Init)
		case *ast.TupleDestructDecl:
			walkExpr(s.Init)
		case *ast.AssignStmt:
			walkExpr(s.Target)
			walkExpr(s.Value)
		case *ast.ExprStmt:
			walkExpr(s.Expr)
		case *ast.ReturnStmt:
			walkExpr(s.Value)
		case *ast.IfStmt:
			walkExpr(s.Cond)
			walkExpr(s.IfLetExpr)
			if s.Then != nil {
				for _, st := range s.Then.Stmts {
					walkStmt(st)
				}
			}
			walkStmt(s.Else)
		case *ast.ForStmt:
			walkExpr(s.Iter)
			if s.Body != nil {
				for _, st := range s.Body.Stmts {
					walkStmt(st)
				}
			}
		case *ast.WhileStmt:
			walkExpr(s.Cond)
			if s.Body != nil {
				for _, st := range s.Body.Stmts {
					walkStmt(st)
				}
			}
		case *ast.BlockStmt:
			for _, st := range s.Stmts {
				walkStmt(st)
			}
		case *ast.DeferStmt:
			if s.Body != nil {
				for _, st := range s.Body.Stmts {
					walkStmt(st)
				}
			}
		}
	}

	for _, st := range blk.Stmts {
		walkStmt(st)
	}
}

func (c *Checker) checkImportedSymbolVisibility(targetModName, symName string, pos token.Pos) {
	targetMod, ok := c.modules.Get(targetModName)
	if !ok {
		return
	}
	sym, found := targetMod.Scope.Lookup(symName)
	if !found {
		c.diags.Errorf(pos, "symbol '%s' not found in module '%s'", symName, targetModName)
		return
	}
	if !sym.Exported {
		c.diags.ErrorWithHint(
			pos,
			fmt.Sprintf("symbol '%s' in module '%s' is not exported", symName, targetModName),
			fmt.Sprintf("add '*' suffix to its declaration (e.g. func %s*)", symName),
		)
	}
}

// typeContainsARC returns true if the given Owift type holds or references any ARC object.
func (c *Checker) typeContainsARC(mod *ModuleInfo, t ast.TypeExpr) bool {
	if t == nil {
		return false
	}
	switch n := t.(type) {
	case *ast.ArrayType, *ast.DictType:
		return true
	case *ast.CSliceType:
		return c.typeContainsARC(mod, n.Elem)
	case *ast.CPtrType:
		return c.typeContainsARC(mod, n.Elem)
	case *ast.OptionalType:
		return c.typeContainsARC(mod, n.Inner)
	case *ast.TupleType:
		for _, el := range n.Elems {
			if c.typeContainsARC(mod, el) {
				return true
			}
		}
		return false
	case *ast.FuncType:
		return !n.IsCFn // @cFn is pure C function pointer; Owift closures are ARC blocks
	case *ast.NamedType:
		switch n.Name {
		case "i8", "ui8", "i16", "ui16", "i32", "ui32", "i64", "ui64",
			"isize", "usize", "int", "uint", "f32", "f64", "float", "double",
			"bool", "Void", "@cPtr", "@cStr":
			return false
		case "String":
			return true
		}
		if _, isStruct := c.bridge.Structs[n.Name]; isStruct {
			return false
		}
		if _, isCocoaCls := c.bridge.Classes[n.Name]; isCocoaCls {
			return true
		}
		if _, isCocoaProto := c.bridge.Protocols[n.Name]; isCocoaProto {
			return true
		}
		if mod != nil {
			if sym, ok := mod.Scope.Lookup(n.Name); ok {
				if sym.Kind == SymObject || sym.Kind == SymEnum {
					return false
				}
				return true
			}
		}
		return true
	}
	return false
}

func (c *Checker) isProtocol(mod *ModuleInfo, name string) bool {
	if _, ok := c.bridge.Protocols[name]; ok {
		return true
	}
	if sym, ok := mod.Scope.Lookup(name); ok && sym.Kind == SymProtocol {
		return true
	}
	return false
}

func (c *Checker) superHasMethod(mod *ModuleInfo, superName, methodName string) bool {
	cur := superName
	for cur != "" {
		sym, ok := mod.Scope.Lookup(cur)
		if !ok || sym.Kind != SymClass {
			break
		}
		cls, ok := sym.Decl.(*ast.ClassDecl)
		if !ok {
			break
		}
		for _, m := range cls.Members {
			if fn, ok := m.(*ast.FuncDecl); ok && fn.Name == methodName {
				return true
			}
		}
		nextSuper := ""
		for _, b := range cls.Bases {
			if !c.isProtocol(mod, b) {
				nextSuper = b
				break
			}
		}
		cur = nextSuper
	}
	return false
}

func (c *Checker) cocoaOrProtoHasMethod(superName string, protocols []string, methodName string) bool {
	if cls, ok := c.bridge.Classes[superName]; ok {
		for sel := range cls.Methods {
			if sel == methodName || strings.HasPrefix(sel, methodName+":") {
				return true
			}
		}
	}
	for _, pName := range protocols {
		if proto, ok := c.bridge.Protocols[pName]; ok {
			for sel := range proto.Methods {
				if sel == methodName || strings.HasPrefix(sel, methodName+":") {
					return true
				}
			}
		}
	}
	return false
}

// SanitizeTypeName implements the recursive tuple/optional mangling rule (SPEC §4.3).
func SanitizeTypeName(t ast.TypeExpr, curMod string) string {
	if t == nil {
		return "Void"
	}
	switch n := t.(type) {
	case *ast.NamedType:
		if canon, ok := token.CanonicalSoftType(n.Name); ok {
			return canon
		}
		switch n.Name {
		case "@cPtr":
			return "cPtr"
		case "@cStr":
			return "cStr"
		}
		if n.Module != "" {
			return n.Module + "_" + n.Name
		}
		return n.Name
	case *ast.OptionalType:
		return "opt_" + SanitizeTypeName(n.Inner, curMod)
	case *ast.ArrayType:
		return "arr_" + SanitizeTypeName(n.Elem, curMod)
	case *ast.CSliceType:
		return "cslice_" + SanitizeTypeName(n.Elem, curMod)
	case *ast.CPtrType:
		return "cptr_" + SanitizeTypeName(n.Elem, curMod)
	case *ast.DictType:
		return "dict_" + SanitizeTypeName(n.Key, curMod) + "_" + SanitizeTypeName(n.Value, curMod)
	case *ast.TupleType:
		parts := make([]string, len(n.Elems))
		for i, el := range n.Elems {
			parts[i] = SanitizeTypeName(el, curMod)
		}
		return "tup_" + strings.Join(parts, "_")
	case *ast.FuncType:
		if n.IsCFn {
			return "cFn"
		}
		return "fn"
	default:
		return "unknown"
	}
}

// TupleStructName returns `_ow_tuple_<SanitizedTypes>` (SPEC §4.3).
func TupleStructName(t *ast.TupleType, curMod string) string {
	parts := make([]string, len(t.Elems))
	for i, el := range t.Elems {
		parts[i] = SanitizeTypeName(el, curMod)
	}
	return "_ow_tuple_" + strings.Join(parts, "_")
}

// OptStructName returns `_ow_opt_<SanitizedType>` for value-type tagged optionals (SPEC §4.3).
func OptStructName(inner ast.TypeExpr, curMod string) string {
	return "_ow_opt_" + SanitizeTypeName(inner, curMod)
}

// CSliceStructName returns `_ow_cslice_<SanitizedType>` for non-owning C buffer views.
func CSliceStructName(elem ast.TypeExpr, curMod string) string {
	return "_ow_cslice_" + SanitizeTypeName(elem, curMod)
}
