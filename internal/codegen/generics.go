package codegen

import (
	"fmt"
	"strings"

	"owift/internal/analyzer"
	"owift/internal/ast"
	"owift/internal/diagnostic"
)

func (g *Generator) applySubst(t ast.TypeExpr) ast.TypeExpr {
	if len(g.typeSubst) == 0 || t == nil {
		return t
	}
	return analyzer.SubstituteType(t, g.typeSubst)
}

func (g *Generator) canonicalizeTypeForMono(mod *analyzer.ModuleInfo, t ast.TypeExpr) ast.TypeExpr {
	t = g.applySubst(t)
	if t == nil {
		return nil
	}
	switch n := t.(type) {
	case *ast.NamedType:
		var newArgs []ast.TypeExpr
		if len(n.TypeArgs) > 0 {
			newArgs = make([]ast.TypeExpr, len(n.TypeArgs))
			for i, a := range n.TypeArgs {
				newArgs[i] = g.canonicalizeTypeForMono(mod, a)
			}
		}
		if n.Module != "" {
			canonMod := n.Module
			if mod != nil {
				if resolved, ok := mod.Aliases[n.Module]; ok {
					canonMod = resolved
				}
			}
			return &ast.NamedType{Pos: n.Pos, Module: canonMod, Name: n.Name, TypeArgs: newArgs}
		}
		if mod != nil {
			if sym, ok := mod.Scope.Lookup(n.Name); ok &&
				(sym.Kind == analyzer.SymObject || sym.Kind == analyzer.SymClass || sym.Kind == analyzer.SymEnum) {
				return &ast.NamedType{Pos: n.Pos, Module: mod.Name, Name: n.Name, TypeArgs: newArgs}
			}
		}
		return &ast.NamedType{Pos: n.Pos, Name: n.Name, TypeArgs: newArgs}
	case *ast.OptionalType:
		return &ast.OptionalType{Pos: n.Pos, Inner: g.canonicalizeTypeForMono(mod, n.Inner)}
	case *ast.ArrayType:
		return &ast.ArrayType{Pos: n.Pos, Elem: g.canonicalizeTypeForMono(mod, n.Elem)}
	case *ast.CSliceType:
		return &ast.CSliceType{Pos: n.Pos, Elem: g.canonicalizeTypeForMono(mod, n.Elem)}
	case *ast.CPtrType:
		return &ast.CPtrType{Pos: n.Pos, Elem: g.canonicalizeTypeForMono(mod, n.Elem)}
	case *ast.DictType:
		return &ast.DictType{
			Pos:   n.Pos,
			Key:   g.canonicalizeTypeForMono(mod, n.Key),
			Value: g.canonicalizeTypeForMono(mod, n.Value),
		}
	case *ast.TupleType:
		elems := make([]ast.TypeExpr, len(n.Elems))
		for i, el := range n.Elems {
			elems[i] = g.canonicalizeTypeForMono(mod, el)
		}
		return &ast.TupleType{Pos: n.Pos, Elems: elems}
	default:
		return t
	}
}

func (g *Generator) canonicalizeTypeArgs(mod *analyzer.ModuleInfo, typeArgs []ast.TypeExpr) []ast.TypeExpr {
	out := make([]ast.TypeExpr, len(typeArgs))
	for i, a := range typeArgs {
		out[i] = g.canonicalizeTypeForMono(mod, a)
	}
	return out
}

func (g *Generator) callTypeArgs(mod *analyzer.ModuleInfo, e *ast.CallExpr) []ast.TypeExpr {
	raw := e.TypeArgs
	if len(raw) == 0 && g.analysis != nil && g.analysis.InferredTypeArgs != nil {
		raw = g.analysis.InferredTypeArgs[e]
	}
	if len(raw) == 0 {
		return nil
	}
	out := make([]ast.TypeExpr, len(raw))
	for i, a := range raw {
		out[i] = g.applySubst(a)
	}
	return out
}

// typeArgsVisibleInOwner returns true if every user-defined type in typeArgs
// belongs to ownerMod or one of ownerMod's direct imports (and is exported if from another module).
func (g *Generator) typeArgsVisibleInOwner(ownerMod *analyzer.ModuleInfo, typeArgs []ast.TypeExpr) bool {
	if ownerMod == nil {
		return false
	}
	impSet := make(map[string]bool, len(ownerMod.Imports))
	for _, imp := range ownerMod.Imports {
		impSet[imp] = true
	}
	var check func(t ast.TypeExpr) bool
	check = func(t ast.TypeExpr) bool {
		if t == nil {
			return true
		}
		switch n := t.(type) {
		case *ast.NamedType:
			for _, a := range n.TypeArgs {
				if !check(a) {
					return false
				}
			}
			if n.Module != "" && n.Module != ownerMod.Name && !impSet[n.Module] {
				return false
			}
			return true
		case *ast.OptionalType:
			return check(n.Inner)
		case *ast.ArrayType:
			return check(n.Elem)
		case *ast.CSliceType:
			return check(n.Elem)
		case *ast.CPtrType:
			return check(n.Elem)
		case *ast.DictType:
			return check(n.Key) && check(n.Value)
		case *ast.TupleType:
			for _, el := range n.Elems {
				if !check(el) {
					return false
				}
			}
			return true
		}
		return true
	}
	for _, a := range typeArgs {
		if !check(a) {
			return false
		}
	}
	return true
}

// typeArgsContainPrivateSymbol reports whether any typeArg refers to a non-exported
// symbol in its declaring module (in which case it must be emitted in .m rather than .h).
func (g *Generator) typeArgsContainPrivateSymbol(typeArgs []ast.TypeExpr) bool {
	if g.analysis == nil {
		return false
	}
	var check func(t ast.TypeExpr) bool
	check = func(t ast.TypeExpr) bool {
		if t == nil {
			return false
		}
		switch n := t.(type) {
		case *ast.NamedType:
			for _, a := range n.TypeArgs {
				if check(a) {
					return true
				}
			}
			if n.Module != "" {
				if tm, ok := g.analysis.Modules.Get(n.Module); ok {
					if sym, ok := tm.Scope.Lookup(n.Name); ok && !sym.Exported {
						return true
					}
				}
			}
			return false
		case *ast.OptionalType:
			return check(n.Inner)
		case *ast.ArrayType:
			return check(n.Elem)
		case *ast.CSliceType:
			return check(n.Elem)
		case *ast.CPtrType:
			return check(n.Elem)
		case *ast.DictType:
			return check(n.Key) || check(n.Value)
		case *ast.TupleType:
			for _, el := range n.Elems {
				if check(el) {
					return true
				}
			}
		}
		return false
	}
	for _, a := range typeArgs {
		if check(a) {
			return true
		}
	}
	return false
}

func (g *Generator) monoTarget(ownerModName, useModName string, exported bool, typeArgs []ast.TypeExpr) (targetMod string, inHeader bool) {
	if g.analysis == nil {
		return ownerModName, exported
	}
	ownerMod, ok := g.analysis.Modules.Get(ownerModName)
	if !ok {
		return ownerModName, exported
	}
	if g.typeArgsVisibleInOwner(ownerMod, typeArgs) {
		inHdr := exported && !g.typeArgsContainPrivateSymbol(typeArgs)
		return ownerModName, inHdr
	}
	// Type arguments come from useMod (not imported by ownerMod): emit in useMod.m
	return useModName, false
}

func (g *Generator) emitMonomorphized(w *lineWriter, mod *analyzer.ModuleInfo, inHeader bool) {
	if g.analysis == nil {
		return
	}

	// 1. Emit monomorphized POD object structs and their static inline methods first
	for _, inst := range g.analysis.GenericObjects {
		ownerMod, ok := g.analysis.Modules.Get(inst.OwnerMod)
		if !ok {
			continue
		}
		sym, ok := ownerMod.Scope.Lookup(inst.Name)
		if !ok {
			continue
		}
		obj, ok := sym.Decl.(*ast.ObjectDecl)
		if !ok || len(obj.TypeParams) == 0 {
			continue
		}
		tMod, tHdr := g.monoTarget(inst.OwnerMod, inst.UseMod, obj.Exported, inst.TypeArgs)
		if tMod != mod.Name || tHdr != inHeader {
			continue
		}
		g.emitMonoObjectDef(w, inst, ownerMod, obj)
	}

	// 2. Emit monomorphized generic functions
	for _, inst := range g.analysis.GenericFuncs {
		ownerMod, ok := g.analysis.Modules.Get(inst.OwnerMod)
		if !ok {
			continue
		}
		sym, ok := ownerMod.Scope.Lookup(inst.Name)
		if !ok {
			continue
		}
		fn, ok := sym.Decl.(*ast.FuncDecl)
		if !ok || len(fn.TypeParams) == 0 {
			continue
		}
		tMod, tHdr := g.monoTarget(inst.OwnerMod, inst.UseMod, fn.Exported, inst.TypeArgs)
		if tMod != mod.Name || tHdr != inHeader {
			continue
		}
		g.emitMonoFuncDef(w, inst, ownerMod, fn)
	}
}

func (g *Generator) emitMonoObjectDef(w *lineWriter, inst *analyzer.GenericObjectInst, ownerMod *analyzer.ModuleInfo, obj *ast.ObjectDecl) {
	prevSubst := g.typeSubst
	g.typeSubst = analyzer.BuildTypeSubst(obj.TypeParams, inst.TypeArgs)
	defer func() { g.typeSubst = prevSubst }()

	guard := "_OW_MONO_" + inst.Mangled
	w.writeln(fmt.Sprintf("#ifndef %s", guard))
	w.writeln(fmt.Sprintf("#define %s", guard))
	w.writelnMapped(obj.Pos, diagnostic.OriginInternalBug, "typedef struct {")
	for _, mem := range obj.Members {
		if v, ok := mem.(*ast.VarDecl); ok {
			w.writeln(fmt.Sprintf("    %s;", g.cDecl(ownerMod, v.Type, SafeLocalIdent(v.Name))))
		}
	}
	w.writeln(fmt.Sprintf("} %s;", inst.Mangled))

	selfType := &ast.NamedType{Module: ownerMod.Name, Name: obj.Name, TypeArgs: inst.TypeArgs}
	for _, mem := range obj.Members {
		fn, ok := mem.(*ast.FuncDecl)
		if !ok {
			continue
		}
		ret := g.cType(ownerMod, fn.ReturnType)
		selfParam := fmt.Sprintf("%s self", inst.Mangled)
		if fn.Mutating {
			selfParam = fmt.Sprintf("%s *self", inst.Mangled)
		}
		params := []string{selfParam}
		for _, p := range fn.Params {
			if p.IsInout {
				params = append(params, fmt.Sprintf("%s *%s", g.cType(ownerMod, p.Type), SafeLocalIdent(p.Name)))
			} else {
				params = append(params, g.cDecl(ownerMod, p.Type, SafeLocalIdent(p.Name)))
			}
		}
		fnSym := fmt.Sprintf("%s_%s", inst.Mangled, fn.Name)
		w.writelnMapped(fn.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("static inline %s %s(%s) {", ret, fnSym, strings.Join(params, ", ")))

		prevRetCType := g.curRetCType
		prevRetType := g.curRetType
		prevInMut := g.inMutatingObj
		prevInout := g.inoutVars
		prevBlock := g.blockVars

		g.curRetCType = ret
		g.curRetType = g.applySubst(fn.ReturnType)
		g.inMutatingObj = fn.Mutating
		g.inoutVars = make(map[string]bool)
		localTypes := map[string]ast.TypeExpr{"self": selfType}
		for _, p := range fn.Params {
			localTypes[p.Name] = g.applySubst(p.Type)
			if p.IsInout {
				g.inoutVars[p.Name] = true
			}
		}
		g.blockVars = collectClosureMutatedVars(fn.Body)
		g.emitBlockStmts(w, ownerMod, fn.Body, "    ", localTypes)

		g.curRetCType = prevRetCType
		g.curRetType = prevRetType
		g.inMutatingObj = prevInMut
		g.inoutVars = prevInout
		g.blockVars = prevBlock

		w.writeln("}")
	}
	w.writeln("#endif")
	w.writeln("")
}

func (g *Generator) emitMonoFuncDef(w *lineWriter, inst *analyzer.GenericFuncInst, ownerMod *analyzer.ModuleInfo, fn *ast.FuncDecl) {
	prevSubst := g.typeSubst
	g.typeSubst = analyzer.BuildTypeSubst(fn.TypeParams, inst.TypeArgs)
	defer func() { g.typeSubst = prevSubst }()

	guard := "_OW_MONO_" + inst.Mangled
	w.writeln(fmt.Sprintf("#ifndef %s", guard))
	w.writeln(fmt.Sprintf("#define %s", guard))

	ret := g.cType(ownerMod, fn.ReturnType)
	var params []string
	for _, p := range fn.Params {
		if p.IsInout {
			params = append(params, fmt.Sprintf("%s *%s", g.cType(ownerMod, p.Type), SafeLocalIdent(p.Name)))
		} else {
			params = append(params, g.cDecl(ownerMod, p.Type, SafeLocalIdent(p.Name)))
		}
	}
	paramStr := "void"
	if len(params) > 0 {
		paramStr = strings.Join(params, ", ")
	}
	w.writelnMapped(fn.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("static inline %s %s(%s) {", ret, inst.Mangled, paramStr))

	prevRetCType := g.curRetCType
	prevRetType := g.curRetType
	prevInout := g.inoutVars
	prevBlock := g.blockVars

	g.curRetCType = ret
	g.curRetType = g.applySubst(fn.ReturnType)
	g.inoutVars = make(map[string]bool)
	localTypes := make(map[string]ast.TypeExpr, len(fn.Params))
	for _, p := range fn.Params {
		localTypes[p.Name] = g.applySubst(p.Type)
		if p.IsInout {
			g.inoutVars[p.Name] = true
		}
	}
	g.blockVars = collectClosureMutatedVars(fn.Body)
	g.emitBlockStmts(w, ownerMod, fn.Body, "    ", localTypes)

	g.curRetCType = prevRetCType
	g.curRetType = prevRetType
	g.inoutVars = prevInout
	g.blockVars = prevBlock

	w.writeln("}")
	w.writeln("#endif")
	w.writeln("")
}

func (g *Generator) emitGenericObjectInitCall(mod *analyzer.ModuleInfo, objMod string, obj *ast.ObjectDecl, typeArgs []ast.TypeExpr, args []ast.CallArg, localTypes map[string]ast.TypeExpr) string {
	canonArgs := g.canonicalizeTypeArgs(mod, typeArgs)
	mangled := analyzer.MangleGenericSymbol(objMod, obj.Name, canonArgs)
	if len(args) == 0 {
		return fmt.Sprintf("(%s){ 0 }", mangled)
	}
	subst := analyzer.BuildTypeSubst(obj.TypeParams, typeArgs)
	var fieldNames []string
	fieldTypes := make(map[string]ast.TypeExpr)
	for _, m := range obj.Members {
		if vd, ok := m.(*ast.VarDecl); ok {
			safeName := SafeLocalIdent(vd.Name)
			fieldNames = append(fieldNames, safeName)
			fieldTypes[safeName] = analyzer.SubstituteType(vd.Type, subst)
		}
	}
	var inits []string
	for i, a := range args {
		var fType ast.TypeExpr
		if a.Label != "" {
			fType = fieldTypes[SafeLocalIdent(a.Label)]
		} else if i < len(fieldNames) {
			fType = fieldTypes[fieldNames[i]]
		}
		val := g.emitExprExpected(mod, a.Value, fType, localTypes)
		if a.Label != "" {
			inits = append(inits, fmt.Sprintf(".%s = %s", SafeLocalIdent(a.Label), val))
		} else if i < len(fieldNames) {
			inits = append(inits, fmt.Sprintf(".%s = %s", fieldNames[i], val))
		} else {
			inits = append(inits, val)
		}
	}
	return fmt.Sprintf("(%s){ %s }", mangled, strings.Join(inits, ", "))
}

func (g *Generator) emitGenericFuncCall(mod *analyzer.ModuleInfo, fnMod string, fn *ast.FuncDecl, typeArgs []ast.TypeExpr, args []ast.CallArg, localTypes map[string]ast.TypeExpr) string {
	canonArgs := g.canonicalizeTypeArgs(mod, typeArgs)
	mangled := analyzer.MangleGenericSymbol(fnMod, fn.Name, canonArgs)
	subst := analyzer.BuildTypeSubst(fn.TypeParams, typeArgs)
	cArgs := make([]string, len(args))
	for i, a := range args {
		var pType ast.TypeExpr
		if i < len(fn.Params) {
			pType = analyzer.SubstituteType(fn.Params[i].Type, subst)
		}
		cArgs[i] = g.emitExprExpected(mod, a.Value, pType, localTypes)
	}
	return fmt.Sprintf("%s(%s)", mangled, strings.Join(cArgs, ", "))
}
