package codegen

import (
	"fmt"
	"strings"

	"owift/internal/analyzer"
	"owift/internal/ast"
)

func (g *Generator) isCocoaClass(name string) bool {
	if g.Bridge == nil {
		return false
	}
	_, ok := g.Bridge.Classes[name]
	return ok
}

func (g *Generator) isCocoaSymbol(name string) bool {
	if g.Bridge == nil {
		return false
	}
	if _, ok := g.Bridge.Constants[name]; ok {
		return true
	}
	if _, ok := g.Bridge.Functions[name]; ok {
		return true
	}
	if _, ok := g.Bridge.Classes[name]; ok {
		return true
	}
	if _, ok := g.Bridge.Protocols[name]; ok {
		return true
	}
	if _, ok := g.Bridge.Structs[name]; ok {
		return true
	}
	return false
}

func (g *Generator) objCReceiverClass(mod *analyzer.ModuleInfo, obj ast.Expr, localTypes map[string]ast.TypeExpr) (string, bool) {
	if se, ok := obj.(*ast.SelfExpr); ok && !se.IsSuper {
		if localTypes != nil {
			if t, ok := localTypes["self"]; ok {
				if nt, ok := t.(*ast.NamedType); ok {
					return nt.Name, true
				}
			}
		}
		return "", true
	}
	t := g.inferExprType(mod, obj, localTypes)
	if opt, ok := t.(*ast.OptionalType); ok {
		t = opt.Inner
	}
	nt, ok := t.(*ast.NamedType)
	if !ok {
		return "", false
	}
	if g.isCocoaClass(nt.Name) || nt.Name == "String" {
		return nt.Name, true
	}
	if nt.Module != "" && g.analysis != nil {
		tModName := nt.Module
		if resolved, ok := mod.Aliases[nt.Module]; ok {
			tModName = resolved
		}
		if targetMod, ok := g.analysis.Modules.Get(tModName); ok {
			if sym, found := targetMod.Scope.Lookup(nt.Name); found && sym.Kind == analyzer.SymClass {
				return tModName + "." + nt.Name, true
			}
		}
	}
	if sym, found := mod.Scope.Lookup(nt.Name); found && sym.Kind == analyzer.SymClass {
		return nt.Name, true
	}
	return "", false
}

func argLabelsOf(args []ast.CallArg) []string {
	labels := make([]string, len(args))
	for i, a := range args {
		labels[i] = a.Label
	}
	return labels
}

func (g *Generator) emitCocoaInitCall(mod *analyzer.ModuleInfo, className string, args []ast.CallArg, localTypes map[string]ast.TypeExpr) string {
	if len(args) == 0 {
		return fmt.Sprintf("[[%s alloc] init]", className)
	}
	var parts []string
	for i, a := range args {
		val := g.emitExpr(mod, a.Value, localTypes)
		lbl := a.Label
		if i == 0 {
			if lbl != "" {
				lbl = "initWith" + strings.ToUpper(lbl[:1]) + lbl[1:]
			} else {
				lbl = "initWith"
			}
		}
		parts = append(parts, fmt.Sprintf("%s:%s", lbl, val))
	}
	return fmt.Sprintf("[[%s alloc] %s]", className, strings.Join(parts, " "))
}

func (g *Generator) emitObjCMessage(mod *analyzer.ModuleInfo, recv, methodName string, args []ast.CallArg, localTypes map[string]ast.TypeExpr, className string, isClassCall bool) string {
	if len(args) == 0 {
		return fmt.Sprintf("[%s %s]", recv, methodName)
	}

	// Check user-defined ClassDecl method parameter labels first
	var userParams []ast.Param
	if !isClassCall && className != "" {
		lookupMod := mod
		clsName := className
		if modPrefix, shortName, hasDot := strings.Cut(className, "."); hasDot && g.analysis != nil {
			if tm, ok := g.analysis.Modules.Get(modPrefix); ok {
				lookupMod = tm
				clsName = shortName
			}
		}
		if sym, ok := lookupMod.Scope.Lookup(clsName); ok && sym.Kind == analyzer.SymClass {
			if cls, ok := sym.Decl.(*ast.ClassDecl); ok {
				for _, mem := range cls.Members {
					if fn, ok := mem.(*ast.FuncDecl); ok && fn.Name == methodName {
						userParams = fn.Params
						break
					}
				}
			}
		}
	}

	// Check Cocoa bridge selector if available
	var bridgeLabels []string
	wrapNSError := false
	bridgeRet := ""
	if len(userParams) == 0 && g.Bridge != nil && className != "" {
		if rc, err := g.Bridge.ResolveMethod(className, methodName, argLabelsOf(args), isClassCall); err == nil {
			bridgeRet = rc.Method.ReturnType
			segs := strings.Split(strings.TrimSuffix(rc.Selector, ":"), ":")
			if rc.WrapNSError && len(segs) == len(args)+1 {
				bridgeLabels = segs[:len(args)]
				wrapNSError = true
			} else if len(segs) == len(args) {
				bridgeLabels = segs
			}
		}
	}

	var parts []string
	for i, a := range args {
		val := g.emitExpr(mod, a.Value, localTypes)
		lbl := a.Label
		if len(bridgeLabels) == len(args) {
			lbl = bridgeLabels[i]
		} else if i == 0 {
			lbl = methodName
		} else if i < len(userParams) {
			if userParams[i].Label != "" {
				lbl = userParams[i].Label
			} else {
				lbl = userParams[i].Name
			}
		}
		parts = append(parts, fmt.Sprintf("%s:%s", lbl, val))
	}
	if wrapNSError {
		parts = append(parts, "error:&_ow_err")
		msgSend := fmt.Sprintf("[%s %s]", recv, strings.Join(parts, " "))
		resField := "__typeof__(_ow_res) _0"
		if bridgeRet != "" && bridgeRet != "bool" && bridgeRet != "BOOL" && bridgeRet != "void" && !strings.HasPrefix(bridgeRet, "i") && !strings.HasPrefix(bridgeRet, "u") && !strings.HasPrefix(bridgeRet, "f") {
			resField = "__typeof__(_ow_res) _OW_ARC_FIELD _0"
		}
		return fmt.Sprintf("({ NSError * __autoreleasing _ow_err = nil; __auto_type _ow_res = %s; struct { %s; NSError * _OW_ARC_FIELD _1; } _ow_tup = { _ow_res, _ow_err }; _ow_tup; })", msgSend, resField)
	}
	return fmt.Sprintf("[%s %s]", recv, strings.Join(parts, " "))
}

func (g *Generator) isClassClosureProperty(mod *analyzer.ModuleInfo, className, propName string) bool {
	if className == "" {
		return false
	}
	lookupMod := mod
	clsName := className
	if modPrefix, shortName, hasDot := strings.Cut(className, "."); hasDot && g.analysis != nil {
		if tm, ok := g.analysis.Modules.Get(modPrefix); ok {
			lookupMod = tm
			clsName = shortName
		}
	}
	sym, ok := lookupMod.Scope.Lookup(clsName)
	if !ok || sym.Kind != analyzer.SymClass {
		return false
	}
	cls, ok := sym.Decl.(*ast.ClassDecl)
	if !ok {
		return false
	}
	for _, mem := range cls.Members {
		if vd, ok := mem.(*ast.VarDecl); ok && vd.Name == propName {
			return isClosureType(vd.Type)
		}
	}
	return false
}

