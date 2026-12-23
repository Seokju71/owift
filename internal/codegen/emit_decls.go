package codegen

import (
	"fmt"
	"strings"

	"owift/internal/analyzer"
	"owift/internal/ast"
	"owift/internal/diagnostic"
)

func (g *Generator) emitHeaderDecl(h *lineWriter, mod *analyzer.ModuleInfo, d ast.Decl) {
	switch n := d.(type) {
	case *ast.EnumDecl:
		if n.Exported {
			g.emitEnum(h, mod, n)
		}
	case *ast.ObjectDecl:
		if n.Exported && len(n.TypeParams) == 0 {
			g.emitObjectHeader(h, mod, n)
		}
	case *ast.ProtocolDecl:
		if n.Exported {
			g.emitProtocol(h, mod, n)
		}
	case *ast.ClassDecl:
		if n.Exported {
			g.emitClassInterface(h, mod, n)
		}
	case *ast.FuncDecl:
		if n.Exported && n.Name != "main" && len(n.TypeParams) == 0 {
			h.writelnMapped(n.Pos, diagnostic.OriginInternalBug, g.funcSignature(mod, n, false)+";")
		}
	case *ast.ExternFuncDecl:
		g.emitExternDecl(h, mod, n)
	case *ast.VarDecl:
		if n.Exported {
			t := n.Type
			if t == nil && n.Init != nil {
				t = g.inferExprType(mod, n.Init, nil)
			}
			h.writelnMapped(n.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("extern %s;", g.cDecl(mod, t, MangleSymbol(mod.Name, n.Name))))
		}
	}
}

func (g *Generator) emitPrivateDeclForward(m *lineWriter, mod *analyzer.ModuleInfo, d ast.Decl) {
	switch n := d.(type) {
	case *ast.EnumDecl:
		if !n.Exported {
			g.emitEnum(m, mod, n)
		}
	case *ast.ObjectDecl:
		if !n.Exported && len(n.TypeParams) == 0 {
			g.emitObjectHeader(m, mod, n)
		}
	case *ast.ProtocolDecl:
		if !n.Exported {
			g.emitProtocol(m, mod, n)
		}
	case *ast.ClassDecl:
		if !n.Exported {
			g.emitClassInterface(m, mod, n)
		}
	case *ast.FuncDecl:
		if !n.Exported && n.Name != "main" && len(n.TypeParams) == 0 {
			isStatic := !(g.TestMode && IsTestFunc(n))
			m.writelnMapped(n.Pos, diagnostic.OriginInternalBug, g.funcSignature(mod, n, isStatic)+";")
		}
	case *ast.VarDecl:
		t := n.Type
		if t == nil && n.Init != nil {
			t = g.inferExprType(mod, n.Init, nil)
		}
		prefix := ""
		if !n.Exported {
			prefix = "static "
		}
		decl := g.cDecl(mod, t, MangleSymbol(mod.Name, n.Name))
		if n.Init != nil {
			m.writelnMapped(n.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s%s = %s;", prefix, decl, g.emitExpr(mod, n.Init, nil)))
		} else {
			m.writelnMapped(n.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s%s;", prefix, decl))
		}
	}
}

func (g *Generator) enumHasARCPayload(mod *analyzer.ModuleInfo, e *ast.EnumDecl) bool {
	for _, ec := range e.Cases {
		for _, pt := range ec.Payload {
			if !g.isValueType(mod, pt) {
				return true
			}
		}
	}
	return false
}

func (g *Generator) emitEnum(w *lineWriter, mod *analyzer.ModuleInfo, e *ast.EnumDecl) {
	mangled := MangleSymbol(mod.Name, e.Name)
	if !e.HasAssociatedValues() {
		rawC := "NSInteger"
		if e.RawType != nil {
			rawC = g.cType(mod, e.RawType)
		}
		macro := "NS_ENUM"
		if e.IsFlags {
			macro = "NS_OPTIONS"
		}
		w.writelnMapped(e.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("typedef %s(%s, %s) {", macro, rawC, mangled))
		for _, c := range e.Cases {
			caseSym := mangled + "_" + c.Name
			if c.Value != nil {
				w.writeln(fmt.Sprintf("    %s = %s,", caseSym, g.emitExpr(mod, c.Value, nil)))
			} else {
				w.writeln(fmt.Sprintf("    %s,", caseSym))
			}
		}
		w.writeln("};")
		w.writeln("")
		return
	}

	// Associated-value enum (Tagged Union for pure POD, ARC-safe struct when any payload holds ARC)
	tagType := mangled + "_Tag"
	w.writelnMapped(e.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("typedef NS_ENUM(NSInteger, %s) {", tagType))
	for i, c := range e.Cases {
		w.writeln(fmt.Sprintf("    %s_%s = %d,", tagType, c.Name, i))
	}
	w.writeln("};")

	hasARC := g.enumHasARCPayload(mod, e)
	containerKw := "union"
	if hasARC {
		containerKw = "struct"
	}
	w.writeln("typedef struct {")
	w.writeln(fmt.Sprintf("    %s tag;", tagType))
	w.writeln(fmt.Sprintf("    %s {", containerKw))
	for _, c := range e.Cases {
		if len(c.Payload) == 0 {
			continue
		}
		var fields []string
		for i, pt := range c.Payload {
			fields = append(fields, fmt.Sprintf("%s _%d;", g.cStructFieldType(mod, pt), i))
		}
		w.writeln(fmt.Sprintf("        struct { %s } %s;", strings.Join(fields, " "), SafeLocalIdent(c.Name)))
	}
	w.writeln("    } data;")
	w.writeln(fmt.Sprintf("} %s;", mangled))

	// Static inline constructors for every case
	for _, c := range e.Cases {
		ctorName := mangled + "_" + c.Name
		if len(c.Payload) == 0 {
			w.writeln(fmt.Sprintf("static inline %s %s(void) { %s _r = { 0 }; _r.tag = %s_%s; return _r; }",
				mangled, ctorName, mangled, tagType, c.Name))
			continue
		}
		var params []string
		var assigns []string
		safeCase := SafeLocalIdent(c.Name)
		for i, pt := range c.Payload {
			pName := fmt.Sprintf("_%d", i)
			params = append(params, g.cDecl(mod, pt, pName))
			assigns = append(assigns, fmt.Sprintf("_r.data.%s.%s = %s;", safeCase, pName, pName))
		}
		w.writeln(fmt.Sprintf("static inline %s %s(%s) { %s _r = { 0 }; _r.tag = %s_%s; %s return _r; }",
			mangled, ctorName, strings.Join(params, ", "), mangled, tagType, c.Name, strings.Join(assigns, " ")))
	}
	w.writeln("")
}

func (g *Generator) emitObjectHeader(w *lineWriter, mod *analyzer.ModuleInfo, obj *ast.ObjectDecl) {
	mangled := MangleSymbol(mod.Name, obj.Name)
	w.writelnMapped(obj.Pos, diagnostic.OriginInternalBug, "typedef struct {")
	for _, mem := range obj.Members {
		if v, ok := mem.(*ast.VarDecl); ok {
			w.writeln(fmt.Sprintf("    %s;", g.cDecl(mod, v.Type, SafeLocalIdent(v.Name))))
		}
	}
	w.writeln(fmt.Sprintf("} %s;", mangled))
	for _, mem := range obj.Members {
		if fn, ok := mem.(*ast.FuncDecl); ok {
			isStatic := !obj.Exported || !fn.Exported
			w.writeln(g.objectMethodSignature(mod, obj.Name, fn, isStatic) + ";")
		}
	}
	w.writeln("")
}

func (g *Generator) emitProtocol(w *lineWriter, mod *analyzer.ModuleInfo, p *ast.ProtocolDecl) {
	mangled := MangleSymbol(mod.Name, p.Name)
	// Explicit inheritance only (no implicit <NSObject>) per SPEC §4.2
	bases := ""
	if len(p.Bases) > 0 {
		resolved := make([]string, len(p.Bases))
		for i, b := range p.Bases {
			if sym, ok := mod.Scope.Lookup(b); ok && sym.Kind == analyzer.SymProtocol {
				resolved[i] = MangleSymbol(mod.Name, b)
			} else {
				resolved[i] = b
			}
		}
		bases = " <" + strings.Join(resolved, ", ") + ">"
	}
	w.writelnMapped(p.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("@protocol %s%s", mangled, bases))
	for _, mem := range p.Members {
		if fn, ok := mem.(*ast.FuncDecl); ok {
			w.writeln(g.objcMethodHeader(mod, fn) + ";")
		}
	}
	w.writeln("@end")
	w.writeln("")
}

func (g *Generator) emitClassInterface(w *lineWriter, mod *analyzer.ModuleInfo, cls *ast.ClassDecl) {
	mangled := MangleSymbol(mod.Name, cls.Name)
	super := "NSObject"
	var protos []string
	for i, b := range cls.Bases {
		if i == 0 && !g.isProtocolName(mod, b) {
			if sym, ok := mod.Scope.Lookup(b); ok && sym.Kind == analyzer.SymClass {
				super = MangleSymbol(mod.Name, b)
			} else {
				super = b
			}
		} else {
			if sym, ok := mod.Scope.Lookup(b); ok && sym.Kind == analyzer.SymProtocol {
				protos = append(protos, MangleSymbol(mod.Name, b))
			} else {
				protos = append(protos, b)
			}
		}
	}
	protoClause := ""
	if len(protos) > 0 {
		protoClause = " <" + strings.Join(protos, ", ") + ">"
	}
	w.writelnMapped(cls.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("@interface %s : %s%s", mangled, super, protoClause))
	for _, mem := range cls.Members {
		switch mm := mem.(type) {
		case *ast.VarDecl:
			attr := "strong"
			if mm.IsWeak {
				attr = "weak"
			} else if mm.IsUnowned {
				attr = "unsafe_unretained"
			} else if isClosureType(mm.Type) {
				attr = "copy"
			} else if g.isValueType(mod, mm.Type) {
				attr = "assign"
			} else if opt, isOpt := mm.Type.(*ast.OptionalType); isOpt {
				if g.isValueType(mod, opt.Inner) {
					attr = "assign"
				}
			}
			propDecl := g.cDecl(mod, mm.Type, SafeLocalIdent(mm.Name))
			if !mm.IsLet {
				switch pt := mm.Type.(type) {
				case *ast.ArrayType:
					propDecl = "NSMutableArray * " + SafeLocalIdent(mm.Name)
				case *ast.DictType:
					propDecl = "NSMutableDictionary * " + SafeLocalIdent(mm.Name)
				case *ast.NamedType:
					if pt.Name == "Set" && pt.Module == "" {
						propDecl = "NSMutableSet * " + SafeLocalIdent(mm.Name)
					}
				}
			}
			w.writeln(fmt.Sprintf("@property (nonatomic, %s) %s;", attr, propDecl))
		case *ast.FuncDecl:
			w.writeln(g.objcMethodHeader(mod, mm) + ";")
		}
	}
	w.writeln("@end")
	w.writeln("")
}

func (g *Generator) emitExternDecl(w *lineWriter, mod *analyzer.ModuleInfo, ext *ast.ExternFuncDecl) {
	ret := g.cType(mod, ext.ReturnType)
	var params []string
	for _, p := range ext.Params {
		params = append(params, g.cDecl(mod, p.Type, SafeLocalIdent(p.Name)))
	}
	if ext.Variadic {
		params = append(params, "...")
	}
	paramStr := "void"
	if len(params) > 0 {
		paramStr = strings.Join(params, ", ")
	}
	w.writelnMapped(ext.Pos, diagnostic.OriginFFIMismatch, fmt.Sprintf("extern %s %s(%s);", ret, ext.Name, paramStr))
}

func (g *Generator) emitImplDecl(m *lineWriter, mod *analyzer.ModuleInfo, d ast.Decl) {
	switch n := d.(type) {
	case *ast.FuncDecl:
		if len(n.TypeParams) > 0 {
			return
		}
		isStatic := !n.Exported && !(g.TestMode && IsTestFunc(n))
		g.curRetCType = g.cType(mod, n.ReturnType)
		g.curRetType = n.ReturnType
		m.writelnMapped(n.Pos, diagnostic.OriginInternalBug, g.funcSignature(mod, n, isStatic)+" {")
		if n.NoARC {
			m.writeln("    OWIFT_NOARC_ENTER();")
		}
		localTypes := make(map[string]ast.TypeExpr)
		g.inoutVars = make(map[string]bool)
		for _, p := range n.Params {
			localTypes[p.Name] = p.Type
			if p.IsInout {
				g.inoutVars[p.Name] = true
			}
		}
		g.blockVars = collectClosureMutatedVars(n.Body)
		g.emitBlockStmts(m, mod, n.Body, "    ", localTypes)
		g.blockVars = nil
		g.inoutVars = nil
		m.writeln("}")
		m.writeln("")
		g.curRetCType = ""
		g.curRetType = nil

	case *ast.ObjectDecl:
		if len(n.TypeParams) > 0 {
			return
		}
		for _, mem := range n.Members {
			if fn, ok := mem.(*ast.FuncDecl); ok {
				isStatic := !n.Exported || !fn.Exported
				g.curRetType = fn.ReturnType
				m.writelnMapped(fn.Pos, diagnostic.OriginInternalBug, g.objectMethodSignature(mod, n.Name, fn, isStatic)+" {")
				localTypes := make(map[string]ast.TypeExpr)
				localTypes["self"] = &ast.NamedType{Name: n.Name}
				g.inoutVars = make(map[string]bool)
				for _, p := range fn.Params {
					localTypes[p.Name] = p.Type
					if p.IsInout {
						g.inoutVars[p.Name] = true
					}
				}
				g.inMutatingObj = fn.Mutating
				g.curRetCType = g.cType(mod, fn.ReturnType)
				g.emitBlockStmts(m, mod, fn.Body, "    ", localTypes)
				g.inMutatingObj = false
				g.inoutVars = nil
				g.curRetCType = ""
				g.curRetType = nil
				m.writeln("}")
				m.writeln("")
			}
		}

	case *ast.ClassDecl:
		mangled := MangleSymbol(mod.Name, n.Name)
		m.writelnMapped(n.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("@implementation %s", mangled))
		hasCustomInit := false
		var initFields []*ast.VarDecl
		for _, mem := range n.Members {
			if _, ok := mem.(*ast.InitDecl); ok {
				hasCustomInit = true
			} else if vd, ok := mem.(*ast.VarDecl); ok && vd.Init != nil {
				initFields = append(initFields, vd)
			}
		}
		if !hasCustomInit && len(initFields) > 0 {
			m.writeln("- (instancetype)init {")
			m.writeln("    self = [super init];")
			m.writeln("    if (self) {")
			for _, vd := range initFields {
				var initCode string
				if !vd.IsLet {
					if _, isArr := vd.Type.(*ast.ArrayType); isArr {
						if al, ok := vd.Init.(*ast.ArrayLit); ok && len(al.Elems) == 0 {
							initCode = "[NSMutableArray array]"
						}
					} else if _, isDict := vd.Type.(*ast.DictType); isDict {
						if dl, ok := vd.Init.(*ast.DictLit); ok && len(dl.Entries) == 0 {
							initCode = "[NSMutableDictionary dictionary]"
						}
					}
				}
				if initCode == "" {
					initCode = g.emitExprExpected(mod, vd.Init, vd.Type, nil)
					if !vd.IsLet {
						if _, isArr := vd.Type.(*ast.ArrayType); isArr {
							initCode = fmt.Sprintf("[(%s) mutableCopy]", initCode)
						} else if _, isDict := vd.Type.(*ast.DictType); isDict {
							initCode = fmt.Sprintf("[(%s) mutableCopy]", initCode)
						}
					}
				}
				m.writelnMapped(vd.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("        self.%s = %s;", SafeLocalIdent(vd.Name), initCode))
			}
			m.writeln("    }")
			m.writeln("    return self;")
			m.writeln("}")
		}
		for _, mem := range n.Members {
			switch mm := mem.(type) {
			case *ast.FuncDecl:
				g.curRetCType = g.cType(mod, mm.ReturnType)
				g.curRetType = mm.ReturnType
				m.writelnMapped(mm.Pos, diagnostic.OriginInternalBug, g.objcMethodHeader(mod, mm)+" {")
				localTypes := make(map[string]ast.TypeExpr)
				localTypes["self"] = &ast.NamedType{Name: n.Name}
				g.inoutVars = make(map[string]bool)
				for _, p := range mm.Params {
					localTypes[p.Name] = p.Type
					if p.IsInout {
						g.inoutVars[p.Name] = true
					}
				}
				g.emitBlockStmts(m, mod, mm.Body, "    ", localTypes)
				g.inoutVars = nil
				g.curRetCType = ""
				g.curRetType = nil
				m.writeln("}")
			case *ast.DeinitDecl:
				m.writelnMapped(mm.Pos, diagnostic.OriginInternalBug, "- (void)dealloc {")
				localTypes := map[string]ast.TypeExpr{"self": &ast.NamedType{Name: n.Name}}
				g.emitBlockStmts(m, mod, mm.Body, "    ", localTypes)
				m.writeln("}")
			}
		}
		m.writeln("@end")
		m.writeln("")

	case *ast.RawObjCStmt:
		g.emitRawObjC(m, n, "")
	}
}

