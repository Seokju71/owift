package analyzer

import (
	"fmt"
	"strings"

	"owift/internal/ast"
	"owift/internal/diagnostic"
	"owift/internal/token"
)

// GenericObjectInst represents a concrete monomorphized instantiation of a generic POD object.
type GenericObjectInst struct {
	OwnerMod string         // module declaring the ObjectDecl
	UseMod   string         // module where instantiation was first observed
	Name     string         // ObjectDecl.Name
	TypeArgs []ast.TypeExpr // concrete resolved type arguments
	Mangled  string         // e.g. "_ow_<OwnerMod>_<Name>_<arg1>_<arg2>"
}

// GenericFuncInst represents a concrete monomorphized instantiation of a generic func.
type GenericFuncInst struct {
	OwnerMod string         // module declaring the FuncDecl
	UseMod   string         // module where instantiation was first observed
	Name     string         // FuncDecl.Name
	TypeArgs []ast.TypeExpr // concrete resolved type arguments
	Mangled  string         // e.g. "_ow_<OwnerMod>_<Name>_<arg1>_<arg2>"
}

// BuildTypeSubst constructs a substitution map from type parameter names to type arguments.
func BuildTypeSubst(typeParams []string, typeArgs []ast.TypeExpr) map[string]ast.TypeExpr {
	if len(typeParams) == 0 || len(typeArgs) == 0 {
		return nil
	}
	subst := make(map[string]ast.TypeExpr, len(typeParams))
	for i, name := range typeParams {
		if i < len(typeArgs) {
			subst[name] = typeArgs[i]
		}
	}
	return subst
}

// SubstituteType recursively replaces generic type parameter references with concrete types.
func SubstituteType(t ast.TypeExpr, subst map[string]ast.TypeExpr) ast.TypeExpr {
	if t == nil || len(subst) == 0 {
		return t
	}
	switch n := t.(type) {
	case *ast.NamedType:
		if n.Module == "" && len(n.TypeArgs) == 0 {
			if rep, ok := subst[n.Name]; ok {
				return rep
			}
			return n
		}
		if len(n.TypeArgs) > 0 {
			newArgs := make([]ast.TypeExpr, len(n.TypeArgs))
			changed := false
			for i, a := range n.TypeArgs {
				sub := SubstituteType(a, subst)
				newArgs[i] = sub
				if sub != a {
					changed = true
				}
			}
			if changed {
				return &ast.NamedType{Pos: n.Pos, Module: n.Module, Name: n.Name, TypeArgs: newArgs}
			}
		}
		return n
	case *ast.OptionalType:
		inner := SubstituteType(n.Inner, subst)
		if inner == n.Inner {
			return n
		}
		return &ast.OptionalType{Pos: n.Pos, Inner: inner}
	case *ast.ArrayType:
		elem := SubstituteType(n.Elem, subst)
		if elem == n.Elem {
			return n
		}
		return &ast.ArrayType{Pos: n.Pos, Elem: elem}
	case *ast.CSliceType:
		elem := SubstituteType(n.Elem, subst)
		if elem == n.Elem {
			return n
		}
		return &ast.CSliceType{Pos: n.Pos, Elem: elem}
	case *ast.CPtrType:
		elem := SubstituteType(n.Elem, subst)
		if elem == n.Elem {
			return n
		}
		return &ast.CPtrType{Pos: n.Pos, Elem: elem}
	case *ast.DictType:
		k := SubstituteType(n.Key, subst)
		v := SubstituteType(n.Value, subst)
		if k == n.Key && v == n.Value {
			return n
		}
		return &ast.DictType{Pos: n.Pos, Key: k, Value: v}
	case *ast.TupleType:
		elems := make([]ast.TypeExpr, len(n.Elems))
		changed := false
		for i, el := range n.Elems {
			sub := SubstituteType(el, subst)
			elems[i] = sub
			if sub != el {
				changed = true
			}
		}
		if !changed {
			return n
		}
		return &ast.TupleType{Pos: n.Pos, Elems: elems}
	case *ast.FuncType:
		params := make([]ast.TypeExpr, len(n.Params))
		changed := false
		for i, p := range n.Params {
			sub := SubstituteType(p, subst)
			params[i] = sub
			if sub != p {
				changed = true
			}
		}
		ret := SubstituteType(n.Return, subst)
		if ret != n.Return {
			changed = true
		}
		if !changed {
			return n
		}
		return &ast.FuncType{Pos: n.Pos, IsCFn: n.IsCFn, Params: params, Return: ret}
	default:
		return t
	}
}

// MangleTypeArg produces a deterministic C-identifier-safe suffix for a concrete type argument.
func MangleTypeArg(t ast.TypeExpr) string {
	if t == nil {
		return "unknown"
	}
	switch n := t.(type) {
	case *ast.NamedType:
		name := canonicalScalarName(n.Name)
		name = strings.TrimPrefix(name, "@")
		var base string
		if n.Module != "" {
			base = n.Module + "_" + name
		} else {
			base = name
		}
		if len(n.TypeArgs) > 0 {
			parts := make([]string, len(n.TypeArgs))
			for i, a := range n.TypeArgs {
				parts[i] = MangleTypeArg(a)
			}
			return base + "_" + strings.Join(parts, "_")
		}
		return base
	case *ast.OptionalType:
		return "opt_" + MangleTypeArg(n.Inner)
	case *ast.ArrayType:
		return "arr_" + MangleTypeArg(n.Elem)
	case *ast.CSliceType:
		return "cslice_" + MangleTypeArg(n.Elem)
	case *ast.CPtrType:
		return "cptr_" + MangleTypeArg(n.Elem)
	case *ast.DictType:
		return "dict_" + MangleTypeArg(n.Key) + "_" + MangleTypeArg(n.Value)
	case *ast.TupleType:
		parts := make([]string, len(n.Elems))
		for i, el := range n.Elems {
			parts[i] = MangleTypeArg(el)
		}
		return "tup_" + strings.Join(parts, "_")
	case *ast.FuncType:
		return "fn"
	default:
		return "unknown"
	}
}

// MangleGenericSymbol produces the monomorphized C symbol name for a generic object or function.
func MangleGenericSymbol(ownerMod, name string, typeArgs []ast.TypeExpr) string {
	parts := make([]string, len(typeArgs))
	for i, a := range typeArgs {
		parts[i] = MangleTypeArg(a)
	}
	return fmt.Sprintf("_ow_%s_%s_%s", ownerMod, name, strings.Join(parts, "_"))
}

// containsTypeParam reports whether t references any type parameter in params.
func containsTypeParam(t ast.TypeExpr, params map[string]bool) bool {
	if t == nil || len(params) == 0 {
		return false
	}
	switch n := t.(type) {
	case *ast.NamedType:
		if n.Module == "" && len(n.TypeArgs) == 0 && params[n.Name] {
			return true
		}
		for _, a := range n.TypeArgs {
			if containsTypeParam(a, params) {
				return true
			}
		}
		return false
	case *ast.OptionalType:
		return containsTypeParam(n.Inner, params)
	case *ast.ArrayType:
		return containsTypeParam(n.Elem, params)
	case *ast.CSliceType:
		return containsTypeParam(n.Elem, params)
	case *ast.CPtrType:
		return containsTypeParam(n.Elem, params)
	case *ast.DictType:
		return containsTypeParam(n.Key, params) || containsTypeParam(n.Value, params)
	case *ast.TupleType:
		for _, el := range n.Elems {
			if containsTypeParam(el, params) {
				return true
			}
		}
		return false
	case *ast.FuncType:
		for _, p := range n.Params {
			if containsTypeParam(p, params) {
				return true
			}
		}
		return containsTypeParam(n.Return, params)
	}
	return false
}

func (c *Checker) isActiveTypeParam(t ast.TypeExpr) bool {
	if len(c.activeTypeParams) == 0 {
		return false
	}
	nt, ok := t.(*ast.NamedType)
	return ok && nt.Module == "" && len(nt.TypeArgs) == 0 && c.activeTypeParams[nt.Name]
}

// canonicalizeTypeForInst qualifies any module-local user types in t using mod
// so the instantiated type carries its owning module name across translation units.
func (c *Checker) canonicalizeTypeForInst(mod *ModuleInfo, t ast.TypeExpr) ast.TypeExpr {
	if t == nil {
		return nil
	}
	switch n := t.(type) {
	case *ast.NamedType:
		var newArgs []ast.TypeExpr
		if len(n.TypeArgs) > 0 {
			newArgs = make([]ast.TypeExpr, len(n.TypeArgs))
			for i, a := range n.TypeArgs {
				newArgs[i] = c.canonicalizeTypeForInst(mod, a)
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
			if sym, ok := mod.Scope.Lookup(n.Name); ok && (sym.Kind == SymObject || sym.Kind == SymClass || sym.Kind == SymEnum) {
				return &ast.NamedType{Pos: n.Pos, Module: mod.Name, Name: n.Name, TypeArgs: newArgs}
			}
		}
		return &ast.NamedType{Pos: n.Pos, Name: n.Name, TypeArgs: newArgs}
	case *ast.OptionalType:
		return &ast.OptionalType{Pos: n.Pos, Inner: c.canonicalizeTypeForInst(mod, n.Inner)}
	case *ast.ArrayType:
		return &ast.ArrayType{Pos: n.Pos, Elem: c.canonicalizeTypeForInst(mod, n.Elem)}
	case *ast.CSliceType:
		return &ast.CSliceType{Pos: n.Pos, Elem: c.canonicalizeTypeForInst(mod, n.Elem)}
	case *ast.CPtrType:
		return &ast.CPtrType{Pos: n.Pos, Elem: c.canonicalizeTypeForInst(mod, n.Elem)}
	case *ast.DictType:
		return &ast.DictType{
			Pos:   n.Pos,
			Key:   c.canonicalizeTypeForInst(mod, n.Key),
			Value: c.canonicalizeTypeForInst(mod, n.Value),
		}
	case *ast.TupleType:
		elems := make([]ast.TypeExpr, len(n.Elems))
		for i, el := range n.Elems {
			elems[i] = c.canonicalizeTypeForInst(mod, el)
		}
		return &ast.TupleType{Pos: n.Pos, Elems: elems}
	default:
		return t
	}
}

func (c *Checker) recordGenericObjectInst(useMod *ModuleInfo, ownerModName, name string, typeArgs []ast.TypeExpr) {
	for _, a := range typeArgs {
		if containsTypeParam(a, c.activeTypeParams) {
			return
		}
	}
	canonArgs := make([]ast.TypeExpr, len(typeArgs))
	for i, a := range typeArgs {
		canonArgs[i] = c.canonicalizeTypeForInst(useMod, a)
	}
	mangled := MangleGenericSymbol(ownerModName, name, canonArgs)
	if c.seenGenericObjects[mangled] {
		return
	}
	c.seenGenericObjects[mangled] = true
	useModName := ownerModName
	if useMod != nil {
		useModName = useMod.Name
	}
	c.genericObjects = append(c.genericObjects, &GenericObjectInst{
		OwnerMod: ownerModName,
		UseMod:   useModName,
		Name:     name,
		TypeArgs: canonArgs,
		Mangled:  mangled,
	})
}

func (c *Checker) recordGenericFuncInst(useMod *ModuleInfo, ownerModName, name string, typeArgs []ast.TypeExpr) {
	for _, a := range typeArgs {
		if containsTypeParam(a, c.activeTypeParams) {
			return
		}
	}
	canonArgs := make([]ast.TypeExpr, len(typeArgs))
	for i, a := range typeArgs {
		canonArgs[i] = c.canonicalizeTypeForInst(useMod, a)
	}
	mangled := MangleGenericSymbol(ownerModName, name, canonArgs)
	if c.seenGenericFuncs[mangled] {
		return
	}
	c.seenGenericFuncs[mangled] = true
	useModName := ownerModName
	if useMod != nil {
		useModName = useMod.Name
	}
	c.genericFuncs = append(c.genericFuncs, &GenericFuncInst{
		OwnerMod: ownerModName,
		UseMod:   useModName,
		Name:     name,
		TypeArgs: canonArgs,
		Mangled:  mangled,
	})
}

// checkTypeUse validates generic type arguments on NamedTypes and records concrete object instantiations.
func (c *Checker) checkTypeUse(mod *ModuleInfo, t ast.TypeExpr) {
	if t == nil {
		return
	}
	switch n := t.(type) {
	case *ast.NamedType:
		for _, a := range n.TypeArgs {
			c.checkTypeUse(mod, a)
		}
		canonMod, sym := c.resolveNamedType(mod, n)
		if sym == nil {
			if len(n.TypeArgs) > 0 && n.Name != "Dict" && n.Name != "Set" {
				c.diags.Errorf(n.Pos, "type '%s' is not generic", n.Name)
			}
			return
		}
		if obj, ok := sym.Decl.(*ast.ObjectDecl); ok {
			if len(obj.TypeParams) == 0 {
				if len(n.TypeArgs) > 0 {
					c.diags.Errorf(n.Pos, "object '%s' is not generic", obj.Name)
				}
				return
			}
			if len(n.TypeArgs) != len(obj.TypeParams) {
				c.diags.Errorf(n.Pos, "generic object '%s' requires %d type argument(s), got %d", obj.Name, len(obj.TypeParams), len(n.TypeArgs))
				return
			}
			for _, a := range n.TypeArgs {
				if !containsTypeParam(a, c.activeTypeParams) && c.typeContainsARC(mod, a) {
					c.diags.ErrorWithHint(
						a.Span(),
						fmt.Sprintf("ARC type '%s' cannot be used as type argument for pure POD generic object '%s'", FormatType(a), obj.Name),
						"generic objects are pure POD C structs; use primitive, POD object, enum, @cPtr, or @cSlice types",
					)
				}
			}
			c.checkTypeParamConstraints(n.Pos, mod, obj.TypeParams, obj.TypeConstraints, n.TypeArgs, "object", obj.Name)
			c.recordGenericObjectInst(mod, canonMod, obj.Name, n.TypeArgs)
		} else if len(n.TypeArgs) > 0 {
			c.diags.Errorf(n.Pos, "type '%s' is not generic", n.Name)
		}
	case *ast.OptionalType:
		c.checkTypeUse(mod, n.Inner)
	case *ast.ArrayType:
		c.checkTypeUse(mod, n.Elem)
	case *ast.CSliceType:
		c.checkTypeUse(mod, n.Elem)
	case *ast.CArrayType:
		if n.Len <= 0 {
			c.diags.Errorf(n.Pos, "@cArray length must be a positive integer, got %d", n.Len)
		}
		if c.typeContainsARC(mod, n.Elem) {
			c.diags.Errorf(n.Pos, "@cArray element type cannot contain ARC objects")
		}
		c.checkTypeUse(mod, n.Elem)
	case *ast.CPtrType:
		c.checkTypeUse(mod, n.Elem)
	case *ast.DictType:
		c.checkTypeUse(mod, n.Key)
		c.checkTypeUse(mod, n.Value)
	case *ast.TupleType:
		for _, el := range n.Elems {
			c.checkTypeUse(mod, el)
		}
	case *ast.FuncType:
		for _, p := range n.Params {
			c.checkTypeUse(mod, p)
		}
		c.checkTypeUse(mod, n.Return)
	}
}

// unifyTypeParam matches a parameter type pattern containing generic params against a concrete argument type.
func unifyTypeParam(pattern, actual ast.TypeExpr, paramSet map[string]bool, inferred map[string]ast.TypeExpr) {
	if pattern == nil || actual == nil {
		return
	}
	switch p := pattern.(type) {
	case *ast.NamedType:
		if p.Module == "" && len(p.TypeArgs) == 0 && paramSet[p.Name] {
			if _, exists := inferred[p.Name]; !exists && !isNilType(actual) {
				inferred[p.Name] = actual
			}
			return
		}
		if a, ok := actual.(*ast.NamedType); ok && len(p.TypeArgs) == len(a.TypeArgs) {
			for i := range p.TypeArgs {
				unifyTypeParam(p.TypeArgs[i], a.TypeArgs[i], paramSet, inferred)
			}
		}
	case *ast.OptionalType:
		if a, ok := actual.(*ast.OptionalType); ok {
			unifyTypeParam(p.Inner, a.Inner, paramSet, inferred)
		} else {
			unifyTypeParam(p.Inner, actual, paramSet, inferred)
		}
	case *ast.ArrayType:
		if a, ok := actual.(*ast.ArrayType); ok {
			unifyTypeParam(p.Elem, a.Elem, paramSet, inferred)
		}
	case *ast.CSliceType:
		if a, ok := actual.(*ast.CSliceType); ok {
			unifyTypeParam(p.Elem, a.Elem, paramSet, inferred)
		}
	case *ast.CPtrType:
		if a, ok := actual.(*ast.CPtrType); ok {
			unifyTypeParam(p.Elem, a.Elem, paramSet, inferred)
		}
	case *ast.DictType:
		if a, ok := actual.(*ast.DictType); ok {
			unifyTypeParam(p.Key, a.Key, paramSet, inferred)
			unifyTypeParam(p.Value, a.Value, paramSet, inferred)
		}
	case *ast.TupleType:
		if a, ok := actual.(*ast.TupleType); ok && len(p.Elems) == len(a.Elems) {
			for i := range p.Elems {
				unifyTypeParam(p.Elems[i], a.Elems[i], paramSet, inferred)
			}
		}
	}
}

// resolveGenericFuncCallTypeArgs returns explicit or inferred type arguments for a generic function call.
func (c *Checker) resolveGenericFuncCallTypeArgs(mod, declMod *ModuleInfo, fn *ast.FuncDecl, call *ast.CallExpr, ss *ScopeStack, reportErrors bool) []ast.TypeExpr {
	if len(fn.TypeParams) == 0 {
		if reportErrors && len(call.TypeArgs) > 0 {
			c.diags.Errorf(call.Pos, "function '%s' is not generic", fn.Name)
		}
		return nil
	}
	if len(call.TypeArgs) > 0 {
		if reportErrors && len(call.TypeArgs) != len(fn.TypeParams) {
			c.diags.Errorf(call.Pos, "generic function '%s' requires %d type argument(s), got %d", fn.Name, len(fn.TypeParams), len(call.TypeArgs))
			return nil
		}
		if len(call.TypeArgs) != len(fn.TypeParams) {
			return nil
		}
		return call.TypeArgs
	}
	if cached, ok := c.inferredTypeArgs[call]; ok {
		return cached
	}
	paramSet := make(map[string]bool, len(fn.TypeParams))
	for _, tp := range fn.TypeParams {
		paramSet[tp] = true
	}
	inferred := make(map[string]ast.TypeExpr, len(fn.TypeParams))
	limit := len(fn.Params)
	if len(call.Args) < limit {
		limit = len(call.Args)
	}
	for i := 0; i < limit; i++ {
		valExpr := call.Args[i].Value
		if fn.Params[i].IsInout {
			if u, ok := valExpr.(*ast.UnaryExpr); ok && u.Op == token.AMP {
				valExpr = u.Operand
			}
		}
		argT := c.inferExprType(mod, valExpr, ss)
		unifyTypeParam(fn.Params[i].Type, argT, paramSet, inferred)
	}
	resolved := make([]ast.TypeExpr, len(fn.TypeParams))
	for i, tp := range fn.TypeParams {
		t, ok := inferred[tp]
		if !ok {
			if reportErrors {
				c.diags.ErrorWithHint(
					call.Pos,
					fmt.Sprintf("cannot infer type parameter '%s' in call to generic function '%s'", tp, fn.Name),
					fmt.Sprintf("specify type arguments explicitly (e.g. '%s<i64>(...)')", fn.Name),
				)
			}
			return nil
		}
		resolved[i] = t
	}
	c.inferredTypeArgs[call] = resolved
	return resolved
}

// resolveGenericObjectCallTypeArgs returns explicit or inferred type arguments for a generic object initializer call.
func (c *Checker) resolveGenericObjectCallTypeArgs(mod, declMod *ModuleInfo, obj *ast.ObjectDecl, call *ast.CallExpr, ss *ScopeStack, reportErrors bool) []ast.TypeExpr {
	if len(obj.TypeParams) == 0 {
		if reportErrors && len(call.TypeArgs) > 0 {
			c.diags.Errorf(call.Pos, "object '%s' is not generic", obj.Name)
		}
		return nil
	}
	if len(call.TypeArgs) > 0 {
		if reportErrors && len(call.TypeArgs) != len(obj.TypeParams) {
			c.diags.Errorf(call.Pos, "generic object '%s' requires %d type argument(s), got %d", obj.Name, len(obj.TypeParams), len(call.TypeArgs))
			return nil
		}
		if len(call.TypeArgs) != len(obj.TypeParams) {
			return nil
		}
		return call.TypeArgs
	}
	if cached, ok := c.inferredTypeArgs[call]; ok {
		return cached
	}
	var fields []*ast.VarDecl
	fieldMap := make(map[string]*ast.VarDecl)
	for _, m := range obj.Members {
		if vd, ok := m.(*ast.VarDecl); ok {
			fields = append(fields, vd)
			fieldMap[vd.Name] = vd
		}
	}
	paramSet := make(map[string]bool, len(obj.TypeParams))
	for _, tp := range obj.TypeParams {
		paramSet[tp] = true
	}
	inferred := make(map[string]ast.TypeExpr, len(obj.TypeParams))
	for i, arg := range call.Args {
		var vd *ast.VarDecl
		if arg.Label != "" {
			vd = fieldMap[arg.Label]
		} else if i < len(fields) {
			vd = fields[i]
		}
		if vd != nil && vd.Type != nil {
			argT := c.inferExprType(mod, arg.Value, ss)
			unifyTypeParam(vd.Type, argT, paramSet, inferred)
		}
	}
	resolved := make([]ast.TypeExpr, len(obj.TypeParams))
	for i, tp := range obj.TypeParams {
		t, ok := inferred[tp]
		if !ok {
			if reportErrors {
				c.diags.ErrorWithHint(
					call.Pos,
					fmt.Sprintf("cannot infer type parameter '%s' in initializer for generic object '%s'", tp, obj.Name),
					fmt.Sprintf("specify type arguments explicitly (e.g. '%s<i64>(...)')", obj.Name),
				)
			}
			return nil
		}
		resolved[i] = t
	}
	c.inferredTypeArgs[call] = resolved
	return resolved
}

// checkTypeParamConstraints validates that concrete type arguments satisfy any `T: Proto` constraints.
func (c *Checker) checkTypeParamConstraints(pos token.Pos, mod *ModuleInfo, typeParams []string, constraints map[string][]string, typeArgs []ast.TypeExpr, kind, name string) {
	if len(constraints) == 0 {
		return
	}
	for i, tp := range typeParams {
		if i >= len(typeArgs) {
			break
		}
		protos := constraints[tp]
		if len(protos) == 0 {
			continue
		}
		arg := typeArgs[i]
		if containsTypeParam(arg, c.activeTypeParams) {
			continue
		}
		for _, proto := range protos {
			if !c.typeConformsToProtocol(mod, arg, proto) {
				c.diags.ErrorWithHintCode(
					diagnostic.CodeTypeError,
					arg.Span(),
					fmt.Sprintf("type '%s' does not conform to protocol '%s' required by generic %s '%s'", FormatType(arg), proto, kind, name),
					fmt.Sprintf("declare 'class %s : ..., %s { ... }' or pass a type that adopts '%s'", FormatType(arg), proto, proto),
				)
			}
		}
	}
}

func (c *Checker) typeConformsToProtocol(mod *ModuleInfo, t ast.TypeExpr, proto string) bool {
	nt, ok := t.(*ast.NamedType)
	if !ok {
		return false
	}
	// Resolve owning module for the concrete type.
	targetMod := mod
	if nt.Module != "" {
		mName := nt.Module
		if mod != nil {
			if resolved, isAlias := mod.Aliases[nt.Module]; isAlias {
				mName = resolved
			}
		}
		if m, exists := c.modules.Get(mName); exists {
			targetMod = m
		}
	}
	if targetMod == nil {
		return false
	}
	sym, found := targetMod.Scope.Lookup(nt.Name)
	if !found || sym.Kind != SymClass {
		return false
	}
	cls, ok := sym.Decl.(*ast.ClassDecl)
	if !ok {
		return false
	}
	return c.classConformsToProtocol(targetMod, cls, proto, make(map[string]bool))
}

func (c *Checker) classConformsToProtocol(mod *ModuleInfo, cls *ast.ClassDecl, want string, visited map[string]bool) bool {
	if cls == nil || visited[cls.Name] {
		return false
	}
	visited[cls.Name] = true
	for _, base := range cls.Bases {
		if base == want {
			return true
		}
		if mod != nil {
			if sym, ok := mod.Scope.Lookup(base); ok {
				if pDecl, isProto := sym.Decl.(*ast.ProtocolDecl); isProto {
					if c.protoInherits(mod, pDecl, want, make(map[string]bool)) {
						return true
					}
				} else if parentCls, isCls := sym.Decl.(*ast.ClassDecl); isCls {
					if c.classConformsToProtocol(mod, parentCls, want, visited) {
						return true
					}
				}
			}
		}
		if c.bridge != nil {
			if pInfo, ok := c.bridge.Protocols[base]; ok && pInfo != nil {
				for _, inh := range pInfo.Inherits {
					if inh == want {
						return true
					}
				}
			}
		}
	}
	return false
}

func (c *Checker) protoInherits(mod *ModuleInfo, p *ast.ProtocolDecl, want string, visited map[string]bool) bool {
	if p == nil || visited[p.Name] {
		return false
	}
	visited[p.Name] = true
	for _, base := range p.Bases {
		if base == want {
			return true
		}
		if mod != nil {
			if sym, ok := mod.Scope.Lookup(base); ok {
				if parent, ok := sym.Decl.(*ast.ProtocolDecl); ok {
					if c.protoInherits(mod, parent, want, visited) {
						return true
					}
				}
			}
		}
	}
	return false
}

// expandTransitiveGenerics discovers any nested generic object or function instantiations
// inside the bodies/members of already-recorded concrete instantiations.
func (c *Checker) expandTransitiveGenerics() {
	const maxInstantiations = 1024
	objIdx := 0
	fnIdx := 0

	var visitType func(ownerMod *ModuleInfo, t ast.TypeExpr, subst map[string]ast.TypeExpr)
	visitType = func(ownerMod *ModuleInfo, t ast.TypeExpr, subst map[string]ast.TypeExpr) {
		if t == nil {
			return
		}
		sub := SubstituteType(t, subst)
		switch n := sub.(type) {
		case *ast.NamedType:
			for _, a := range n.TypeArgs {
				visitType(ownerMod, a, nil)
			}
			if len(n.TypeArgs) > 0 {
				canonMod, sym := c.resolveNamedType(ownerMod, n)
				if sym != nil {
					if obj, ok := sym.Decl.(*ast.ObjectDecl); ok && len(obj.TypeParams) == len(n.TypeArgs) {
						c.recordGenericObjectInst(ownerMod, canonMod, obj.Name, n.TypeArgs)
					}
				}
			}
		case *ast.OptionalType:
			visitType(ownerMod, n.Inner, nil)
		case *ast.ArrayType:
			visitType(ownerMod, n.Elem, nil)
		case *ast.CSliceType:
			visitType(ownerMod, n.Elem, nil)
		case *ast.CPtrType:
			visitType(ownerMod, n.Elem, nil)
		case *ast.DictType:
			visitType(ownerMod, n.Key, nil)
			visitType(ownerMod, n.Value, nil)
		case *ast.TupleType:
			for _, el := range n.Elems {
				visitType(ownerMod, el, nil)
			}
		case *ast.FuncType:
			for _, p := range n.Params {
				visitType(ownerMod, p, nil)
			}
			visitType(ownerMod, n.Return, nil)
		}
	}

	var visitExpr func(ownerMod *ModuleInfo, expr ast.Expr, subst map[string]ast.TypeExpr)
	var visitStmt func(ownerMod *ModuleInfo, stmt ast.Stmt, subst map[string]ast.TypeExpr)

	visitExpr = func(ownerMod *ModuleInfo, expr ast.Expr, subst map[string]ast.TypeExpr) {
		if expr == nil {
			return
		}
		switch e := expr.(type) {
		case *ast.UnaryExpr:
			visitExpr(ownerMod, e.Operand, subst)
		case *ast.BinaryExpr:
			visitExpr(ownerMod, e.Left, subst)
			visitExpr(ownerMod, e.Right, subst)
		case *ast.CastExpr:
			visitExpr(ownerMod, e.Expr, subst)
			visitType(ownerMod, e.Type, subst)
		case *ast.IndexExpr:
			visitExpr(ownerMod, e.Object, subst)
			visitExpr(ownerMod, e.Index, subst)
		case *ast.MemberExpr:
			visitExpr(ownerMod, e.Object, subst)
		case *ast.ForceUnwrapExpr:
			visitExpr(ownerMod, e.Expr, subst)
		case *ast.TupleExpr:
			for _, el := range e.Elems {
				visitExpr(ownerMod, el, subst)
			}
		case *ast.ArrayLit:
			for _, el := range e.Elems {
				visitExpr(ownerMod, el, subst)
			}
		case *ast.CallExpr:
			visitExpr(ownerMod, e.Callee, subst)
			for _, a := range e.Args {
				visitExpr(ownerMod, a.Value, subst)
			}
			tArgs := e.TypeArgs
			if len(tArgs) == 0 {
				tArgs = c.inferredTypeArgs[e]
			}
			if len(tArgs) > 0 {
				subArgs := make([]ast.TypeExpr, len(tArgs))
				for i, a := range tArgs {
					subArgs[i] = SubstituteType(a, subst)
					visitType(ownerMod, subArgs[i], nil)
				}
				switch cal := e.Callee.(type) {
				case *ast.IdentExpr:
					if sym, ok := ownerMod.Scope.Lookup(cal.Name); ok {
						switch d := sym.Decl.(type) {
						case *ast.FuncDecl:
							if len(d.TypeParams) == len(subArgs) {
								c.recordGenericFuncInst(ownerMod, ownerMod.Name, d.Name, subArgs)
							}
						case *ast.ObjectDecl:
							if len(d.TypeParams) == len(subArgs) {
								c.recordGenericObjectInst(ownerMod, ownerMod.Name, d.Name, subArgs)
							}
						}
					}
				case *ast.MemberExpr:
					if modID, ok := cal.Object.(*ast.IdentExpr); ok {
						tModName := modID.Name
						if resolved, ok := ownerMod.Aliases[modID.Name]; ok {
							tModName = resolved
						}
						if tm, ok := c.modules.Get(tModName); ok {
							if sym, ok := tm.Scope.Lookup(cal.Member); ok {
								switch d := sym.Decl.(type) {
								case *ast.FuncDecl:
									if len(d.TypeParams) == len(subArgs) {
										c.recordGenericFuncInst(ownerMod, tModName, d.Name, subArgs)
									}
								case *ast.ObjectDecl:
									if len(d.TypeParams) == len(subArgs) {
										c.recordGenericObjectInst(ownerMod, tModName, d.Name, subArgs)
									}
								}
							}
						}
					}
				}
			}
		}
	}

	visitStmt = func(ownerMod *ModuleInfo, stmt ast.Stmt, subst map[string]ast.TypeExpr) {
		if stmt == nil {
			return
		}
		switch s := stmt.(type) {
		case *ast.BlockStmt:
			for _, st := range s.Stmts {
				visitStmt(ownerMod, st, subst)
			}
		case *ast.VarDecl:
			visitType(ownerMod, s.Type, subst)
			visitExpr(ownerMod, s.Init, subst)
		case *ast.ExprStmt:
			visitExpr(ownerMod, s.Expr, subst)
		case *ast.AssignStmt:
			visitExpr(ownerMod, s.Target, subst)
			visitExpr(ownerMod, s.Value, subst)
		case *ast.ReturnStmt:
			visitExpr(ownerMod, s.Value, subst)
		case *ast.IfStmt:
			visitExpr(ownerMod, s.Cond, subst)
			visitExpr(ownerMod, s.IfLetExpr, subst)
			visitStmt(ownerMod, s.Then, subst)
			visitStmt(ownerMod, s.Else, subst)
		case *ast.GuardStmt:
			visitExpr(ownerMod, s.Cond, subst)
			visitExpr(ownerMod, s.GuardLetExpr, subst)
			visitStmt(ownerMod, s.Else, subst)
		case *ast.WhileStmt:
			visitExpr(ownerMod, s.Cond, subst)
			visitStmt(ownerMod, s.Body, subst)
		case *ast.ForStmt:
			visitExpr(ownerMod, s.Iter, subst)
			visitStmt(ownerMod, s.Body, subst)
		case *ast.SwitchStmt:
			visitExpr(ownerMod, s.Value, subst)
			for _, sc := range s.Cases {
				for _, p := range sc.Patterns {
					visitExpr(ownerMod, p, subst)
				}
				for _, st := range sc.Body {
					visitStmt(ownerMod, st, subst)
				}
			}
		case *ast.DeferStmt:
			visitStmt(ownerMod, s.Body, subst)
		}
	}

	for (objIdx < len(c.genericObjects) || fnIdx < len(c.genericFuncs)) &&
		(len(c.genericObjects)+len(c.genericFuncs) < maxInstantiations) {
		for objIdx < len(c.genericObjects) {
			inst := c.genericObjects[objIdx]
			objIdx++
			ownerMod, ok := c.modules.Get(inst.OwnerMod)
			if !ok {
				continue
			}
			sym, ok := ownerMod.Scope.Lookup(inst.Name)
			if !ok {
				continue
			}
			obj, ok := sym.Decl.(*ast.ObjectDecl)
			if !ok {
				continue
			}
			subst := BuildTypeSubst(obj.TypeParams, inst.TypeArgs)
			for _, m := range obj.Members {
				switch mem := m.(type) {
				case *ast.VarDecl:
					visitType(ownerMod, mem.Type, subst)
					visitExpr(ownerMod, mem.Init, subst)
				case *ast.FuncDecl:
					for _, p := range mem.Params {
						visitType(ownerMod, p.Type, subst)
					}
					visitType(ownerMod, mem.ReturnType, subst)
					visitStmt(ownerMod, mem.Body, subst)
				}
			}
		}
		for fnIdx < len(c.genericFuncs) {
			inst := c.genericFuncs[fnIdx]
			fnIdx++
			ownerMod, ok := c.modules.Get(inst.OwnerMod)
			if !ok {
				continue
			}
			sym, ok := ownerMod.Scope.Lookup(inst.Name)
			if !ok {
				continue
			}
			fn, ok := sym.Decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			subst := BuildTypeSubst(fn.TypeParams, inst.TypeArgs)
			for _, p := range fn.Params {
				visitType(ownerMod, p.Type, subst)
			}
			visitType(ownerMod, fn.ReturnType, subst)
			visitStmt(ownerMod, fn.Body, subst)
		}
	}
}
