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
	Modules          *util.OrderedMap[string, *ModuleInfo]
	GenericObjects   []*GenericObjectInst
	GenericFuncs     []*GenericFuncInst
	InferredTypeArgs map[*ast.CallExpr][]ast.TypeExpr
}

// Checker performs semantic analysis across one or more Owift modules.
type Checker struct {
	diags              *diagnostic.Bag
	bridge             *bridge.Registry
	modules            *util.OrderedMap[string, *ModuleInfo]
	activeTypeParams   map[string]bool
	genericObjects     []*GenericObjectInst
	seenGenericObjects map[string]bool
	genericFuncs       []*GenericFuncInst
	seenGenericFuncs   map[string]bool
	inferredTypeArgs   map[*ast.CallExpr][]ast.TypeExpr
	selfPkg            string
	frameworks         map[string]bool
	tainted            map[string]string
	uninitLets         map[string]token.Pos
}

// SetSelfPackage sets the current package's name so self-imports of the form
// `import <pkg>.<mod>` resolve to the local `<mod>` module during standalone
// check/build/test runs.
func (c *Checker) SetSelfPackage(pkg string) {
	c.selfPkg = pkg
}

// SetFrameworks registers macOS system frameworks (from owift.toml or SDK
// auto-resolution) so single-segment `import Cocoa` statements are accepted
// without trying to resolve an Owift module.
func (c *Checker) SetFrameworks(names []string) {
	if len(names) == 0 {
		c.frameworks = nil
		return
	}
	m := make(map[string]bool, len(names))
	for _, n := range names {
		if n != "" {
			m[n] = true
		}
	}
	c.frameworks = m
}

func (c *Checker) isFrameworkImport(parts []string, alias string) bool {
	if len(parts) != 1 || alias != "" || len(c.frameworks) == 0 {
		return false
	}
	return c.frameworks[parts[0]] && !c.modules.Has(parts[0])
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
		diags:              diags,
		bridge:             reg,
		modules:            util.NewOrderedMap[string, *ModuleInfo](),
		activeTypeParams:   make(map[string]bool),
		seenGenericObjects: make(map[string]bool),
		seenGenericFuncs:   make(map[string]bool),
		inferredTypeArgs:   make(map[*ast.CallExpr][]ast.TypeExpr),
	}
}

// CheckFiles analyzes a list of parsed files (single or multi-module).
func (c *Checker) CheckFiles(files []*ast.File) *Result {
	// Pass 1a: Register modules & detect normalized module name collisions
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
	}
	// Pass 1b: Collect top-level declarations (after all module names are known)
	c.modules.Range(func(_ string, mod *ModuleInfo) bool {
		c.collectTopLevel(mod)
		return true
	})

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

	// Pass 4: Expand transitive generic instantiations (generic calling/using generic)
	c.expandTransitiveGenerics()

	return &Result{
		Modules:          c.modules,
		GenericObjects:   c.genericObjects,
		GenericFuncs:     c.genericFuncs,
		InferredTypeArgs: c.inferredTypeArgs,
	}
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
			if c.isFrameworkImport(n.Path, n.Alias) {
				continue
			}
			target := c.resolveImportTarget(n.Path)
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

func (c *Checker) resolveImportTarget(parts []string) string {
	target := ImportPathToModule(parts)
	if c.modules.Has(target) {
		return target
	}
	if c.selfPkg != "" && len(parts) >= 2 && parts[0] == c.selfPkg {
		stripped := ImportPathToModule(parts[1:])
		if c.modules.Has(stripped) {
			return stripped
		}
	}
	return target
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
			if c.isFrameworkImport(imp.Path, imp.Alias) {
				continue
			}
			target := c.resolveImportTarget(imp.Path)
			if !c.modules.Has(target) {
				c.diags.Errorf(imp.Pos, "module '%s' not found", strings.Join(imp.Path, "."))
			}
		}
	}
}

// checkCtx carries enclosing function/type context during statement and expression checking.
type checkCtx struct {
	inObject       bool
	inNoARC        bool
	inInit         bool
	unknownClosure bool // true inside a closure without an explicit return type
	availVersion   string
	expectedRet    ast.TypeExpr
	selfType       ast.TypeExpr
}

func (c *Checker) checkModule(mod *ModuleInfo) {
	topCtx := checkCtx{}
	for _, d := range mod.File.Decls {
		switch n := d.(type) {
		case *ast.VarDecl:
			if n.Init != nil {
				c.checkExpr(mod, n.Init, topCtx, nil)
				if n.Type != nil {
					c.checkExprAssignable(mod, n.Type, n.Init, nil, n.Init.Span(), fmt.Sprintf("variable '%s'", n.Name))
				} else {
					inferred := c.inferExprType(mod, n.Init, nil)
					if isNilType(inferred) {
						c.diags.ErrorWithHint(
							n.Init.Span(),
							fmt.Sprintf("cannot infer type for 'nil' in declaration of '%s'", n.Name),
							fmt.Sprintf("add an explicit optional type annotation, e.g. 'var %s: Type? = nil'", n.Name),
						)
					} else if inferred != nil {
						if sym, ok := mod.Scope.Lookup(n.Name); ok {
							sym.Type = inferred
						}
					}
				}
			}
		case *ast.ObjectDecl:
			c.checkObjectDecl(mod, n)
		case *ast.ClassDecl:
			c.checkClassDecl(mod, n)
		case *ast.ProtocolDecl:
			c.checkProtocolDecl(mod, n)
		case *ast.EnumDecl:
			seenCase := make(map[string]token.Pos)
			for _, ec := range n.Cases {
				if prev, dup := seenCase[ec.Name]; dup {
					c.diags.Errorf(ec.Pos, "duplicate case '%s' in enum '%s' (previously declared at %s)", ec.Name, n.Name, prev.String())
				}
				seenCase[ec.Name] = ec.Pos
				for _, pt := range ec.Payload {
					c.checkTypeUse(mod, pt)
				}
			}
		case *ast.FuncDecl:
			c.checkFuncDecl(mod, n, checkCtx{inNoARC: n.NoARC, expectedRet: n.ReturnType})
		}
	}
}

// checkObjectDecl enforces SPEC §4.3: 100% pure POD object (no ARC in fields or methods).
func (c *Checker) checkObjectDecl(mod *ModuleInfo, obj *ast.ObjectDecl) {
	var selfTypeArgs []ast.TypeExpr
	if len(obj.TypeParams) > 0 {
		prev := make(map[string]bool, len(c.activeTypeParams))
		for k, v := range c.activeTypeParams {
			prev[k] = v
		}
		defer func() { c.activeTypeParams = prev }()

		seenTP := make(map[string]bool, len(obj.TypeParams))
		for _, tp := range obj.TypeParams {
			if seenTP[tp] {
				c.diags.Errorf(obj.NamePos, "duplicate generic type parameter '%s' in object '%s'", tp, obj.Name)
			}
			seenTP[tp] = true
			c.activeTypeParams[tp] = true
			selfTypeArgs = append(selfTypeArgs, &ast.NamedType{Name: tp})
		}
	}
	selfType := &ast.NamedType{Name: obj.Name, TypeArgs: selfTypeArgs}
	memberNames := make(map[string]token.Pos)
	for _, m := range obj.Members {
		switch mem := m.(type) {
		case *ast.VarDecl:
			if prev, dup := memberNames[mem.Name]; dup {
				c.diags.Errorf(mem.NamePos, "duplicate member %q in object %q (previously declared at %s)", mem.Name, obj.Name, prev.String())
			}
			memberNames[mem.Name] = mem.NamePos
			if mem.Type != nil {
				c.checkTypeUse(mod, mem.Type)
			}
			if mem.Type != nil && c.typeContainsARC(mod, mem.Type) {
				c.diags.ErrorWithHint(
					mem.NamePos,
					fmt.Sprintf("object '%s' field '%s' cannot hold ARC type", obj.Name, mem.Name),
					"object is a 100% pure POD value type; use 'class' for ARC fields",
				)
			}
			if mem.Init != nil && mem.Type != nil {
				c.checkExprAssignable(mod, mem.Type, mem.Init, nil, mem.Init.Span(), fmt.Sprintf("field '%s'", mem.Name))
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
			c.checkFuncDecl(mod, mem, checkCtx{
				inObject:    true,
				inNoARC:     mem.NoARC,
				expectedRet: mem.ReturnType,
				selfType:    selfType,
			})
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
	selfType := &ast.NamedType{Name: cls.Name}
	memberMethods := make(map[string]*ast.FuncDecl)
	memberNames := make(map[string]token.Pos)
	for _, m := range cls.Members {
		switch mem := m.(type) {
		case *ast.VarDecl:
			if prev, dup := memberNames[mem.Name]; dup {
				c.diags.Errorf(mem.NamePos, "duplicate member %q in class %q (previously declared at %s)", mem.Name, cls.Name, prev.String())
			}
			memberNames[mem.Name] = mem.NamePos
			if mem.Init != nil && mem.Type != nil {
				c.checkExprAssignable(mod, mem.Type, mem.Init, nil, mem.Init.Span(), fmt.Sprintf("field '%s'", mem.Name))
			}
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

			c.checkFuncDecl(mod, mem, checkCtx{
				inNoARC:     mem.NoARC,
				expectedRet: mem.ReturnType,
				selfType:    selfType,
			})
		case *ast.InitDecl:
			ss := NewScopeStack()
			ss.Current().Define(&Symbol{Name: "self", Kind: SymVar, IsLet: true, Type: selfType, Pos: mem.Pos})
			for _, p := range mem.Params {
				ss.Current().Define(&Symbol{Name: p.Name, Kind: SymVar, IsLet: !p.IsVar && !p.IsInout, IsInout: p.IsInout, Type: p.Type, Pos: p.Pos})
			}
			c.checkBlock(mod, mem.Body, checkCtx{inNoARC: mem.NoARC, inInit: true, selfType: selfType}, ss)
		case *ast.DeinitDecl:
			ss := NewScopeStack()
			ss.Current().Define(&Symbol{Name: "self", Kind: SymVar, IsLet: true, Type: selfType, Pos: mem.Pos})
			c.checkBlock(mod, mem.Body, checkCtx{selfType: selfType}, ss)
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

func (c *Checker) checkFuncDecl(mod *ModuleInfo, fn *ast.FuncDecl, ctx checkCtx) {
	if len(fn.TypeParams) > 0 {
		prev := make(map[string]bool, len(c.activeTypeParams))
		for k, v := range c.activeTypeParams {
			prev[k] = v
		}
		defer func() { c.activeTypeParams = prev }()

		seenTP := make(map[string]bool, len(fn.TypeParams))
		for _, tp := range fn.TypeParams {
			if seenTP[tp] {
				c.diags.Errorf(fn.NamePos, "duplicate generic type parameter '%s' in function '%s'", tp, fn.Name)
			}
			seenTP[tp] = true
			c.activeTypeParams[tp] = true
		}
	}
	if fn.ReturnType != nil {
		c.checkTypeUse(mod, fn.ReturnType)
	}
	for _, p := range fn.Params {
		if p.Type != nil {
			c.checkTypeUse(mod, p.Type)
		}
	}
	if ctx.inNoARC {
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
	prevTainted := c.tainted
	prevUninit := c.uninitLets
	c.tainted = make(map[string]string)
	c.uninitLets = make(map[string]token.Pos)
	defer func() {
		c.tainted = prevTainted
		c.uninitLets = prevUninit
	}()
	defer func() { c.tainted = prevTainted }()
	ss := NewScopeStack()
	if ctx.selfType != nil {
		ss.Current().Define(&Symbol{Name: "self", Kind: SymVar, IsLet: !fn.Mutating, Type: ctx.selfType, Pos: fn.Pos})
	}
	for _, p := range fn.Params {
		if _, isAlias := mod.Aliases[p.Name]; isAlias {
			c.diags.Errorf(p.Pos, "name '%s' conflicts with module alias '%s'", p.Name, p.Name)
		}
		ss.Current().Define(&Symbol{Name: p.Name, Kind: SymVar, IsLet: !p.IsVar && !p.IsInout, IsInout: p.IsInout, Type: p.Type, Pos: p.Pos})
	}
	c.checkBlock(mod, fn.Body, ctx, ss)
	if !isVoidType(fn.ReturnType) && !blockAlwaysReturns(fn.Body) {
		c.diags.Errorf(fn.NamePos, "missing return in function '%s' returning '%s'", fn.Name, FormatType(fn.ReturnType))
	}
}

func (c *Checker) checkBlock(mod *ModuleInfo, blk *ast.BlockStmt, ctx checkCtx, ss *ScopeStack) {
	if blk == nil {
		return
	}
	ss.Push()
	defer ss.Pop()
	for _, s := range blk.Stmts {
		c.checkStmt(mod, s, ctx, ss)
	}
}

func (c *Checker) checkStmt(mod *ModuleInfo, stmt ast.Stmt, ctx checkCtx, ss *ScopeStack) {
	switch s := stmt.(type) {
	case *ast.VarDecl:
		// Module alias collision check (Module Alias Spec §4.3)
		if _, isAlias := mod.Aliases[s.Name]; isAlias {
			c.diags.Errorf(s.NamePos, "name '%s' conflicts with module alias '%s'", s.Name, s.Name)
		}
		if s.Type != nil {
			c.checkTypeUse(mod, s.Type)
		}
		if (ctx.inObject || ctx.inNoARC) && s.Type != nil && c.typeContainsARC(mod, s.Type) {
			area := "@noarc"
			if ctx.inObject {
				area = "object method"
			}
			c.diags.Errorf(s.NamePos, "ARC variable '%s' is forbidden inside %s", s.Name, area)
		}
		var inferredType ast.TypeExpr
		if s.Init != nil {
			c.checkExpr(mod, s.Init, ctx, ss)
			if s.ElseErrBody != nil {
				initT := c.inferExprType(mod, s.Init, ss)
				if elem0, ok := isNSErrorTuple(initT); ok {
					inferredType = elem0
					if opt, isOpt := inferredType.(*ast.OptionalType); isOpt && !c.isTaggedValueOptional(mod, opt.Inner) {
						inferredType = opt.Inner
					}
				}
				ss.Push()
				ss.Current().Define(&Symbol{
					Name:  s.ElseErrName,
					Kind:  SymVar,
					IsLet: true,
					Type:  &ast.NamedType{Name: "NSError"},
					Pos:   s.Pos,
				})
				c.checkBlock(mod, s.ElseErrBody, ctx, ss)
				ss.Pop()
				if !blockAlwaysExits(s.ElseErrBody) {
					c.diags.ErrorWithHintCode(
						diagnostic.CodeUncheckedError,
						s.Pos,
						fmt.Sprintf("'else %s' error handler block must exit", s.ElseErrName),
						"end the block with 'return', 'break', or 'continue'",
					)
				}
			} else if s.Type != nil {
				c.checkExprAssignable(mod, s.Type, s.Init, ss, s.Init.Span(), fmt.Sprintf("variable '%s'", s.Name))
			} else {
				inferredType = c.inferExprType(mod, s.Init, ss)
				if isNilType(inferredType) {
					c.diags.ErrorWithHint(
						s.Init.Span(),
						fmt.Sprintf("cannot infer type for 'nil' in declaration of '%s'", s.Name),
						fmt.Sprintf("add an explicit optional type annotation, e.g. 'var %s: Type? = nil'", s.Name),
					)
					inferredType = nil
				}
			}
		}
		symType := s.Type
		if symType == nil {
			symType = inferredType
		}
		if s.IsLet && s.Init == nil && s.Name != "_" {
			if s.Type == nil {
				c.diags.ErrorfCode(diagnostic.CodeTypeError, s.NamePos, "delayed-initialized 'let' constant '%s' requires an explicit type annotation", s.Name)
			}
			if c.uninitLets == nil {
				c.uninitLets = make(map[string]token.Pos)
			}
			c.uninitLets[s.Name] = s.NamePos
		}
		if s.Name != "_" {
			if existing, ok := ss.Current().Define(&Symbol{Name: s.Name, Kind: SymVar, IsLet: s.IsLet, Type: symType, Pos: s.NamePos}); !ok {
				c.diags.Errorf(s.NamePos, "duplicate local variable %q (previously declared at %s)", s.Name, existing.Pos.String())
			}
		}

	case *ast.TupleDestructDecl:
		var tupleElems []ast.TypeExpr
		if s.Init != nil {
			c.checkExpr(mod, s.Init, ctx, ss)
			if initT := c.inferExprType(mod, s.Init, ss); initT != nil {
				if tt, ok := initT.(*ast.TupleType); ok {
					if len(tt.Elems) != len(s.Names) {
						c.diags.Errorf(s.Pos, "tuple destructuring count mismatch: expected %d elements, got %d", len(tt.Elems), len(s.Names))
					} else {
						tupleElems = tt.Elems
					}
				}
				if len(s.Names) == 2 && c.tainted != nil {
					if _, isErrTup := isNSErrorTuple(initT); isErrTup {
						c.tainted[s.Names[0]] = s.Names[1]
					}
				}
			}
		}
		for i, name := range s.Names {
			if _, isAlias := mod.Aliases[name]; isAlias {
				c.diags.Errorf(s.Pos, "name '%s' conflicts with module alias '%s'", name, name)
			}
			var elemT ast.TypeExpr
			if i < len(tupleElems) {
				elemT = tupleElems[i]
			}
			if name != "_" {
				ss.Current().Define(&Symbol{Name: name, Kind: SymVar, IsLet: s.IsLet, Type: elemT, Pos: s.Pos})
			}
		}

	case *ast.DeferStmt:
		if ctx.inNoARC {
			c.diags.ErrorWithHint(
				s.Pos,
				"'defer' statement is forbidden inside @noarc function",
				"release C resources explicitly before returning in @noarc code",
			)
		}
		c.checkBlock(mod, s.Body, ctx, ss)

	case *ast.RawObjCStmt:
		if ctx.inNoARC {
			c.diags.ErrorWithHint(
				s.Pos,
				"'@objc { ... }' block is forbidden inside @noarc function",
				"use extern \"C\" or @cFn for C interop inside @noarc functions",
			)
		}
		if ctx.inObject {
			c.diags.Errorf(s.Pos, "'@objc { ... }' block is forbidden inside pure POD object method")
		}
		for _, name := range s.Brw {
			if ss != nil {
				if _, found := ss.Current().Lookup(name); !found {
					c.diags.ErrorfCode(diagnostic.CodeScopeError, s.Pos, "undefined variable '%s' in @objc(brw: ...) contract", name)
				}
			}
		}
		for _, name := range append(append([]string(nil), s.Mut...), s.Out...) {
			if ss == nil {
				continue
			}
			sym, found := ss.Current().Lookup(name)
			if !found {
				c.diags.ErrorfCode(diagnostic.CodeScopeError, s.Pos, "undefined variable '%s' in @objc contract", name)
				continue
			}
			if sym.IsLet {
				c.diags.ErrorfCode(diagnostic.CodeImmutableError, s.Pos, "cannot pass immutable 'let' variable '%s' as 'mut'/'out' in @objc contract", name)
			}
		}

	case *ast.IfStmt:
		if s.IfLetName != "" {
			if _, isAlias := mod.Aliases[s.IfLetName]; isAlias {
				c.diags.Errorf(s.Pos, "name '%s' conflicts with module alias '%s'", s.IfLetName, s.IfLetName)
			}
			c.checkExpr(mod, s.IfLetExpr, ctx, ss)
			var unwrappedType ast.TypeExpr
			if exprT := c.inferExprType(mod, s.IfLetExpr, ss); exprT != nil {
				if opt, ok := exprT.(*ast.OptionalType); ok {
					unwrappedType = opt.Inner
				} else if !isNilType(exprT) {
					unwrappedType = exprT
				}
			}
			ss.Push()
			ss.Current().Define(&Symbol{Name: s.IfLetName, Kind: SymVar, IsLet: true, Type: unwrappedType, Pos: s.Pos})
			c.checkBlock(mod, s.Then, ctx, ss)
			ss.Pop()
		} else if s.AvailableVersion != "" {
			thenCtx := ctx
			if thenCtx.availVersion == "" || bridge.CompareVersions(s.AvailableVersion, thenCtx.availVersion) > 0 {
				thenCtx.availVersion = s.AvailableVersion
			}
			c.checkBlock(mod, s.Then, thenCtx, ss)
		} else {
			c.checkExpr(mod, s.Cond, ctx, ss)
			if condT := c.inferExprType(mod, s.Cond, ss); condT != nil && !isBoolType(condT) {
				c.diags.Errorf(s.Cond.Span(), "condition in 'if' statement must be 'bool', got '%s'", FormatType(condT))
			}
			savedTaint := cloneTaintMap(c.tainted)
			savedUninit := clonePosMap(c.uninitLets)
			errName, errOp := extractErrNilCheck(s.Cond)
			if errName != "" && errOp == token.EQ {
				c.clearTaintForErr(errName)
			}
			narrowed := false
			if name, ok := narrowedNilIdent(s.Cond); ok {
				if sym, found := ss.Current().Lookup(name); found {
					if opt, isOpt := sym.Type.(*ast.OptionalType); isOpt {
						ss.Push()
						ss.Current().Define(&Symbol{Name: name, Kind: SymVar, IsLet: sym.IsLet, Type: opt.Inner, Pos: sym.Pos})
						c.checkBlock(mod, s.Then, ctx, ss)
						ss.Pop()
						narrowed = true
					}
				}
			}
			if !narrowed {
				c.checkBlock(mod, s.Then, ctx, ss)
			}
			thenExits := blockAlwaysExits(s.Then)
			afterThenUninit := clonePosMap(c.uninitLets)
			c.tainted = savedTaint
			c.uninitLets = clonePosMap(savedUninit)
			elseExits := false
			if s.Else != nil {
				elseSaved := cloneTaintMap(c.tainted)
				if errName != "" && errOp == token.NEQ {
					c.clearTaintForErr(errName)
				}
				c.checkStmt(mod, s.Else, ctx, ss)
				elseExits = stmtAlwaysExits(s.Else)
				c.tainted = elseSaved
			}
			afterElseUninit := clonePosMap(c.uninitLets)
			// Join definite initialization state across if/else branches
			if c.uninitLets != nil {
				joined := make(map[string]token.Pos)
				if !thenExits {
					for k, v := range afterThenUninit {
						joined[k] = v
					}
				}
				if !elseExits {
					for k, v := range afterElseUninit {
						joined[k] = v
					}
				}
				c.uninitLets = joined
			}
			if errName != "" && errOp == token.NEQ && thenExits {
				c.clearTaintForErr(errName)
			}
		}

	case *ast.GuardStmt:
		if s.GuardLetName != "" {
			if _, isAlias := mod.Aliases[s.GuardLetName]; isAlias {
				c.diags.Errorf(s.Pos, "name '%s' conflicts with module alias '%s'", s.GuardLetName, s.GuardLetName)
			}
			c.checkExpr(mod, s.GuardLetExpr, ctx, ss)
			var unwrappedType ast.TypeExpr
			if exprT := c.inferExprType(mod, s.GuardLetExpr, ss); exprT != nil {
				if opt, ok := exprT.(*ast.OptionalType); ok {
					unwrappedType = opt.Inner
				} else if !isNilType(exprT) {
					c.diags.Errorf(s.GuardLetExpr.Span(), "initializer for conditional binding must have Optional type, not '%s'", FormatType(exprT))
					unwrappedType = exprT
				}
			}
			// Check else block before binding GuardLetName in the enclosing scope.
			c.checkBlock(mod, s.Else, ctx, ss)
			if !blockAlwaysExits(s.Else) {
				c.diags.Errorf(s.Pos, "'guard' body must not fall through, consider using 'return', 'break', or 'continue'")
			}
			if name, ok := narrowedNilIdent(s.Cond); ok {
				if sym, found := ss.Current().Lookup(name); found {
					if opt, isOpt := sym.Type.(*ast.OptionalType); isOpt {
						ss.Current().Symbols.Set(name, &Symbol{Name: name, Kind: SymVar, IsLet: sym.IsLet, Type: opt.Inner, Pos: sym.Pos})
					}
				}
			}
			ss.Current().Define(&Symbol{Name: s.GuardLetName, Kind: SymVar, IsLet: true, Type: unwrappedType, Pos: s.Pos})
		} else {
			c.checkExpr(mod, s.Cond, ctx, ss)
			if condT := c.inferExprType(mod, s.Cond, ss); condT != nil && !isBoolType(condT) {
				c.diags.Errorf(s.Cond.Span(), "condition in 'guard' statement must be 'bool', got '%s'", FormatType(condT))
			}
			c.checkBlock(mod, s.Else, ctx, ss)
			if !blockAlwaysExits(s.Else) {
				c.diags.Errorf(s.Pos, "'guard' body must not fall through, consider using 'return', 'break', or 'continue'")
			}
			if name, ok := narrowedNilIdent(s.Cond); ok {
				if sym, found := ss.Current().Lookup(name); found {
					if opt, isOpt := sym.Type.(*ast.OptionalType); isOpt {
						ss.Current().Symbols.Set(name, &Symbol{Name: name, Kind: SymVar, IsLet: sym.IsLet, Type: opt.Inner, Pos: sym.Pos})
					}
				}
			}
		}

	case *ast.ForStmt:
		c.checkExpr(mod, s.Iter, ctx, ss)
		var elemType ast.TypeExpr
		if bin, ok := s.Iter.(*ast.BinaryExpr); ok && (bin.Op == token.RANGE_FULL || bin.Op == token.RANGE_HALF) {
			elemType = &ast.NamedType{Name: "i64"}
		} else if iterT := c.inferExprType(mod, s.Iter, ss); iterT != nil {
			switch t := iterT.(type) {
			case *ast.ArrayType:
				elemType = t.Elem
			case *ast.CSliceType:
				elemType = t.Elem
			case *ast.DictType:
				elemType = t.Key
			}
		}
		ss.Push()
		if s.VarName != "_" {
			ss.Current().Define(&Symbol{Name: s.VarName, Kind: SymVar, IsLet: true, Type: elemType, Pos: s.Pos})
		}
		c.checkBlock(mod, s.Body, ctx, ss)
		ss.Pop()

	case *ast.WhileStmt:
		c.checkExpr(mod, s.Cond, ctx, ss)
		if condT := c.inferExprType(mod, s.Cond, ss); condT != nil && !isBoolType(condT) {
			c.diags.Errorf(s.Cond.Span(), "condition in 'while' statement must be 'bool', got '%s'", FormatType(condT))
		}
		c.checkBlock(mod, s.Body, ctx, ss)

	case *ast.SwitchStmt:
		c.checkSwitchStmt(mod, s, ctx, ss)

	case *ast.BlockStmt:
		c.checkBlock(mod, s, ctx, ss)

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
		if id, ok := s.Target.(*ast.IdentExpr); ok && s.Op == token.ASSIGN && c.uninitLets != nil {
			if _, isUninit := c.uninitLets[id.Name]; isUninit {
				c.checkExpr(mod, s.Value, ctx, ss)
				if targetT := c.inferExprType(mod, s.Target, ss); targetT != nil {
					c.checkExprAssignable(mod, targetT, s.Value, ss, s.Value.Span(), "assignment")
				}
				delete(c.uninitLets, id.Name)
				break
			}
			if sym, found := ss.Current().Lookup(id.Name); found && sym.IsLet {
				c.diags.ErrorfCode(diagnostic.CodeImmutableError, s.Pos, "cannot reassign immutable 'let' constant '%s'", id.Name)
			}
		}
		c.checkExpr(mod, s.Target, ctx, ss)
		c.checkExpr(mod, s.Value, ctx, ss)
		if targetT := c.inferExprType(mod, s.Target, ss); targetT != nil {
			// Dict subscript write (`dict[k] = v`): inferIndexType returns V?, but assignment accepts V or nil.
			if idxExpr, ok := s.Target.(*ast.IndexExpr); ok {
				if _, isDict := c.inferExprType(mod, idxExpr.Object, ss).(*ast.DictType); isDict {
					c.checkExprAssignable(mod, targetT, s.Value, ss, s.Value.Span(), "assignment")
					break
				}
			}
			c.checkExprAssignable(mod, targetT, s.Value, ss, s.Value.Span(), "assignment")
		}

	case *ast.ReturnStmt:
		if s.Value != nil {
			c.checkExpr(mod, s.Value, ctx, ss)
		}
		if ctx.unknownClosure {
			return
		}
		if ctx.inInit {
			if s.Value != nil {
				if _, isSelf := s.Value.(*ast.SelfExpr); !isSelf {
					c.checkExprAssignable(mod, ctx.selfType, s.Value, ss, s.Value.Span(), "init return")
				}
			}
			return
		}
		if isVoidType(ctx.expectedRet) {
			if s.Value != nil {
				c.diags.Errorf(s.Pos, "void function cannot return a value")
			}
		} else {
			if s.Value == nil {
				c.diags.Errorf(s.Pos, "non-void function must return a value of type '%s'", FormatType(ctx.expectedRet))
			} else if tryExpr, isTry := s.Value.(*ast.TryExpr); isTry {
				if retFirst, ok := isNSErrorTuple(ctx.expectedRet); ok {
					c.checkExprAssignable(mod, retFirst, tryExpr, ss, s.Value.Span(), "return statement")
				} else {
					c.checkExprAssignable(mod, ctx.expectedRet, s.Value, ss, s.Value.Span(), "return statement")
				}
			} else {
				c.checkExprAssignable(mod, ctx.expectedRet, s.Value, ss, s.Value.Span(), "return statement")
			}
		}

	case *ast.ExprStmt:
		c.checkExpr(mod, s.Expr, ctx, ss)
		if call, isCall := s.Expr.(*ast.CallExpr); isCall {
			if retT := c.inferExprType(mod, call, ss); retT != nil {
				if _, isErrTup := isNSErrorTuple(retT); isErrTup {
					c.diags.WarnfCode(diagnostic.CodeUnusedReturn, s.Pos, "unused error tuple return value (use 'let (_, err) = ...', 'try', or 'else err { ... }')")
				}
			}
		}
	}
}

func (c *Checker) checkExpr(mod *ModuleInfo, expr ast.Expr, ctx checkCtx, ss *ScopeStack) {
	if expr == nil {
		return
	}
	area := "@noarc function"
	if ctx.inObject {
		area = "pure POD object method"
	}

	switch e := expr.(type) {
	case *ast.IdentExpr:
		if c.uninitLets != nil {
			if _, isUninit := c.uninitLets[e.Name]; isUninit {
				c.diags.ErrorfCode(diagnostic.CodeImmutableError, e.Pos, "cannot use 'let' constant '%s' before initialization", e.Name)
			}
		}
		c.checkIdentResolved(mod, e, ss, false)
	case *ast.StringLit:
		if ctx.inObject || ctx.inNoARC {
			c.diags.Errorf(e.Pos, "String literal is forbidden inside %s", area)
		}
	case *ast.InterpStringExpr:
		if ctx.inObject || ctx.inNoARC {
			c.diags.Errorf(e.Pos, "string interpolation is forbidden inside %s", area)
		}
		for _, part := range e.Parts {
			c.checkExpr(mod, part, ctx, ss)
		}
	case *ast.FormattedExpr:
		c.checkExpr(mod, e.Expr, ctx, ss)
	case *ast.ArrayLit:
		if ctx.inObject || ctx.inNoARC {
			c.diags.Errorf(e.Pos, "array literal (heap/ARC allocation) is forbidden inside %s", area)
		}
		for _, el := range e.Elems {
			c.checkExpr(mod, el, ctx, ss)
		}
	case *ast.CSliceInitExpr:
		if c.typeContainsARC(mod, e.Elem) {
			c.diags.Errorf(e.Pos, "@cSlice element type cannot contain ARC objects")
		}
		c.checkExpr(mod, e.Ptr, ctx, ss)
		c.checkExpr(mod, e.Count, ctx, ss)
		c.checkExprAssignable(mod, &ast.NamedType{Name: "@cPtr"}, e.Ptr, ss, e.Ptr.Span(), "@cSlice ptr argument")
		c.checkExprAssignable(mod, &ast.NamedType{Name: "i64"}, e.Count, ss, e.Count.Span(), "@cSlice count argument")
	case *ast.DictLit:
		if ctx.inObject || ctx.inNoARC {
			c.diags.Errorf(e.Pos, "dictionary literal (heap/ARC allocation) is forbidden inside %s", area)
		}
		for _, ent := range e.Entries {
			c.checkExpr(mod, ent.Key, ctx, ss)
			c.checkExpr(mod, ent.Value, ctx, ss)
		}
	case *ast.ClosureExpr:
		if ctx.inNoARC {
			c.diags.Errorf(e.Pos, "closure is forbidden inside @noarc function")
		}
		c.checkClosureNoInoutCapture(e.Body, ss)
		closureCtx := checkCtx{
			inObject:       ctx.inObject,
			inNoARC:        ctx.inNoARC,
			unknownClosure: e.ReturnType == nil,
			expectedRet:    e.ReturnType,
			selfType:       ctx.selfType,
		}
		if ss == nil {
			ss = NewScopeStack()
		}
		ss.Push()
		for _, p := range e.Params {
			ss.Current().Define(&Symbol{Name: p.Name, Kind: SymVar, IsLet: !p.IsVar && !p.IsInout, IsInout: p.IsInout, Type: p.Type, Pos: p.Pos})
		}
		c.checkBlock(mod, e.Body, closureCtx, ss)
		ss.Pop()
		if e.ReturnType != nil && !isVoidType(e.ReturnType) && !blockAlwaysReturns(e.Body) {
			c.diags.Errorf(e.Pos, "missing return in closure returning '%s'", FormatType(e.ReturnType))
		}
	case *ast.UnaryExpr:
		if e.Op == token.AMP {
			c.checkInoutOperand(mod, e.Pos, e.Operand, ss)
		}
		c.checkExpr(mod, e.Operand, ctx, ss)
		c.checkUnaryOp(mod, e, ss)
	case *ast.BinaryExpr:
		c.checkExpr(mod, e.Left, ctx, ss)
		c.checkExpr(mod, e.Right, ctx, ss)
		c.checkBinaryOp(mod, e, ss)
	case *ast.CastExpr:
		c.checkExpr(mod, e.Expr, ctx, ss)
	case *ast.TupleExpr:
		for _, el := range e.Elems {
			c.checkExpr(mod, el, ctx, ss)
		}
	case *ast.IndexExpr:
		c.checkExpr(mod, e.Object, ctx, ss)
		c.checkExpr(mod, e.Index, ctx, ss)
	case *ast.ForceUnwrapExpr:
		if id, ok := e.Expr.(*ast.IdentExpr); ok && c.tainted != nil {
			if errName, isTainted := c.tainted[id.Name]; isTainted {
				c.diags.ErrorWithHintCode(
					diagnostic.CodeUncheckedError,
					e.Pos,
					fmt.Sprintf("force-unwrapping '%s' before checking error '%s'", id.Name, errName),
					fmt.Sprintf("check 'if %s != nil { return; }' or 'if %s == nil { ... }' first (or use '??')", errName, errName),
				)
			}
		}
		c.checkExpr(mod, e.Expr, ctx, ss)
	case *ast.BitcastExpr:
		if (ctx.inNoARC || ctx.inObject) && e.Type != nil && c.typeContainsARC(mod, e.Type) {
			c.diags.ErrorfCode(diagnostic.CodeNoARCError, e.Pos, "bitcast target type cannot contain ARC type inside @noarc/object")
		}
		c.checkExpr(mod, e.Expr, ctx, ss)
	case *ast.TryExpr:
		c.checkExpr(mod, e.Expr, ctx, ss)
		if _, ok := isNSErrorTuple(c.inferExprType(mod, e.Expr, ss)); !ok {
			c.diags.ErrorWithHint(
				e.Pos,
				"'try' requires an expression returning a '(T?, NSError?)' or '(T, NSError?)' tuple",
				"use 'try' only with calls that return an error tuple as their second element",
			)
		}
		if _, ok := isNSErrorTuple(ctx.expectedRet); !ok {
			c.diags.ErrorWithHint(
				e.Pos,
				"'try' can only be used inside a function returning a '(_, NSError?)' tuple",
				"change the enclosing function's return type to '(T?, NSError?)' or handle the error with 'let (val, err) = ...'",
			)
		}
	case *ast.MemberExpr:
		// Check cross-module visibility: modOrAlias.symbol
		if id, ok := e.Object.(*ast.IdentExpr); ok {
			isLocal := false
			if ss != nil {
				if _, found := ss.Current().Lookup(id.Name); found {
					isLocal = true
				}
			}
			if !isLocal {
				if targetModName, isAlias := mod.Aliases[id.Name]; isAlias {
					c.checkImportedSymbolVisibility(targetModName, e.Member, e.Pos)
				} else if c.modules.Has(id.Name) {
					c.checkImportedSymbolVisibility(id.Name, e.Member, e.Pos)
				}
			}
		}
		c.checkExpr(mod, e.Object, ctx, ss)
	case *ast.CallExpr:
		for _, arg := range e.Args {
			if argT := c.inferExprType(mod, arg.Value, ss); argT != nil {
				if sz := c.estimatePODSize(mod, argT, 0); sz > 64 {
					c.diags.WarnfCode(diagnostic.CodeLargePODCopy, arg.Pos, "passing large POD object '%s' (~%d bytes) by value (consider 'inout')", FormatType(argT), sz)
				}
			}
		}
		c.checkCallExpr(mod, e, ctx, ss)
	}
}

func (c *Checker) checkCallExpr(mod *ModuleInfo, call *ast.CallExpr, ctx checkCtx, ss *ScopeStack) {
	if id, ok := call.Callee.(*ast.IdentExpr); ok {
		// Forbid ARC print/nslog/args/file I/O inside object methods and @noarc
		switch id.Name {
		case "print", "nslog", "args", "readFile", "writeFile", "fileExists", "isDirectory", "isRegularFile", "makeError", "fromCodePoint":
			if ctx.inObject || ctx.inNoARC {
				area := "@noarc function"
				if ctx.inObject {
					area = "pure POD object method"
				}
				c.diags.Errorf(call.Pos, "ARC-based '%s' is forbidden inside %s", id.Name, area)
			}
		}

		// Forbid memcpy/memset on ARC-containing tuple variables (SPEC §4.3)
		if id.Name == "memcpy" || id.Name == "memset" {
			for _, arg := range call.Args {
				if argID, ok := arg.Value.(*ast.IdentExpr); ok && ss != nil {
					if sym, found := ss.Current().Lookup(argID.Name); found && sym.Type != nil {
						if _, isTup := sym.Type.(*ast.TupleType); isTup && c.typeContainsARC(mod, sym.Type) {
							c.diags.Errorf(arg.Pos, "cannot pass ARC-containing tuple '%s' to '%s'", argID.Name, id.Name)
						}
					}
				}
			}
		}

		// Inside @noarc: forbid calling non-@noarc Owift functions, class constructors, and @effect(alloc|io) extern C funcs
		if ctx.inNoARC {
			if sym, found := mod.Scope.Lookup(id.Name); found {
				if sym.Kind == SymFunc && !sym.NoARC {
					c.diags.ErrorfCode(diagnostic.CodeNoARCError, call.Pos, "@noarc function cannot call non-@noarc function '%s'", id.Name)
				}
				if sym.Kind == SymClass {
					c.diags.ErrorfCode(diagnostic.CodeNoARCError, call.Pos, "@noarc function cannot allocate ARC class '%s'", id.Name)
				}
				if sym.Kind == SymExternFunc {
					if ext, ok := sym.Decl.(*ast.ExternFuncDecl); ok && (ext.Effect == "alloc" || ext.Effect == "io") {
						c.diags.ErrorfCode(diagnostic.CodeNoARCError, call.Pos, "@noarc function cannot call extern '%s' with @effect(%s)", id.Name, ext.Effect)
					}
				}
			}
		}
		if ctx.inObject {
			if sym, found := mod.Scope.Lookup(id.Name); found {
				if sym.Kind == SymClass {
					c.diags.ErrorfCode(diagnostic.CodePODError, call.Pos, "pure POD object method cannot allocate ARC class '%s'", id.Name)
				}
				if sym.Kind == SymExternFunc {
					if ext, ok := sym.Decl.(*ast.ExternFuncDecl); ok && (ext.Effect == "alloc" || ext.Effect == "io") {
						c.diags.ErrorfCode(diagnostic.CodePODError, call.Pos, "pure POD object method cannot call extern '%s' with @effect(%s)", id.Name, ext.Effect)
					}
				}
			}
		}

		// Check passing immutable variable to a `var` parameter
		if sym, found := mod.Scope.Lookup(id.Name); found && sym.Kind == SymFunc {
			if fnDecl, ok := sym.Decl.(*ast.FuncDecl); ok {
				for i, p := range fnDecl.Params {
					if p.IsVar && i < len(call.Args) {
						if argID, ok := call.Args[i].Value.(*ast.IdentExpr); ok && ss != nil {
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

	// Check mutating collection methods on immutable collection (driven by builtins.go)
	if mem, ok := call.Callee.(*ast.MemberExpr); ok && ss != nil {
		if objID, ok := mem.Object.(*ast.IdentExpr); ok {
			if sym, found := ss.Current().Lookup(objID.Name); found && sym.IsLet {
				if IsMutatingBuiltinMethod(sym.Type, mem.Member) {
					c.diags.ErrorWithHint(
						call.Pos,
						fmt.Sprintf("cannot call '%s' on immutable collection '%s'", mem.Member, objID.Name),
						fmt.Sprintf("declare '%s' with 'var' (or mark the parameter as 'var %s: ...')", objID.Name, objID.Name),
					)
				}
			}
		}
	}

	// Check Cocoa bridge API availability guard (IntroducedIn vs macos_min / @available)
	if rc := c.resolveBridgedMethod(mod, call, ss); rc != nil && rc.VersionGuard != "" {
		effectiveMin := c.bridge.MacOSMin
		if ctx.availVersion != "" && bridge.CompareVersions(ctx.availVersion, effectiveMin) > 0 {
			effectiveMin = ctx.availVersion
		}
		if bridge.CompareVersions(rc.VersionGuard, effectiveMin) > 0 {
			c.diags.ErrorWithHint(
				call.Pos,
				fmt.Sprintf("'%s' requires macOS %s, but macos_min is %s", rc.Selector, rc.VersionGuard, c.bridge.MacOSMin),
				fmt.Sprintf("guard with 'if @available(macOS %s) { ... }' or raise macos_min in owift.toml", rc.VersionGuard),
			)
		}
	}

	// Check mutating object method called on immutable `let` object
	if mem, ok := call.Callee.(*ast.MemberExpr); ok && ss != nil {
		if objID, ok := mem.Object.(*ast.IdentExpr); ok {
			if sym, found := ss.Current().Lookup(objID.Name); found && sym.IsLet {
				if nt, ok := sym.Type.(*ast.NamedType); ok {
					if fn := c.lookupMethodDecl(mod, nt, mem.Member); fn != nil && fn.Mutating {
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

	c.checkInoutCallArgs(mod, call, ss)

	if id, ok := call.Callee.(*ast.IdentExpr); ok {
		c.checkIdentResolved(mod, id, ss, true)
	} else {
		c.checkExpr(mod, call.Callee, ctx, ss)
	}
	for _, arg := range call.Args {
		c.checkExpr(mod, arg.Value, ctx, ss)
	}

	c.checkCallArityAndTypes(mod, call, ss)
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

func (c *Checker) checkInoutCallArgs(mod *ModuleInfo, call *ast.CallExpr, ss *ScopeStack) {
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
			if ss != nil {
				if _, isLocal := ss.Current().Lookup(objID.Name); isLocal {
					break
				}
			}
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
		case *ast.GuardStmt:
			walkExpr(s.Cond)
			walkExpr(s.GuardLetExpr)
			if s.Else != nil {
				for _, st := range s.Else.Stmts {
					walkStmt(st)
				}
			}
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
		case *ast.SwitchStmt:
			walkExpr(s.Value)
			for _, sc := range s.Cases {
				for _, p := range sc.Patterns {
					walkExpr(p)
				}
				for _, st := range sc.Body {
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
	case *ast.CArrayType:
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
		if c.isActiveTypeParam(n) {
			return false
		}
		for _, a := range n.TypeArgs {
			if c.typeContainsARC(mod, a) {
				return true
			}
		}
		switch n.Name {
		case "i8", "ui8", "i16", "ui16", "i32", "ui32", "i64", "ui64",
			"isize", "usize", "int", "uint", "f32", "f64", "float", "double",
			"bool", "void", "Void", "@cPtr", "@cStr":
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
		if canonMod, sym := c.resolveNamedType(mod, n); sym != nil {
			if sym.Kind == SymObject {
				return false
			}
			if sym.Kind == SymEnum {
				if ed, ok := sym.Decl.(*ast.EnumDecl); ok && ed.HasAssociatedValues() {
					enumMod := mod
					if tm, ok := c.modules.Get(canonMod); ok {
						enumMod = tm
					}
					for _, ec := range ed.Cases {
						for _, pt := range ec.Payload {
							if c.typeContainsARC(enumMod, pt) {
								return true
							}
						}
					}
				}
				return false
			}
			return true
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

func narrowedNilIdent(cond ast.Expr) (string, bool) {
	bin, ok := cond.(*ast.BinaryExpr)
	if !ok || bin.Op != token.NEQ {
		return "", false
	}
	if id, ok := bin.Left.(*ast.IdentExpr); ok {
		if _, isNil := bin.Right.(*ast.NilLit); isNil {
			return id.Name, true
		}
	}
	if id, ok := bin.Right.(*ast.IdentExpr); ok {
		if _, isNil := bin.Left.(*ast.NilLit); isNil {
			return id.Name, true
		}
	}
	return "", false
}

func (c *Checker) estimatePODSize(mod *ModuleInfo, t ast.TypeExpr, depth int) int {
	if t == nil || depth > 4 {
		return 0
	}
	switch n := t.(type) {
	case *ast.CArrayType:
		return c.estimatePODSize(mod, n.Elem, depth+1) * int(n.Len)
	case *ast.NamedType:
		switch n.Name {
		case "i8", "ui8", "bool":
			return 1
		case "i16", "ui16":
			return 2
		case "i32", "ui32", "f32", "float":
			return 4
		case "i64", "ui64", "isize", "usize", "int", "uint", "f64", "double", "@cPtr", "@cStr":
			return 8
		}
		targetMod := mod
		if n.Module != "" && mod != nil {
			mName := n.Module
			if resolved, isAlias := mod.Aliases[n.Module]; isAlias {
				mName = resolved
			}
			if m, ok := c.modules.Get(mName); ok {
				targetMod = m
			}
		}
		if targetMod != nil {
			if sym, ok := targetMod.Scope.Lookup(n.Name); ok && sym.Kind == SymObject {
				if obj, ok := sym.Decl.(*ast.ObjectDecl); ok {
					total := 0
					for _, mem := range obj.Members {
						if vd, ok := mem.(*ast.VarDecl); ok {
							total += c.estimatePODSize(targetMod, vd.Type, depth+1)
						}
					}
					return total
				}
			}
		}
	}
	return 0
}

func (c *Checker) isTaggedValueOptional(mod *ModuleInfo, inner ast.TypeExpr) bool {
	if _, isCPtr := inner.(*ast.CPtrType); isCPtr {
		return false
	}
	nt, ok := inner.(*ast.NamedType)
	if !ok {
		return false
	}
	switch nt.Name {
	case "i8", "ui8", "i16", "ui16", "i32", "ui32", "i64", "ui64",
		"isize", "usize", "int", "uint", "f32", "f64", "float", "double",
		"bool", "NSRect", "NSPoint", "NSSize":
		return true
	}
	if mod != nil {
		if sym, ok := mod.Scope.Lookup(nt.Name); ok {
			return sym.Kind == SymObject || sym.Kind == SymEnum
		}
	}
	return false
}

func isNSErrorTuple(t ast.TypeExpr) (ast.TypeExpr, bool) {
	tt, ok := t.(*ast.TupleType)
	if !ok || len(tt.Elems) != 2 {
		return nil, false
	}
	errT := tt.Elems[1]
	if opt, isOpt := errT.(*ast.OptionalType); isOpt {
		errT = opt.Inner
	}
	nt, ok := errT.(*ast.NamedType)
	if !ok || nt.Name != "NSError" {
		return nil, false
	}
	return tt.Elems[0], true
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
	if c.bridge == nil {
		return false
	}
	cur := superName
	for cur != "" {
		cls, ok := c.bridge.Classes[cur]
		if !ok {
			break
		}
		for sel := range cls.Methods {
			if sel == methodName || strings.HasPrefix(sel, methodName+":") {
				return true
			}
		}
		cur = cls.Superclass
	}
	visited := make(map[string]bool)
	var checkProto func(name string) bool
	checkProto = func(name string) bool {
		if visited[name] {
			return false
		}
		visited[name] = true
		proto, ok := c.bridge.Protocols[name]
		if !ok {
			return false
		}
		for sel := range proto.Methods {
			if sel == methodName || strings.HasPrefix(sel, methodName+":") {
				return true
			}
		}
		for _, parent := range proto.Inherits {
			if checkProto(parent) {
				return true
			}
		}
		return false
	}
	for _, pName := range protocols {
		if checkProto(pName) {
			return true
		}
	}
	return false
}

// SanitizeTypeName implements the recursive tuple/optional mangling rule (SPEC §4.3).
func SanitizeTypeName(t ast.TypeExpr, curMod string) string {
	if t == nil {
		return "void"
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
	case *ast.CArrayType:
		return fmt.Sprintf("carray_%s_%d", SanitizeTypeName(n.Elem, curMod), n.Len)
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

// CArrayStructName returns `_ow_carray_<SanitizedType>_<Len>` for fixed-size C stack buffers.
func CArrayStructName(elem ast.TypeExpr, length int64, curMod string) string {
	return fmt.Sprintf("_ow_carray_%s_%d", SanitizeTypeName(elem, curMod), length)
}

func extractErrNilCheck(cond ast.Expr) (string, token.Kind) {
	bin, ok := cond.(*ast.BinaryExpr)
	if !ok || (bin.Op != token.EQ && bin.Op != token.NEQ) {
		return "", token.ILLEGAL
	}
	if id, ok := bin.Left.(*ast.IdentExpr); ok {
		if _, isNil := bin.Right.(*ast.NilLit); isNil {
			return id.Name, bin.Op
		}
	}
	if id, ok := bin.Right.(*ast.IdentExpr); ok {
		if _, isNil := bin.Left.(*ast.NilLit); isNil {
			return id.Name, bin.Op
		}
	}
	return "", token.ILLEGAL
}

func (c *Checker) clearTaintForErr(errName string) {
	for val, e := range c.tainted {
		if e == errName {
			delete(c.tainted, val)
		}
	}
}

func cloneTaintMap(src map[string]string) map[string]string {
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func clonePosMap(src map[string]token.Pos) map[string]token.Pos {
	dst := make(map[string]token.Pos, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func stmtAlwaysExits(s ast.Stmt) bool {
	if s == nil {
		return false
	}
	switch st := s.(type) {
	case *ast.BlockStmt:
		return blockAlwaysExits(st)
	case *ast.ReturnStmt, *ast.BreakStmt, *ast.ContinueStmt:
		return true
	case *ast.IfStmt:
		return st.Else != nil && blockAlwaysExits(st.Then) && stmtAlwaysExits(st.Else)
	}
	return false
}
