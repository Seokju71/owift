package analyzer

import (
	"fmt"
	"strconv"
	"strings"

	"owift/internal/ast"
	"owift/internal/bridge"
	"owift/internal/diagnostic"
	"owift/internal/token"
)

// nilType is a sentinel TypeExpr representing the untyped `nil` literal.
var nilType = &ast.NamedType{Name: "<nil>"}

// isNilType reports whether t is the sentinel `<nil>` type.
func isNilType(t ast.TypeExpr) bool {
	nt, ok := t.(*ast.NamedType)
	return ok && nt.Module == "" && nt.Name == "<nil>"
}

// isVoidType reports whether t is nil or the void (or Void alias) type.
func isVoidType(t ast.TypeExpr) bool {
	if t == nil {
		return true
	}
	nt, ok := t.(*ast.NamedType)
	return ok && nt.Module == "" && canonicalScalarName(nt.Name) == "void"
}

// isBoolType reports whether t is the canonical `bool` type.
func isBoolType(t ast.TypeExpr) bool {
	nt, ok := t.(*ast.NamedType)
	return ok && nt.Module == "" && nt.Name == "bool"
}

// canonicalScalarName returns the canonical scalar name (resolving soft aliases like int->isize, float->f32).
func canonicalScalarName(name string) string {
	if canon, ok := token.CanonicalSoftType(name); ok {
		return canon
	}
	return name
}

func isIntTypeName(name string) bool {
	switch canonicalScalarName(name) {
	case "i8", "ui8", "i16", "ui16", "i32", "ui32", "i64", "ui64", "isize", "usize":
		return true
	}
	return false
}

func isFloatTypeName(name string) bool {
	switch canonicalScalarName(name) {
	case "f32", "f64":
		return true
	}
	return false
}

func isNumericTypeName(name string) bool {
	return isIntTypeName(name) || isFloatTypeName(name)
}

func isCPtrLike(t ast.TypeExpr) bool {
	switch n := t.(type) {
	case *ast.CPtrType:
		return true
	case *ast.NamedType:
		return n.Module == "" && (n.Name == "@cPtr" || n.Name == "@cStr")
	}
	return false
}

// isIntLiteralExpr reports whether expr is an untyped integer literal expression
// (e.g., `42`, `-1`, `4 / 3`, `1 + 2 * 3`) eligible for contextual numeric inference.
func isIntLiteralExpr(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.IntLit:
		return true
	case *ast.UnaryExpr:
		if e.Op == token.MINUS || e.Op == token.PLUS || e.Op == token.BITNOT {
			return isIntLiteralExpr(e.Operand)
		}
	case *ast.BinaryExpr:
		switch e.Op {
		case token.PLUS, token.MINUS, token.STAR, token.SLASH, token.PERCENT,
			token.BITAND, token.BITOR, token.XOR, token.SHL, token.SHR:
			return isIntLiteralExpr(e.Left) && isIntLiteralExpr(e.Right)
		}
	}
	return false
}

// isFloatLiteralExpr reports whether expr is an untyped float literal expression
// (e.g., `3.14`, `-0.5`, `1.0 + 2`, `1.0 / 3.0`) eligible for contextual f32/f64 inference.
func isFloatLiteralExpr(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.FloatLit:
		return true
	case *ast.UnaryExpr:
		if e.Op == token.MINUS || e.Op == token.PLUS {
			return isFloatLiteralExpr(e.Operand)
		}
	case *ast.BinaryExpr:
		switch e.Op {
		case token.PLUS, token.MINUS, token.STAR, token.SLASH:
			lFloat := isFloatLiteralExpr(e.Left)
			rFloat := isFloatLiteralExpr(e.Right)
			lInt := isIntLiteralExpr(e.Left)
			rInt := isIntLiteralExpr(e.Right)
			return (lFloat || lInt) && (rFloat || rInt) && (lFloat || rFloat)
		}
	}
	return false
}

// FormatType renders an ast.TypeExpr in human-readable Owift syntax for diagnostics.
func FormatType(t ast.TypeExpr) string {
	if t == nil {
		return "<unknown>"
	}
	switch n := t.(type) {
	case *ast.NamedType:
		base := n.Name
		if n.Module != "" {
			base = n.Module + "." + n.Name
		}
		if len(n.TypeArgs) > 0 {
			parts := make([]string, len(n.TypeArgs))
			for i, a := range n.TypeArgs {
				parts[i] = FormatType(a)
			}
			return base + "<" + strings.Join(parts, ", ") + ">"
		}
		return base
	case *ast.OptionalType:
		return FormatType(n.Inner) + "?"
	case *ast.ArrayType:
		if n.Elem == nil {
			return "[_]"
		}
		return "[" + FormatType(n.Elem) + "]"
	case *ast.CSliceType:
		return "@cSlice<" + FormatType(n.Elem) + ">"
	case *ast.CArrayType:
		return fmt.Sprintf("@cArray<%s, %d>", FormatType(n.Elem), n.Len)
	case *ast.CPtrType:
		return "@cPtr<" + FormatType(n.Elem) + ">"
	case *ast.DictType:
		if n.Key == nil || n.Value == nil {
			return "Dict<_, _>"
		}
		return "Dict<" + FormatType(n.Key) + ", " + FormatType(n.Value) + ">"
	case *ast.TupleType:
		parts := make([]string, len(n.Elems))
		for i, el := range n.Elems {
			parts[i] = FormatType(el)
		}
		return "(" + strings.Join(parts, ", ") + ")"
	case *ast.FuncType:
		parts := make([]string, len(n.Params))
		for i, p := range n.Params {
			parts[i] = FormatType(p)
		}
		prefix := ""
		if n.IsCFn {
			prefix = "@cFn "
		}
		ret := "void"
		if n.Return != nil {
			ret = FormatType(n.Return)
		}
		return prefix + "(" + strings.Join(parts, ", ") + ") -> " + ret
	default:
		return "<unknown>"
	}
}

// resolveNamedType resolves a NamedType's module (handling aliases) to its canonical module name and declaration.
func (c *Checker) resolveNamedType(mod *ModuleInfo, nt *ast.NamedType) (canonMod string, sym *Symbol) {
	if nt == nil {
		return "", nil
	}
	if nt.Module != "" {
		tModName := nt.Module
		if mod != nil {
			if resolved, isAlias := mod.Aliases[nt.Module]; isAlias {
				tModName = resolved
			}
		}
		if targetMod, ok := c.modules.Get(tModName); ok {
			if s, found := targetMod.Scope.Lookup(nt.Name); found {
				return targetMod.Name, s
			}
		}
		return tModName, nil
	}
	if mod != nil {
		if s, found := mod.Scope.Lookup(nt.Name); found {
			return mod.Name, s
		}
	}
	return "", nil
}

// isSubtypeOf reports whether subName is equal to, inherits from, or conforms to superName.
func (c *Checker) isSubtypeOf(mod *ModuleInfo, subMod string, subName string, superMod string, superName string) bool {
	if subName == superName && (subMod == superMod || subMod == "" || superMod == "") {
		return true
	}
	// id / AnyObject / NSObject compatibility for reference types
	if superName == "id" || superName == "AnyObject" {
		return true
	}

	// Walk user-defined class hierarchy
	curMod := mod
	if subMod != "" {
		if m, ok := c.modules.Get(subMod); ok {
			curMod = m
		}
	}
	visited := make(map[string]bool)
	curName := subName
	for curName != "" && !visited[curName] {
		visited[curName] = true
		if curName == superName {
			return true
		}
		// Check user-defined class in curMod
		if curMod != nil {
			if sym, ok := curMod.Scope.Lookup(curName); ok && sym.Kind == SymClass {
				if cls, ok := sym.Decl.(*ast.ClassDecl); ok {
					var nextSuper string
					for _, base := range cls.Bases {
						if base == superName {
							return true
						}
						if !c.isProtocol(curMod, base) && nextSuper == "" {
							nextSuper = base
						}
					}
					if nextSuper == "" && superName == "NSObject" {
						return true // Owift classes implicitly inherit from NSObject
					}
					curName = nextSuper
					continue
				}
			}
		}
		// Check Cocoa bridge class hierarchy
		if c.bridge != nil {
			if bCls, ok := c.bridge.Classes[curName]; ok {
				curName = bCls.Superclass
				continue
			}
		}
		break
	}
	return false
}

// typesMatch checks whether actualType is assignable to expectedType (without expression-level literal info).
func (c *Checker) typesMatch(mod *ModuleInfo, expected, actual ast.TypeExpr) bool {
	if expected == nil || actual == nil {
		return true // gradual typing: unknown type never produces false positives
	}

	// nil literal handling
	if isNilType(actual) {
		if _, isOpt := expected.(*ast.OptionalType); isOpt {
			return true
		}
		return isCPtrLike(expected)
	}

	// Unwrapping check: Optional actual cannot be assigned to non-optional expected
	if actOpt, actIsOpt := actual.(*ast.OptionalType); actIsOpt {
		if expOpt, expIsOpt := expected.(*ast.OptionalType); expIsOpt {
			return c.typesMatch(mod, expOpt.Inner, actOpt.Inner)
		}
		return false
	}

	// Automatic optional promotion: non-optional actual -> Optional expected
	if expOpt, expIsOpt := expected.(*ast.OptionalType); expIsOpt {
		return c.typesMatch(mod, expOpt.Inner, actual)
	}

	// Pointer interop: @cPtr <-> @cPtr<T>
	if expNT, ok := expected.(*ast.NamedType); ok && expNT.Module == "" && expNT.Name == "@cPtr" {
		if isCPtrLike(actual) {
			return true
		}
	}
	if actNT, ok := actual.(*ast.NamedType); ok && actNT.Module == "" && actNT.Name == "@cPtr" {
		if isCPtrLike(expected) {
			return true
		}
	}

	switch exp := expected.(type) {
	case *ast.NamedType:
		expCanon := canonicalScalarName(exp.Name)
		if exp.Module == "" && (expCanon == "id" || expCanon == "AnyObject") {
			// Reference / ARC types are compatible with id/AnyObject
			switch actual.(type) {
			case *ast.ArrayType, *ast.DictType, *ast.FuncType:
				return true
			}
			if actNT, ok := actual.(*ast.NamedType); ok {
				return !isNumericTypeName(actNT.Name) && !isBoolType(actNT) && !isVoidType(actNT)
			}
		}

		act, ok := actual.(*ast.NamedType)
		if !ok {
			return false
		}
		actCanon := canonicalScalarName(act.Name)

		// Exact canonical match for built-in scalars, String/void, or same-module non-generic / matching generic types
		if exp.Module == "" && act.Module == "" && expCanon == actCanon {
			if len(exp.TypeArgs) != len(act.TypeArgs) {
				return false
			}
			for i := range exp.TypeArgs {
				if !c.typesMatch(mod, exp.TypeArgs[i], act.TypeArgs[i]) {
					return false
				}
			}
			return true
		}

		// Cocoa NSString <-> Owift String bridge compatibility
		if (expCanon == "String" && actCanon == "NSString") || (expCanon == "NSString" && actCanon == "String") {
			return true
		}

		// C/Cocoa integer alias compatibility: NSInteger/isize/i64 and NSUInteger/usize/ui64
		// On 64-bit macOS, isize == i64 and usize == ui64; also allow enum raw types vs int if needed.
		if isIntTypeName(expCanon) && isIntTypeName(actCanon) {
			// Normalize 64-bit platform aliases (int/isize == i64, uint/usize == ui64)
			normInt := func(n string) string {
				switch n {
				case "isize":
					return "i64"
				case "usize":
					return "ui64"
				default:
					return n
				}
			}
			if normInt(expCanon) == normInt(actCanon) {
				return true
			}
			return false
		}

		if isFloatTypeName(expCanon) && isFloatTypeName(actCanon) {
			return expCanon == actCanon
		}

		// Numeric vs non-numeric is never compatible (except enum with matching raw type? keep strict)
		if isNumericTypeName(expCanon) || isNumericTypeName(actCanon) || expCanon == "bool" || actCanon == "bool" {
			// Check if one is an enum and the other is its raw type or integer?
			// In Owift enums are distinct types, except Cocoa constants which may be typed as i64/NSInteger.
			if c.isEnumType(mod, exp) && isIntTypeName(actCanon) {
				return false
			}
			return false
		}

		// Resolve module-qualified / user-defined types and class inheritance
		expMod, _ := c.resolveNamedType(mod, exp)
		actMod, _ := c.resolveNamedType(mod, act)
		if !c.isSubtypeOf(mod, actMod, act.Name, expMod, exp.Name) {
			return false
		}
		if len(exp.TypeArgs) != len(act.TypeArgs) {
			return false
		}
		for i := range exp.TypeArgs {
			if !c.typesMatch(mod, exp.TypeArgs[i], act.TypeArgs[i]) {
				return false
			}
		}
		return true

	case *ast.ArrayType:
		act, ok := actual.(*ast.ArrayType)
		if !ok {
			if actNT, isNT := actual.(*ast.NamedType); isNT && (actNT.Name == "NSArray" || actNT.Name == "NSMutableArray") {
				return true
			}
			return false
		}
		if act.Elem == nil || exp.Elem == nil {
			return true // empty array literal `[]`
		}
		return c.typesMatch(mod, exp.Elem, act.Elem)

	case *ast.DictType:
		act, ok := actual.(*ast.DictType)
		if !ok {
			if actNT, isNT := actual.(*ast.NamedType); isNT && (actNT.Name == "NSDictionary" || actNT.Name == "NSMutableDictionary") {
				return true
			}
			return false
		}
		if act.Key == nil && act.Value == nil {
			return true // untyped empty dict literal
		}
		return c.typesMatch(mod, exp.Key, act.Key) && c.typesMatch(mod, exp.Value, act.Value)

	case *ast.CSliceType:
		act, ok := actual.(*ast.CSliceType)
		if !ok {
			return false
		}
		return c.typesMatch(mod, exp.Elem, act.Elem)

	case *ast.CArrayType:
		act, ok := actual.(*ast.CArrayType)
		if !ok {
			return false
		}
		return exp.Len == act.Len && c.typesMatch(mod, exp.Elem, act.Elem)

	case *ast.CPtrType:
		act, ok := actual.(*ast.CPtrType)
		if !ok {
			return false
		}
		return c.typesMatch(mod, exp.Elem, act.Elem)

	case *ast.TupleType:
		act, ok := actual.(*ast.TupleType)
		if !ok || len(exp.Elems) != len(act.Elems) {
			return false
		}
		for i := range exp.Elems {
			if !c.typesMatch(mod, exp.Elems[i], act.Elems[i]) {
				return false
			}
		}
		return true

	case *ast.FuncType:
		act, ok := actual.(*ast.FuncType)
		if !ok {
			return false
		}
		if len(exp.Params) != len(act.Params) {
			return false
		}
		for i := range exp.Params {
			if !c.typesMatch(mod, exp.Params[i], act.Params[i]) {
				return false
			}
		}
		if isVoidType(exp.Return) && isVoidType(act.Return) {
			return true
		}
		return c.typesMatch(mod, exp.Return, act.Return)
	}

	return false
}

func (c *Checker) isEnumType(mod *ModuleInfo, nt *ast.NamedType) bool {
	_, sym := c.resolveNamedType(mod, nt)
	return sym != nil && sym.Kind == SymEnum
}

func (c *Checker) resolveEnumDecl(mod *ModuleInfo, t ast.TypeExpr) *ast.EnumDecl {
	if t == nil {
		return nil
	}
	nt, ok := t.(*ast.NamedType)
	if !ok {
		return nil
	}
	_, sym := c.resolveNamedType(mod, nt)
	if sym == nil || sym.Kind != SymEnum {
		return nil
	}
	ed, _ := sym.Decl.(*ast.EnumDecl)
	return ed
}

func enumFindCase(ed *ast.EnumDecl, name string) *ast.EnumCase {
	if ed == nil {
		return nil
	}
	for i := range ed.Cases {
		if ed.Cases[i].Name == name {
			return &ed.Cases[i]
		}
	}
	return nil
}

func enumHasCase(ed *ast.EnumDecl, name string) bool {
	return enumFindCase(ed, name) != nil
}

func (c *Checker) resolveEnumDeclAndMod(mod *ModuleInfo, t ast.TypeExpr) (*ModuleInfo, *ast.EnumDecl) {
	nt, ok := t.(*ast.NamedType)
	if !ok {
		return nil, nil
	}
	canonMod, sym := c.resolveNamedType(mod, nt)
	if sym == nil || sym.Kind != SymEnum {
		return nil, nil
	}
	ed, ok := sym.Decl.(*ast.EnumDecl)
	if !ok {
		return nil, nil
	}
	enumMod := mod
	if tm, ok := c.modules.Get(canonMod); ok {
		enumMod = tm
	}
	return enumMod, ed
}

func (c *Checker) checkEnumCaseCallArgs(mod, enumMod *ModuleInfo, ed *ast.EnumDecl, caseName string, call *ast.CallExpr, ss *ScopeStack) {
	ec := enumFindCase(ed, caseName)
	if ec == nil {
		c.diags.Errorf(call.Pos, "enum '%s' has no case '%s'", ed.Name, caseName)
		return
	}
	if len(ec.Payload) == 0 {
		c.diags.Errorf(call.Pos, "enum case '%s.%s' has no associated values", ed.Name, caseName)
		return
	}
	if len(call.Args) != len(ec.Payload) {
		c.diags.Errorf(call.Pos, "wrong number of associated values for enum case '%s.%s': expected %d, got %d", ed.Name, caseName, len(ec.Payload), len(call.Args))
	}
	limit := len(ec.Payload)
	if len(call.Args) < limit {
		limit = len(call.Args)
	}
	for i := 0; i < limit; i++ {
		expectedT := qualifyType(enumMod, ec.Payload[i])
		c.checkExprAssignable(mod, expectedT, call.Args[i].Value, ss, call.Args[i].Pos, fmt.Sprintf("associated value %d of '%s.%s'", i+1, ed.Name, caseName))
	}
}

// checkSwitchStmt checks switch value, case patterns, duplicate defaults/cases,
// and enum exhaustiveness (P0-2).
func (c *Checker) checkSwitchStmt(mod *ModuleInfo, sw *ast.SwitchStmt, ctx checkCtx, ss *ScopeStack) {
	c.checkExpr(mod, sw.Value, ctx, ss)
	valType := c.inferExprType(mod, sw.Value, ss)
	enumMod, enumDecl := c.resolveEnumDeclAndMod(mod, valType)

	hasDefault := false
	var defaultPos token.Pos
	coveredEnumCases := make(map[string]bool)

	type boundVar struct {
		name string
		typ  ast.TypeExpr
		pos  token.Pos
	}

	for _, sc := range sw.Cases {
		var bindings []boundVar
		if sc.IsDefault {
			if hasDefault {
				c.diags.Errorf(sc.Pos, "duplicate 'default' branch in switch statement")
			}
			hasDefault = true
			defaultPos = sc.Pos
		} else {
			for _, pat := range sc.Patterns {
				switch p := pat.(type) {
				case *ast.EnumPatternExpr:
					if len(sc.Patterns) > 1 && len(p.Bindings) > 0 {
						c.diags.Errorf(p.Pos, "cannot bind associated values across multiple patterns in one case")
					}
					if enumDecl == nil {
						if valType != nil {
							c.diags.Errorf(p.Pos, "cannot use enum pattern '.%s(...)' in switch on non-enum type '%s'", p.CaseName, FormatType(valType))
						} else {
							c.diags.Errorf(p.Pos, "cannot resolve enum pattern '.%s(...)' without known enum type", p.CaseName)
						}
					} else {
						ec := enumFindCase(enumDecl, p.CaseName)
						if ec == nil {
							c.diags.Errorf(p.Pos, "enum '%s' has no case '%s'", enumDecl.Name, p.CaseName)
						} else {
							if coveredEnumCases[p.CaseName] {
								c.diags.Errorf(p.Pos, "duplicate case '.%s' in switch statement", p.CaseName)
							}
							coveredEnumCases[p.CaseName] = true
							if len(p.Bindings) != len(ec.Payload) {
								c.diags.Errorf(p.Pos, "case '.%s' expects %d associated value binding(s), got %d", p.CaseName, len(ec.Payload), len(p.Bindings))
							} else {
								for i, bName := range p.Bindings {
									if bName != "_" {
										bindings = append(bindings, boundVar{
											name: bName,
											typ:  qualifyType(enumMod, ec.Payload[i]),
											pos:  p.Pos,
										})
									}
								}
							}
						}
					}
				case *ast.EnumShorthandExpr:
					if enumDecl == nil {
						if valType != nil {
							c.diags.Errorf(p.Pos, "cannot use enum shorthand '.%s' in switch on non-enum type '%s'", p.Name, FormatType(valType))
						} else {
							c.diags.Errorf(p.Pos, "cannot resolve enum shorthand '.%s' without known enum type", p.Name)
						}
					} else if !enumHasCase(enumDecl, p.Name) {
						c.diags.Errorf(p.Pos, "enum '%s' has no case '%s'", enumDecl.Name, p.Name)
					} else {
						if coveredEnumCases[p.Name] {
							c.diags.Errorf(p.Pos, "duplicate case '.%s' in switch statement", p.Name)
						}
						coveredEnumCases[p.Name] = true
					}
				case *ast.MemberExpr:
					c.checkExpr(mod, p, ctx, ss)
					if enumDecl != nil {
						if !enumHasCase(enumDecl, p.Member) {
							c.diags.Errorf(p.Pos, "enum '%s' has no case '%s'", enumDecl.Name, p.Member)
						} else {
							if coveredEnumCases[p.Member] {
								c.diags.Errorf(p.Pos, "duplicate case '%s' in switch statement", p.Member)
							}
							coveredEnumCases[p.Member] = true
						}
					} else if valType != nil {
						c.checkExprAssignable(mod, valType, p, ss, p.Span(), "switch case")
					}
				default:
					c.checkExpr(mod, p, ctx, ss)
					if valType != nil {
						c.checkExprAssignable(mod, valType, p, ss, p.Span(), "switch case")
					}
				}
			}
		}

		// Each case body runs in its own lexical scope with any bound associated values
		ss.Push()
		for _, bv := range bindings {
			ss.Current().Define(&Symbol{
				Name:  bv.name,
				Kind:  SymVar,
				IsLet: true,
				Type:  bv.typ,
				Pos:   bv.pos,
			})
		}
		for _, st := range sc.Body {
			c.checkStmt(mod, st, ctx, ss)
		}
		ss.Pop()
	}

	// Exhaustiveness check for enum switches without default
	if enumDecl != nil && !hasDefault {
		var missing []string
		for _, ec := range enumDecl.Cases {
			if !coveredEnumCases[ec.Name] {
				missing = append(missing, "."+ec.Name)
			}
		}
		if len(missing) > 0 {
			c.diags.ErrorWithHint(
				sw.Pos,
				fmt.Sprintf("switch on enum '%s' is not exhaustive; missing case(s): %s", enumDecl.Name, strings.Join(missing, ", ")),
				"handle all enum cases or add a 'default:' branch",
			)
		}
	} else if enumDecl != nil && hasDefault && len(enumDecl.Cases) > 0 && len(coveredEnumCases) == len(enumDecl.Cases) {
		c.diags.WarnfCode(diagnostic.CodeUnreachArm, defaultPos, "unreachable 'default' branch: all cases of enum '%s' are already covered", enumDecl.Name)
	}
}

// checkExprAssignable checks whether expr can be assigned/passed/returned as expectedType,
// emitting a clear diagnostic with hints when incompatible.
func (c *Checker) checkExprAssignable(mod *ModuleInfo, expected ast.TypeExpr, expr ast.Expr, ss *ScopeStack, pos token.Pos, contextDesc string) {
	if expected == nil || expr == nil {
		return
	}

	// Strip optional wrapper on expected for contextual literal checks
	targetBase := expected
	if opt, isOpt := expected.(*ast.OptionalType); isOpt {
		targetBase = opt.Inner
	}

	// Contextual enum shorthand: e.g. `let m: Mode = .idle;` or `setMode(.running)`
	if sh, isSh := expr.(*ast.EnumShorthandExpr); isSh {
		enumDecl := c.resolveEnumDecl(mod, targetBase)
		if enumDecl == nil {
			c.diags.Errorf(pos, "cannot use enum shorthand '.%s' for non-enum type '%s' in %s", sh.Name, FormatType(expected), contextDesc)
			return
		}
		if !enumHasCase(enumDecl, sh.Name) {
			c.diags.Errorf(pos, "enum '%s' has no case '%s'", enumDecl.Name, sh.Name)
		}
		return
	}

	// Contextual literal inference for integer literals (e.g. `let x: i32 = 10;`, `let f: f32 = 4 / 3;`)
	if isIntLiteralExpr(expr) {
		if nt, ok := targetBase.(*ast.NamedType); ok && nt.Module == "" && isNumericTypeName(nt.Name) {
			return
		}
	}

	// Contextual literal inference for float literals (e.g. `let f: f32 = 0.5;`, `let d: f64 = 1.0 / 3;`)
	if isFloatLiteralExpr(expr) {
		if nt, ok := targetBase.(*ast.NamedType); ok && nt.Module == "" && isFloatTypeName(nt.Name) {
			return
		}
	}

	// Contextual array literal element check: e.g. `let a: [f32] = [1.0, 2.0];` or `let b: [i32] = [1, 2];`
	if arrLit, isArrLit := expr.(*ast.ArrayLit); isArrLit {
		if expArr, isExpArr := targetBase.(*ast.ArrayType); isExpArr {
			for _, el := range arrLit.Elems {
				c.checkExprAssignable(mod, expArr.Elem, el, ss, el.Span(), "array element")
			}
			return
		}
	}

	// Contextual tuple literal element check: e.g. `let t: (f32, i32) = (1.0, 2);`
	if tupLit, isTupLit := expr.(*ast.TupleExpr); isTupLit {
		if expTup, isExpTup := targetBase.(*ast.TupleType); isExpTup {
			if len(tupLit.Elems) != len(expTup.Elems) {
				c.diags.Errorf(pos, "type mismatch in %s: expected tuple of %d elements '%s', got %d elements",
					contextDesc, len(expTup.Elems), FormatType(expected), len(tupLit.Elems))
				return
			}
			for i, el := range tupLit.Elems {
				c.checkExprAssignable(mod, expTup.Elems[i], el, ss, el.Span(), "tuple element")
			}
			return
		}
	}

	actual := c.inferExprType(mod, expr, ss)
	if actual == nil {
		return // unknown type (gradual typing)
	}

	if c.typesMatch(mod, expected, actual) {
		return
	}

	// Produce tailored diagnostics for Phase 1 rule ⑤ (nil and un-unwrapped Optional)
	if isNilType(actual) {
		c.diags.ErrorWithHint(
			pos,
			fmt.Sprintf("cannot use 'nil' as non-optional type '%s' in %s", FormatType(expected), contextDesc),
			fmt.Sprintf("use optional type '%s?' if nil is intended", FormatType(expected)),
		)
		return
	}

	if _, actIsOpt := actual.(*ast.OptionalType); actIsOpt {
		if _, expIsOpt := expected.(*ast.OptionalType); !expIsOpt {
			c.diags.ErrorWithHint(
				pos,
				fmt.Sprintf("value of optional type '%s' must be unwrapped to '%s' in %s", FormatType(actual), FormatType(expected), contextDesc),
				"unwrap with 'if let', '??', or '!'",
			)
			return
		}
	}

	// Tailored hint for numeric-to-numeric mismatch
	if expNT, ok1 := expected.(*ast.NamedType); ok1 {
		if actNT, ok2 := actual.(*ast.NamedType); ok2 && isNumericTypeName(expNT.Name) && isNumericTypeName(actNT.Name) {
			c.diags.ErrorWithHint(
				pos,
				fmt.Sprintf("type mismatch in %s: expected '%s', got '%s'", contextDesc, FormatType(expected), FormatType(actual)),
				fmt.Sprintf("convert explicitly with 'as %s'", FormatType(expected)),
			)
			return
		}
	}

	c.diags.Errorf(pos, "type mismatch in %s: expected '%s', got '%s'", contextDesc, FormatType(expected), FormatType(actual))
}

// inferExprType infers the static Owift type of expr within mod and lexical scope ss.
// Returns nil when the type cannot be statically determined (gradual typing).
func (c *Checker) inferExprType(mod *ModuleInfo, expr ast.Expr, ss *ScopeStack) ast.TypeExpr {
	if expr == nil {
		return nil
	}
	switch e := expr.(type) {
	case *ast.NilLit:
		return nilType
	case *ast.IntLit:
		raw := e.Raw
		switch {
		case strings.HasSuffix(raw, "ui64"), strings.HasSuffix(raw, "u64"):
			return &ast.NamedType{Name: "ui64"}
		case strings.HasSuffix(raw, "ui32"), strings.HasSuffix(raw, "u32"):
			return &ast.NamedType{Name: "ui32"}
		case strings.HasSuffix(raw, "i32"):
			return &ast.NamedType{Name: "i32"}
		case strings.HasSuffix(raw, "i64"):
			return &ast.NamedType{Name: "i64"}
		}
		return &ast.NamedType{Name: "i64"}
	case *ast.FloatLit:
		if strings.HasSuffix(e.Raw, "f32") {
			return &ast.NamedType{Name: "f32"}
		}
		return &ast.NamedType{Name: "f64"}
	case *ast.BoolLit:
		return &ast.NamedType{Name: "bool"}
	case *ast.StringLit, *ast.InterpStringExpr:
		return &ast.NamedType{Name: "String"}
	case *ast.ByteStringLit:
		return &ast.NamedType{Name: "@cStr"}
	case *ast.BitcastExpr:
		return e.Type
	case *ast.SelectorExpr:
		return &ast.NamedType{Name: "SEL"}
	case *ast.CastExpr:
		return e.Type
	case *ast.UnaryExpr:
		if e.Op == token.BANG {
			return &ast.NamedType{Name: "bool"}
		}
		if e.Op == token.AMP {
			opT := c.inferExprType(mod, e.Operand, ss)
			if opT != nil && !c.typeContainsARC(mod, opT) {
				return &ast.CPtrType{Elem: opT}
			}
			return opT
		}
		if e.Op == token.STAR {
			opT := c.inferExprType(mod, e.Operand, ss)
			if pt, ok := opT.(*ast.CPtrType); ok {
				return pt.Elem
			}
			return nil
		}
		return c.inferExprType(mod, e.Operand, ss)
	case *ast.ArrayLit:
		if len(e.Elems) > 0 {
			return &ast.ArrayType{Elem: c.inferExprType(mod, e.Elems[0], ss)}
		}
		return &ast.ArrayType{}
	case *ast.DictLit:
		return &ast.DictType{Key: e.KeyType, Value: e.ValueType}
	case *ast.TupleExpr:
		elems := make([]ast.TypeExpr, len(e.Elems))
		for i, el := range e.Elems {
			elems[i] = c.inferExprType(mod, el, ss)
		}
		return &ast.TupleType{Elems: elems}
	case *ast.CSliceInitExpr:
		return &ast.CSliceType{Pos: e.Pos, Elem: e.Elem}
	case *ast.ClosureExpr:
		paramTypes := make([]ast.TypeExpr, len(e.Params))
		for i, p := range e.Params {
			paramTypes[i] = p.Type
		}
		return &ast.FuncType{Params: paramTypes, Return: e.ReturnType}
	case *ast.IdentExpr:
		if ss != nil {
			if sym, ok := ss.Current().Lookup(e.Name); ok {
				return sym.Type
			}
		}
		if c.bridge != nil {
			if ct, ok := c.bridge.Constants[e.Name]; ok {
				return &ast.NamedType{Name: ct}
			}
		}
		if mod != nil {
			if sym, ok := mod.Scope.Lookup(e.Name); ok {
				if sym.Kind == SymVar {
					return sym.Type
				}
				if sym.Kind == SymFunc {
					if fn, ok := sym.Decl.(*ast.FuncDecl); ok {
						pts := make([]ast.TypeExpr, len(fn.Params))
						for i, p := range fn.Params {
							pts[i] = p.Type
						}
						return &ast.FuncType{Params: pts, Return: fn.ReturnType}
					}
				}
			}
		}
	case *ast.SelfExpr:
		if !e.IsSuper && ss != nil {
			if sym, ok := ss.Current().Lookup("self"); ok {
				return sym.Type
			}
		}
	case *ast.IndexExpr:
		return c.inferIndexType(mod, e, ss)
	case *ast.ForceUnwrapExpr:
		if innerT := c.inferExprType(mod, e.Expr, ss); innerT != nil {
			if opt, ok := innerT.(*ast.OptionalType); ok {
				return opt.Inner
			}
			return innerT
		}
	case *ast.TryExpr:
		if firstT, ok := isNSErrorTuple(c.inferExprType(mod, e.Expr, ss)); ok {
			if opt, isOpt := firstT.(*ast.OptionalType); isOpt {
				return opt.Inner
			}
			return firstT
		}
	case *ast.MemberExpr:
		return c.inferMemberType(mod, e, ss)
	case *ast.CallExpr:
		return c.inferCallType(mod, e, ss)
	case *ast.BinaryExpr:
		switch e.Op {
		case token.EQ, token.NEQ, token.LT, token.LTE, token.GT, token.GTE, token.AND_AND, token.OR_OR:
			return &ast.NamedType{Name: "bool"}
		case token.COALESCE:
			if lt := c.inferExprType(mod, e.Left, ss); lt != nil {
				if opt, ok := lt.(*ast.OptionalType); ok {
					return opt.Inner
				}
				if !isNilType(lt) {
					return lt
				}
			}
			return c.inferExprType(mod, e.Right, ss)
		case token.RANGE_FULL, token.RANGE_HALF:
			return nil // range expression used in for-loops
		}
		lt := c.inferExprType(mod, e.Left, ss)
		rt := c.inferExprType(mod, e.Right, ss)
		if lt != nil && !isNilType(lt) {
			// If left is a literal and right is a typed variable, prefer right's concrete type
			if (isIntLiteralExpr(e.Left) || isFloatLiteralExpr(e.Left)) && rt != nil && !isIntLiteralExpr(e.Right) && !isFloatLiteralExpr(e.Right) {
				return rt
			}
			return lt
		}
		return rt
	}
	return nil
}

func (c *Checker) inferIndexType(mod *ModuleInfo, e *ast.IndexExpr, ss *ScopeStack) ast.TypeExpr {
	objT := c.inferExprType(mod, e.Object, ss)
	if opt, ok := objT.(*ast.OptionalType); ok {
		objT = opt.Inner
	}
	switch t := objT.(type) {
	case *ast.ArrayType:
		return t.Elem
	case *ast.CSliceType:
		return t.Elem
	case *ast.CArrayType:
		return t.Elem
	case *ast.CPtrType:
		return t.Elem
	case *ast.DictType:
		if t.Value != nil {
			return &ast.OptionalType{Inner: t.Value}
		}
	}
	return nil
}

func bridgeReturnType(raw string) ast.TypeExpr {
	isOpt := false
	if strings.HasSuffix(raw, "?") {
		isOpt = true
		raw = strings.TrimSuffix(raw, "?")
	}
	var base ast.TypeExpr
	if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
		elem := strings.TrimSpace(raw[1 : len(raw)-1])
		base = &ast.ArrayType{Elem: bridgeReturnType(elem)}
	} else {
		base = &ast.NamedType{Name: raw}
	}
	if isOpt {
		return &ast.OptionalType{Inner: base}
	}
	return base
}

func (c *Checker) resolveBridgedMethod(mod *ModuleInfo, call *ast.CallExpr, ss *ScopeStack) *bridge.ResolvedCall {
	if c.bridge == nil {
		return nil
	}
	mem, ok := call.Callee.(*ast.MemberExpr)
	if !ok {
		return nil
	}
	var clsName string
	isClassMethod := false
	if objID, ok := mem.Object.(*ast.IdentExpr); ok {
		if _, isCocoa := c.bridge.Classes[objID.Name]; isCocoa {
			clsName = objID.Name
			isClassMethod = true
		}
	}
	if clsName == "" {
		if recvT := c.inferExprType(mod, mem.Object, ss); recvT != nil {
			if opt, isOpt := recvT.(*ast.OptionalType); isOpt {
				recvT = opt.Inner
			}
			if nt, ok := recvT.(*ast.NamedType); ok {
				lookupName := nt.Name
				if lookupName == "String" {
					lookupName = "NSString"
				}
				if _, isCocoa := c.bridge.Classes[lookupName]; isCocoa {
					clsName = lookupName
				}
			}
		}
	}
	if clsName == "" {
		return nil
	}
	rc, err := c.bridge.ResolveMethod(clsName, mem.Member, callArgLabels(call.Args), isClassMethod)
	if err != nil {
		return nil
	}
	return rc
}

func (c *Checker) resolveModuleRef(mod *ModuleInfo, name string, ss *ScopeStack) (string, bool) {
	if ss != nil {
		if _, isLocal := ss.Current().Lookup(name); isLocal {
			return "", false
		}
	}
	if mod != nil {
		if resolved, isAlias := mod.Aliases[name]; isAlias {
			return resolved, true
		}
	}
	if c.modules.Has(name) {
		return name, true
	}
	return "", false
}

func (c *Checker) inferMemberType(mod *ModuleInfo, e *ast.MemberExpr, ss *ScopeStack) ast.TypeExpr {
	// Check module-qualified variable or enum case: `mod.varName` or `EnumName.caseName`
	if id, ok := e.Object.(*ast.IdentExpr); ok {
		// Module / alias lookup
		tModName, isModRef := c.resolveModuleRef(mod, id.Name, ss)
		if isModRef {
			if targetMod, ok := c.modules.Get(tModName); ok {
				if sym, found := targetMod.Scope.Lookup(e.Member); found {
					if sym.Kind == SymVar {
						return sym.Type
					}
				}
			}
			return nil
		}
		// Enum case: `Color.Red`
		if mod != nil {
			if sym, found := mod.Scope.Lookup(id.Name); found && sym.Kind == SymEnum {
				return &ast.NamedType{Name: id.Name}
			}
		}
	}

	objT := c.inferExprType(mod, e.Object, ss)
	if objT == nil {
		return nil
	}
	isOptionalChain := e.Optional
	if opt, ok := objT.(*ast.OptionalType); ok {
		objT = opt.Inner
	}

	wrapOpt := func(t ast.TypeExpr) ast.TypeExpr {
		if t == nil || !isOptionalChain {
			return t
		}
		if _, already := t.(*ast.OptionalType); already {
			return t
		}
		return &ast.OptionalType{Inner: t}
	}

	if e.Member == "count" {
		switch objT.(type) {
		case *ast.ArrayType, *ast.DictType:
			return wrapOpt(&ast.NamedType{Name: "usize"})
		case *ast.CSliceType:
			return wrapOpt(&ast.NamedType{Name: "i64"})
		case *ast.CArrayType:
			return wrapOpt(&ast.NamedType{Name: "i64"})
		case *ast.NamedType:
			if objT.(*ast.NamedType).Name == "Set" {
				return wrapOpt(&ast.NamedType{Name: "usize"})
			}
		}
	}
	if e.Member == "ptr" {
		if cs, ok := objT.(*ast.CSliceType); ok {
			return wrapOpt(&ast.CPtrType{Pos: e.Pos, Elem: cs.Elem})
		}
		if ca, ok := objT.(*ast.CArrayType); ok {
			return wrapOpt(&ast.CPtrType{Pos: e.Pos, Elem: ca.Elem})
		}
	}
	if tt, ok := objT.(*ast.TupleType); ok && strings.HasPrefix(e.Member, "_") {
		if idx, err := strconv.Atoi(e.Member[1:]); err == nil && idx >= 0 && idx < len(tt.Elems) {
			return wrapOpt(tt.Elems[idx])
		}
	}
	if nt, ok := objT.(*ast.NamedType); ok {
		if nt.Name == "String" && e.Member == "length" {
			return wrapOpt(&ast.NamedType{Name: "usize"})
		}
		// User-defined class/object field lookup (walking inheritance for classes)
		if fieldT := c.lookupFieldType(mod, nt, e.Member); fieldT != nil {
			return wrapOpt(fieldT)
		}
		// Cocoa bridge struct field or class getter
		if c.bridge != nil {
			if st, ok := c.bridge.Structs[nt.Name]; ok {
				if ft, exists := st.Fields[e.Member]; exists && ft != "" {
					return wrapOpt(&ast.NamedType{Name: ft})
				}
			}
			if cls, ok := c.bridge.Classes[nt.Name]; ok {
				if m, exists := cls.Methods[e.Member]; exists && m.ReturnType != "" {
					return wrapOpt(&ast.NamedType{Name: m.ReturnType})
				}
			}
		}
	}
	return nil
}

func (c *Checker) lookupFieldType(mod *ModuleInfo, nt *ast.NamedType, fieldName string) ast.TypeExpr {
	canonMod, sym := c.resolveNamedType(mod, nt)
	if sym == nil {
		return nil
	}
	targetMod := mod
	if canonMod != "" {
		if m, ok := c.modules.Get(canonMod); ok {
			targetMod = m
		}
	}
	switch decl := sym.Decl.(type) {
	case *ast.ObjectDecl:
		var subst map[string]ast.TypeExpr
		if len(decl.TypeParams) > 0 && len(nt.TypeArgs) == len(decl.TypeParams) {
			subst = BuildTypeSubst(decl.TypeParams, nt.TypeArgs)
		}
		for _, mem := range decl.Members {
			if vd, ok := mem.(*ast.VarDecl); ok && vd.Name == fieldName {
				return SubstituteType(qualifyType(targetMod, vd.Type), subst)
			}
		}
	case *ast.ClassDecl:
		for _, mem := range decl.Members {
			if vd, ok := mem.(*ast.VarDecl); ok && vd.Name == fieldName {
				return vd.Type
			}
		}
		for _, base := range decl.Bases {
			if !c.isProtocol(targetMod, base) {
				if ft := c.lookupFieldType(targetMod, &ast.NamedType{Name: base}, fieldName); ft != nil {
					return ft
				}
			}
		}
	}
	return nil
}

func (c *Checker) inferCallType(mod *ModuleInfo, e *ast.CallExpr, ss *ScopeStack) ast.TypeExpr {
	switch cal := e.Callee.(type) {
	case *ast.IdentExpr:
		switch cal.Name {
		case "print", "nslog", "assert", "assertEq":
			return &ast.NamedType{Name: "void"}
		case "args":
			return &ast.ArrayType{Elem: &ast.NamedType{Name: "String"}}
		case "readFile":
			return &ast.TupleType{Elems: []ast.TypeExpr{
				&ast.OptionalType{Inner: &ast.NamedType{Name: "String"}},
				&ast.OptionalType{Inner: &ast.NamedType{Name: "NSError"}},
			}}
		case "writeFile":
			return &ast.TupleType{Elems: []ast.TypeExpr{
				&ast.NamedType{Name: "bool"},
				&ast.OptionalType{Inner: &ast.NamedType{Name: "NSError"}},
			}}
		case "fileExists":
			return &ast.NamedType{Name: "bool"}
		case "isDirectory", "isRegularFile":
			if mod == nil || !hasSymbol(mod.Scope, cal.Name) {
				return &ast.NamedType{Name: "bool"}
			}
		case "makeError":
			if mod == nil || !hasSymbol(mod.Scope, cal.Name) {
				return &ast.NamedType{Name: "NSError"}
			}
		case "fromCodePoint":
			if mod == nil || !hasSymbol(mod.Scope, cal.Name) {
				return &ast.NamedType{Name: "String"}
			}
		case "nowMs":
			if mod == nil || !hasSymbol(mod.Scope, cal.Name) {
				return &ast.NamedType{Name: "i64"}
			}
		case "sleepMs":
			if mod == nil || !hasSymbol(mod.Scope, cal.Name) {
				return &ast.NamedType{Name: "void"}
			}
		case "abs":
			if (mod == nil || !hasSymbol(mod.Scope, cal.Name)) && len(e.Args) == 1 {
				if t := c.inferExprType(mod, e.Args[0].Value, ss); t != nil {
					return t
				}
				return &ast.NamedType{Name: "i64"}
			}
		case "min", "max":
			if (mod == nil || !hasSymbol(mod.Scope, cal.Name)) && len(e.Args) == 2 {
				return promoteNumericTypes(
					c.inferExprType(mod, e.Args[0].Value, ss),
					c.inferExprType(mod, e.Args[1].Value, ss),
				)
			}
		case "clamp":
			if (mod == nil || !hasSymbol(mod.Scope, cal.Name)) && len(e.Args) == 3 {
				ab := promoteNumericTypes(
					c.inferExprType(mod, e.Args[0].Value, ss),
					c.inferExprType(mod, e.Args[1].Value, ss),
				)
				return promoteNumericTypes(ab, c.inferExprType(mod, e.Args[2].Value, ss))
			}
		}

		// Built-in Set<T>() / Set<T>(arr) constructor
		if cal.Name == "Set" {
			return &ast.NamedType{Name: "Set", TypeArgs: e.TypeArgs}
		}

		// Local variable of FuncType (closure/function pointer)
		if ss != nil {
			if sym, ok := ss.Current().Lookup(cal.Name); ok {
				if ft, ok := sym.Type.(*ast.FuncType); ok {
					return ft.Return
				}
			}
		}

		// Module-level symbol (function, extern func, class/object constructor)
		if mod != nil {
			if sym, ok := mod.Scope.Lookup(cal.Name); ok {
				if sym.Kind == SymClass {
					return &ast.NamedType{Name: cal.Name}
				}
				if sym.Kind == SymObject {
					if obj, ok := sym.Decl.(*ast.ObjectDecl); ok && len(obj.TypeParams) > 0 {
						tArgs := c.resolveGenericObjectCallTypeArgs(mod, mod, obj, e, ss, false)
						return &ast.NamedType{Name: cal.Name, TypeArgs: tArgs}
					}
					return &ast.NamedType{Name: cal.Name}
				}
				if sym.Kind == SymFunc || sym.Kind == SymExternFunc {
					retT := sym.Type
					if retT == nil {
						return &ast.NamedType{Name: "void"}
					}
					if fn, ok := sym.Decl.(*ast.FuncDecl); ok && len(fn.TypeParams) > 0 {
						tArgs := c.resolveGenericFuncCallTypeArgs(mod, mod, fn, e, ss, false)
						if len(tArgs) == len(fn.TypeParams) {
							return SubstituteType(retT, BuildTypeSubst(fn.TypeParams, tArgs))
						}
					}
					return retT
				}
				if ft, ok := sym.Type.(*ast.FuncType); ok {
					return ft.Return
				}
			}
		}

		// Cocoa bridge class constructor or C function
		if c.bridge != nil {
			if _, ok := c.bridge.Classes[cal.Name]; ok {
				return &ast.NamedType{Name: cal.Name}
			}
			if _, ok := c.bridge.Structs[cal.Name]; ok {
				return &ast.NamedType{Name: cal.Name}
			}
			if fnInfo, ok := c.bridge.Functions[cal.Name]; ok && fnInfo.ReturnType != "" {
				return &ast.NamedType{Name: fnInfo.ReturnType}
			}
		}

	case *ast.MemberExpr:
		// Module-qualified function or constructor: `mod.fn(...)` / `mod.MyObj(...)`
		if objID, ok := cal.Object.(*ast.IdentExpr); ok {
			tModName, isModRef := c.resolveModuleRef(mod, objID.Name, ss)
			if isModRef {
				if targetMod, ok := c.modules.Get(tModName); ok {
					if sym, ok := targetMod.Scope.Lookup(cal.Member); ok {
						if sym.Kind == SymClass {
							return &ast.NamedType{Name: cal.Member, Module: tModName}
						}
						if sym.Kind == SymObject {
							if obj, ok := sym.Decl.(*ast.ObjectDecl); ok && len(obj.TypeParams) > 0 {
								tArgs := c.resolveGenericObjectCallTypeArgs(mod, targetMod, obj, e, ss, false)
								return &ast.NamedType{Name: cal.Member, Module: tModName, TypeArgs: tArgs}
							}
							return &ast.NamedType{Name: cal.Member, Module: tModName}
						}
						if sym.Kind == SymFunc || sym.Kind == SymExternFunc {
							if sym.Type == nil {
								return &ast.NamedType{Name: "void"}
							}
							retT := qualifyType(targetMod, sym.Type)
							if fn, ok := sym.Decl.(*ast.FuncDecl); ok && len(fn.TypeParams) > 0 {
								tArgs := c.resolveGenericFuncCallTypeArgs(mod, targetMod, fn, e, ss, false)
								if len(tArgs) == len(fn.TypeParams) {
									return SubstituteType(retT, BuildTypeSubst(fn.TypeParams, tArgs))
								}
							}
							return retT
						}
					}
				}
				return nil
			}

			// Local enum case constructor: `Result.ok(42)`
			if mod != nil {
				if sym, ok := mod.Scope.Lookup(objID.Name); ok && sym.Kind == SymEnum {
					return &ast.NamedType{Name: objID.Name}
				}
			}

			// Cocoa class static/factory method: `NSString.stringWithFormat(...)`
			if rc := c.resolveBridgedMethod(mod, e, ss); rc != nil && rc.Method.ReturnType != "" {
				return bridgeReturnType(rc.Method.ReturnType)
			}
		}

		// Cross-module enum case constructor: `mod.Result.ok(42)`
		if outerMem, ok := cal.Object.(*ast.MemberExpr); ok {
			if modID, ok := outerMem.Object.(*ast.IdentExpr); ok && mod != nil {
				tModName := modID.Name
				if resolved, isAlias := mod.Aliases[modID.Name]; isAlias {
					tModName = resolved
				}
				if targetMod, ok := c.modules.Get(tModName); ok {
					if sym, ok := targetMod.Scope.Lookup(outerMem.Member); ok && sym.Kind == SymEnum {
						return &ast.NamedType{Module: tModName, Name: outerMem.Member}
					}
				}
			}
		}

		recvT := c.inferExprType(mod, cal.Object, ss)
		if recvT == nil {
			return nil
		}
		isOptChain := cal.Optional
		if opt, ok := recvT.(*ast.OptionalType); ok {
			recvT = opt.Inner
		}
		wrapOpt := func(t ast.TypeExpr) ast.TypeExpr {
			if t == nil || !isOptChain || isVoidType(t) {
				return t
			}
			if _, already := t.(*ast.OptionalType); already {
				return t
			}
			return &ast.OptionalType{Inner: t}
		}

		switch ct := recvT.(type) {
		case *ast.ArrayType:
			switch cal.Member {
			case "isEmpty", "contains":
				return wrapOpt(&ast.NamedType{Name: "bool"})
			case "first", "last", "pop":
				return wrapOpt(ct.Elem)
			case "join":
				return wrapOpt(&ast.NamedType{Name: "String"})
			case "map":
				if len(e.Args) == 1 {
					if fnT, ok := c.inferExprType(mod, e.Args[0].Value, ss).(*ast.FuncType); ok && fnT.Return != nil {
						return wrapOpt(&ast.ArrayType{Elem: fnT.Return})
					}
					if cl, ok := e.Args[0].Value.(*ast.ClosureExpr); ok && cl.ReturnType != nil {
						return wrapOpt(&ast.ArrayType{Elem: cl.ReturnType})
					}
				}
				return wrapOpt(&ast.ArrayType{Elem: ct.Elem})
			case "filter":
				return wrapOpt(ct)
			case "reduce":
				if len(e.Args) == 2 {
					return wrapOpt(c.inferExprType(mod, e.Args[0].Value, ss))
				}
				return nil
			case "append", "removeAt", "insert", "clear":
				return &ast.NamedType{Name: "void"}
			}
		case *ast.DictType:
			switch cal.Member {
			case "isEmpty", "has":
				return wrapOpt(&ast.NamedType{Name: "bool"})
			case "keys":
				return wrapOpt(&ast.ArrayType{Elem: ct.Key})
			case "values":
				return wrapOpt(&ast.ArrayType{Elem: ct.Value})
			case "mapValues":
				if len(e.Args) == 1 {
					if fnT, ok := c.inferExprType(mod, e.Args[0].Value, ss).(*ast.FuncType); ok && fnT.Return != nil {
						return wrapOpt(&ast.DictType{Key: ct.Key, Value: fnT.Return})
					}
					if cl, ok := e.Args[0].Value.(*ast.ClosureExpr); ok && cl.ReturnType != nil {
						return wrapOpt(&ast.DictType{Key: ct.Key, Value: cl.ReturnType})
					}
				}
				return wrapOpt(ct)
			case "filter":
				return wrapOpt(ct)
			case "remove", "clear":
				return &ast.NamedType{Name: "void"}
			}
		case *ast.CArrayType:
			if cal.Member == "asCStr" {
				return wrapOpt(&ast.NamedType{Name: "@cStr"})
			}
		case *ast.NamedType:
			if ct.Name == "Set" {
				switch cal.Member {
				case "isEmpty", "contains":
					return wrapOpt(&ast.NamedType{Name: "bool"})
				case "insert", "remove", "clear":
					return &ast.NamedType{Name: "void"}
				}
			}
			if ct.Name == "String" {
				if rt := stringMethodReturnType(cal.Member); rt != nil {
					return wrapOpt(rt)
				}
			}
			// User-defined object or class method
			if fn := c.lookupMethodDecl(mod, ct, cal.Member); fn != nil {
				if fn.ReturnType == nil {
					return &ast.NamedType{Name: "void"}
				}
				retT := fn.ReturnType
				if len(ct.TypeArgs) > 0 {
					if canonMod, sym := c.resolveNamedType(mod, ct); sym != nil {
						if obj, ok := sym.Decl.(*ast.ObjectDecl); ok && len(obj.TypeParams) == len(ct.TypeArgs) {
							if tm, ok := c.modules.Get(canonMod); ok {
								retT = qualifyType(tm, retT)
							}
							retT = SubstituteType(retT, BuildTypeSubst(obj.TypeParams, ct.TypeArgs))
						}
					}
				}
				return wrapOpt(retT)
			}
			// Cocoa bridge instance method
			if rc := c.resolveBridgedMethod(mod, e, ss); rc != nil && rc.Method.ReturnType != "" {
				return wrapOpt(bridgeReturnType(rc.Method.ReturnType))
			}
		}
	}
	return nil
}

func (c *Checker) lookupMethodDecl(mod *ModuleInfo, nt *ast.NamedType, methodName string) *ast.FuncDecl {
	canonMod, sym := c.resolveNamedType(mod, nt)
	if sym == nil {
		return nil
	}
	targetMod := mod
	if canonMod != "" {
		if m, ok := c.modules.Get(canonMod); ok {
			targetMod = m
		}
	}
	switch decl := sym.Decl.(type) {
	case *ast.ObjectDecl:
		for _, mem := range decl.Members {
			if fn, ok := mem.(*ast.FuncDecl); ok && fn.Name == methodName {
				return fn
			}
		}
	case *ast.ClassDecl:
		for _, mem := range decl.Members {
			if fn, ok := mem.(*ast.FuncDecl); ok && fn.Name == methodName {
				return fn
			}
		}
		for _, base := range decl.Bases {
			if !c.isProtocol(targetMod, base) {
				if fn := c.lookupMethodDecl(targetMod, &ast.NamedType{Name: base}, methodName); fn != nil {
					return fn
				}
			}
		}
	case *ast.ProtocolDecl:
		for _, mem := range decl.Members {
			if fn, ok := mem.(*ast.FuncDecl); ok && fn.Name == methodName {
				return fn
			}
		}
	}
	return nil
}

func hasSymbol(sc *Scope, name string) bool {
	if sc == nil {
		return false
	}
	_, ok := sc.Lookup(name)
	return ok
}

func callArgLabels(args []ast.CallArg) []string {
	labels := make([]string, len(args))
	for i, a := range args {
		labels[i] = a.Label
	}
	return labels
}

func promoteNumericTypes(a, b ast.TypeExpr) ast.TypeExpr {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	na, okA := a.(*ast.NamedType)
	nb, okB := b.(*ast.NamedType)
	if !okA || !okB {
		return a
	}
	ca := canonicalScalarName(na.Name)
	cb := canonicalScalarName(nb.Name)
	if ca == "f64" || cb == "f64" {
		return &ast.NamedType{Name: "f64"}
	}
	if ca == "f32" || cb == "f32" {
		return &ast.NamedType{Name: "f32"}
	}
	return a
}

func stringMethodReturnType(method string) ast.TypeExpr {
	switch method {
	case "contains", "hasPrefix", "hasSuffix", "isEmpty":
		return &ast.NamedType{Name: "bool"}
	case "length", "count":
		return &ast.NamedType{Name: "usize"}
	case "split":
		return &ast.ArrayType{Elem: &ast.NamedType{Name: "String"}}
	case "trim", "upper", "lower", "replace", "remove", "substring":
		return &ast.NamedType{Name: "String"}
	case "toInt":
		return &ast.NamedType{Name: "i64"}
	case "toFloat":
		return &ast.NamedType{Name: "f64"}
	}
	return nil
}

// qualifyType qualifies module-local NamedTypes defined in targetMod with targetMod.Name
// so cross-module type comparisons match properly.
func qualifyType(targetMod *ModuleInfo, t ast.TypeExpr) ast.TypeExpr {
	if targetMod == nil || t == nil {
		return t
	}
	switch n := t.(type) {
	case *ast.NamedType:
		if n.Module == "" {
			if _, ok := targetMod.Scope.Lookup(n.Name); ok {
				return &ast.NamedType{Pos: n.Pos, Module: targetMod.Name, Name: n.Name}
			}
		}
		return n
	case *ast.OptionalType:
		return &ast.OptionalType{Pos: n.Pos, Inner: qualifyType(targetMod, n.Inner)}
	case *ast.ArrayType:
		return &ast.ArrayType{Pos: n.Pos, Elem: qualifyType(targetMod, n.Elem)}
	case *ast.CSliceType:
		return &ast.CSliceType{Pos: n.Pos, Elem: qualifyType(targetMod, n.Elem)}
	case *ast.CArrayType:
		return &ast.CArrayType{Pos: n.Pos, Elem: qualifyType(targetMod, n.Elem), Len: n.Len}
	case *ast.CPtrType:
		return &ast.CPtrType{Pos: n.Pos, Elem: qualifyType(targetMod, n.Elem)}
	case *ast.DictType:
		return &ast.DictType{Pos: n.Pos, Key: qualifyType(targetMod, n.Key), Value: qualifyType(targetMod, n.Value)}
	case *ast.TupleType:
		elems := make([]ast.TypeExpr, len(n.Elems))
		for i, el := range n.Elems {
			elems[i] = qualifyType(targetMod, el)
		}
		return &ast.TupleType{Pos: n.Pos, Elems: elems}
	}
	return t
}

// checkCallArityAndTypes verifies Phase 1 rule ④: function/method argument count and argument types.
func (c *Checker) checkCallArityAndTypes(mod *ModuleInfo, call *ast.CallExpr, ss *ScopeStack) {
	switch cal := call.Callee.(type) {
	case *ast.IdentExpr:
		// 1. Local variable of FuncType
		if ss != nil {
			if sym, ok := ss.Current().Lookup(cal.Name); ok {
				if ft, ok := sym.Type.(*ast.FuncType); ok {
					c.checkFuncTypeArgs(mod, cal.Name, ft, call, ss)
				}
				return
			}
		}

		// 2. Module-level declaration
		if mod != nil {
			if sym, ok := mod.Scope.Lookup(cal.Name); ok {
				switch decl := sym.Decl.(type) {
				case *ast.FuncDecl:
					c.checkFuncCallWithGenerics(mod, mod, cal.Name, decl, call, ss)
				case *ast.ExternFuncDecl:
					c.checkParamList(mod, mod, cal.Name, decl.Params, decl.Variadic, call, ss)
				case *ast.ObjectDecl:
					c.checkObjectInitArgs(mod, mod, decl, call, ss)
				case *ast.ClassDecl:
					c.checkClassInitArgs(mod, mod, decl, call, ss)
				case *ast.VarDecl:
					if ft, ok := sym.Type.(*ast.FuncType); ok {
						c.checkFuncTypeArgs(mod, cal.Name, ft, call, ss)
					}
				}
				return
			}
		}

		// 3. Built-in Owift functions
		c.checkBuiltinCallArgs(mod, cal.Name, call, ss)

	case *ast.MemberExpr:
		// 1. Module-qualified call: `mod.fn(...)`, `alias.MyObj(...)`
		if objID, ok := cal.Object.(*ast.IdentExpr); ok {
			tModName, isModRef := c.resolveModuleRef(mod, objID.Name, ss)
			if isModRef {
				if targetMod, ok := c.modules.Get(tModName); ok {
					if sym, ok := targetMod.Scope.Lookup(cal.Member); ok {
						switch decl := sym.Decl.(type) {
						case *ast.FuncDecl:
							c.checkFuncCallWithGenerics(mod, targetMod, cal.Member, decl, call, ss)
						case *ast.ExternFuncDecl:
							c.checkParamList(mod, targetMod, cal.Member, decl.Params, decl.Variadic, call, ss)
						case *ast.ObjectDecl:
							c.checkObjectInitArgs(mod, targetMod, decl, call, ss)
						case *ast.ClassDecl:
							c.checkClassInitArgs(mod, targetMod, decl, call, ss)
						}
					}
				}
				return
			}
		}

		// 1b. Local enum case constructor: `Result.ok(42)`
		if objID, ok := cal.Object.(*ast.IdentExpr); ok && mod != nil {
			if sym, ok := mod.Scope.Lookup(objID.Name); ok && sym.Kind == SymEnum {
				if ed, ok := sym.Decl.(*ast.EnumDecl); ok {
					c.checkEnumCaseCallArgs(mod, mod, ed, cal.Member, call, ss)
				}
				return
			}
		}
		// 1c. Cross-module enum case constructor: `mod.Result.ok(42)`
		if outerMem, ok := cal.Object.(*ast.MemberExpr); ok && mod != nil {
			if modID, ok := outerMem.Object.(*ast.IdentExpr); ok {
				tModName := modID.Name
				if resolved, isAlias := mod.Aliases[modID.Name]; isAlias {
					tModName = resolved
				}
				if targetMod, ok := c.modules.Get(tModName); ok {
					if sym, ok := targetMod.Scope.Lookup(outerMem.Member); ok && sym.Kind == SymEnum {
						if ed, ok := sym.Decl.(*ast.EnumDecl); ok {
							c.checkEnumCaseCallArgs(mod, targetMod, ed, cal.Member, call, ss)
						}
						return
					}
				}
			}
		}

		// 2. Receiver-based method call
		recvT := c.inferExprType(mod, cal.Object, ss)
		if recvT == nil {
			return
		}
		if opt, ok := recvT.(*ast.OptionalType); ok {
			recvT = opt.Inner
		}
		switch rt := recvT.(type) {
		case *ast.ArrayType:
			c.checkArrayMethodArgs(mod, rt, cal.Member, call, ss)
		case *ast.DictType:
			c.checkDictMethodArgs(mod, rt, cal.Member, call, ss)
		case *ast.NamedType:
			canonMod, sym := c.resolveNamedType(mod, rt)
			if sym == nil {
				return
			}
			targetMod := mod
			if canonMod != "" {
				if m, ok := c.modules.Get(canonMod); ok {
					targetMod = m
				}
			}
			if fn := c.lookupMethodDecl(mod, rt, cal.Member); fn != nil {
				params := fn.Params
				if len(rt.TypeArgs) > 0 {
					if obj, ok := sym.Decl.(*ast.ObjectDecl); ok && len(obj.TypeParams) == len(rt.TypeArgs) {
						subst := BuildTypeSubst(obj.TypeParams, rt.TypeArgs)
						subParams := make([]ast.Param, len(fn.Params))
						for i, p := range fn.Params {
							p.Type = SubstituteType(qualifyType(targetMod, p.Type), subst)
							subParams[i] = p
						}
						params = subParams
					}
				}
				c.checkParamList(mod, targetMod, fmt.Sprintf("%s.%s", rt.Name, cal.Member), params, false, call, ss)
			}
		}
	}
}

func (c *Checker) checkParamList(mod, declMod *ModuleInfo, name string, params []ast.Param, variadic bool, call *ast.CallExpr, ss *ScopeStack) {
	if variadic {
		if len(call.Args) < len(params) {
			c.diags.Errorf(call.Pos, "too few arguments in call to '%s': expected at least %d, got %d", name, len(params), len(call.Args))
		}
	} else if len(call.Args) != len(params) {
		c.diags.Errorf(call.Pos, "wrong number of arguments in call to '%s': expected %d, got %d", name, len(params), len(call.Args))
	}

	limit := len(params)
	if len(call.Args) < limit {
		limit = len(call.Args)
	}
	for i := 0; i < limit; i++ {
		p := params[i]
		arg := call.Args[i]
		if p.Type == nil {
			continue
		}
		valExpr := arg.Value
		if p.IsInout {
			if u, ok := valExpr.(*ast.UnaryExpr); ok && u.Op == token.AMP {
				valExpr = u.Operand
			}
		}
		expectedT := qualifyType(declMod, p.Type)
		c.checkExprAssignable(mod, expectedT, valExpr, ss, arg.Pos, fmt.Sprintf("argument '%s' of '%s'", p.Name, name))
	}
}

func (c *Checker) checkFuncTypeArgs(mod *ModuleInfo, name string, ft *ast.FuncType, call *ast.CallExpr, ss *ScopeStack) {
	if len(call.Args) != len(ft.Params) {
		c.diags.Errorf(call.Pos, "wrong number of arguments in call to '%s': expected %d, got %d", name, len(ft.Params), len(call.Args))
	}
	limit := len(ft.Params)
	if len(call.Args) < limit {
		limit = len(call.Args)
	}
	for i := 0; i < limit; i++ {
		if ft.Params[i] == nil {
			continue
		}
		c.checkExprAssignable(mod, ft.Params[i], call.Args[i].Value, ss, call.Args[i].Pos, fmt.Sprintf("argument %d of '%s'", i+1, name))
	}
}

func (c *Checker) checkFuncCallWithGenerics(mod, declMod *ModuleInfo, name string, fn *ast.FuncDecl, call *ast.CallExpr, ss *ScopeStack) {
	if len(fn.TypeParams) == 0 {
		if len(call.TypeArgs) > 0 {
			c.diags.Errorf(call.Pos, "function '%s' is not generic", fn.Name)
		}
		c.checkParamList(mod, declMod, name, fn.Params, false, call, ss)
		return
	}
	for _, a := range call.TypeArgs {
		c.checkTypeUse(mod, a)
	}
	tArgs := c.resolveGenericFuncCallTypeArgs(mod, declMod, fn, call, ss, true)
	if len(tArgs) != len(fn.TypeParams) {
		return
	}
	if fn.NoARC {
		for _, a := range tArgs {
			if !containsTypeParam(a, c.activeTypeParams) && c.typeContainsARC(mod, a) {
				c.diags.ErrorWithHint(
					call.Pos,
					fmt.Sprintf("ARC type '%s' cannot be used as type argument for @noarc generic function '%s'", FormatType(a), fn.Name),
					"@noarc generic functions only accept pure POD / non-ARC type arguments",
				)
			}
		}
	}
	ownerModName := declMod.Name
	c.checkTypeParamConstraints(call.Pos, mod, fn.TypeParams, fn.TypeConstraints, tArgs, "function", fn.Name)
	c.recordGenericFuncInst(mod, ownerModName, fn.Name, tArgs)

	subst := BuildTypeSubst(fn.TypeParams, tArgs)
	subParams := make([]ast.Param, len(fn.Params))
	for i, p := range fn.Params {
		p.Type = SubstituteType(qualifyType(declMod, p.Type), subst)
		subParams[i] = p
	}
	c.checkParamList(mod, declMod, name, subParams, false, call, ss)
}

func (c *Checker) checkObjectInitArgs(mod, declMod *ModuleInfo, obj *ast.ObjectDecl, call *ast.CallExpr, ss *ScopeStack) {
	var subst map[string]ast.TypeExpr
	if len(obj.TypeParams) > 0 {
		for _, a := range call.TypeArgs {
			c.checkTypeUse(mod, a)
		}
		tArgs := c.resolveGenericObjectCallTypeArgs(mod, declMod, obj, call, ss, true)
		if len(tArgs) == len(obj.TypeParams) {
			for _, a := range tArgs {
				if !containsTypeParam(a, c.activeTypeParams) && c.typeContainsARC(mod, a) {
					c.diags.ErrorWithHint(
						call.Pos,
						fmt.Sprintf("ARC type '%s' cannot be used as type argument for pure POD generic object '%s'", FormatType(a), obj.Name),
						"generic objects are pure POD C structs; use primitive, POD object, enum, @cPtr, or @cSlice types",
					)
				}
			}
			c.checkTypeParamConstraints(call.Pos, mod, obj.TypeParams, obj.TypeConstraints, tArgs, "object", obj.Name)
			c.recordGenericObjectInst(mod, declMod.Name, obj.Name, tArgs)
			subst = BuildTypeSubst(obj.TypeParams, tArgs)
		}
	} else if len(call.TypeArgs) > 0 {
		c.diags.Errorf(call.Pos, "object '%s' is not generic", obj.Name)
	}

	var fields []*ast.VarDecl
	fieldMap := make(map[string]*ast.VarDecl)
	for _, m := range obj.Members {
		if vd, ok := m.(*ast.VarDecl); ok {
			fields = append(fields, vd)
			fieldMap[vd.Name] = vd
		}
	}
	for i, arg := range call.Args {
		if arg.Label != "" {
			vd, exists := fieldMap[arg.Label]
			if !exists {
				c.diags.Errorf(arg.Pos, "object '%s' has no field '%s'", obj.Name, arg.Label)
				continue
			}
			if vd.Type != nil {
				expectedT := SubstituteType(qualifyType(declMod, vd.Type), subst)
				c.checkExprAssignable(mod, expectedT, arg.Value, ss, arg.Pos, fmt.Sprintf("field '%s' of '%s'", vd.Name, obj.Name))
			}
		} else {
			if i >= len(fields) {
				c.diags.Errorf(arg.Pos, "too many arguments in initializer for object '%s': expected at most %d, got %d", obj.Name, len(fields), len(call.Args))
				break
			}
			vd := fields[i]
			if vd.Type != nil {
				expectedT := SubstituteType(qualifyType(declMod, vd.Type), subst)
				c.checkExprAssignable(mod, expectedT, arg.Value, ss, arg.Pos, fmt.Sprintf("field '%s' of '%s'", vd.Name, obj.Name))
			}
		}
	}
}

func (c *Checker) checkClassInitArgs(mod, declMod *ModuleInfo, cls *ast.ClassDecl, call *ast.CallExpr, ss *ScopeStack) {
	var inits []*ast.InitDecl
	for _, m := range cls.Members {
		if ini, ok := m.(*ast.InitDecl); ok {
			inits = append(inits, ini)
		}
	}
	if len(inits) == 1 {
		c.checkParamList(mod, declMod, cls.Name+".init", inits[0].Params, false, call, ss)
	}
}

func (c *Checker) checkArrayMethodArgs(mod *ModuleInfo, arr *ast.ArrayType, method string, call *ast.CallExpr, ss *ScopeStack) {
	spec, ok := LookupBuiltinMethod(BuiltinArray, method)
	if !ok {
		return
	}
	if len(call.Args) != spec.Arity {
		c.diags.Errorf(call.Pos, "wrong number of arguments in call to 'Array.%s': expected %d, got %d", method, spec.Arity, len(call.Args))
		return
	}
	switch method {
	case "append", "contains":
		if arr.Elem != nil {
			c.checkExprAssignable(mod, arr.Elem, call.Args[0].Value, ss, call.Args[0].Pos, fmt.Sprintf("argument of 'Array.%s'", method))
		}
	case "join":
		c.checkExprAssignable(mod, &ast.NamedType{Name: "String"}, call.Args[0].Value, ss, call.Args[0].Pos, "argument of 'Array.join'")
	}
}

func (c *Checker) checkDictMethodArgs(mod *ModuleInfo, dict *ast.DictType, method string, call *ast.CallExpr, ss *ScopeStack) {
	spec, ok := LookupBuiltinMethod(BuiltinDict, method)
	if !ok {
		return
	}
	if len(call.Args) != spec.Arity {
		c.diags.Errorf(call.Pos, "wrong number of arguments in call to 'Dict.%s': expected %d, got %d", method, spec.Arity, len(call.Args))
		return
	}
	switch method {
	case "has", "remove":
		if dict.Key != nil {
			keyOpt := dict.Key
			if _, isOpt := keyOpt.(*ast.OptionalType); !isOpt {
				keyOpt = &ast.OptionalType{Inner: keyOpt}
			}
			c.checkExprAssignable(mod, keyOpt, call.Args[0].Value, ss, call.Args[0].Pos, fmt.Sprintf("argument of 'Dict.%s'", method))
		}
	}
}

func (c *Checker) checkBuiltinCallArgs(mod *ModuleInfo, name string, call *ast.CallExpr, ss *ScopeStack) {
	optStrT := &ast.OptionalType{Inner: &ast.NamedType{Name: "String"}}
	switch name {
	case "args", "nowMs":
		if len(call.Args) != 0 {
			c.diags.Errorf(call.Pos, "wrong number of arguments in call to '%s': expected 0, got %d", name, len(call.Args))
		}
	case "sleepMs":
		if len(call.Args) != 1 {
			c.diags.Errorf(call.Pos, "wrong number of arguments in call to 'sleepMs': expected 1, got %d", len(call.Args))
		} else {
			c.checkExprAssignable(mod, &ast.NamedType{Name: "i64"}, call.Args[0].Value, ss, call.Args[0].Pos, "argument of 'sleepMs'")
		}
	case "fromCodePoint":
		if len(call.Args) != 1 {
			c.diags.Errorf(call.Pos, "wrong number of arguments in call to 'fromCodePoint': expected 1, got %d", len(call.Args))
		} else {
			c.checkExprAssignable(mod, &ast.NamedType{Name: "i64"}, call.Args[0].Value, ss, call.Args[0].Pos, "argument of 'fromCodePoint'")
		}
	case "fileExists", "readFile":
		if len(call.Args) != 1 {
			c.diags.Errorf(call.Pos, "wrong number of arguments in call to '%s': expected 1, got %d", name, len(call.Args))
		} else {
			c.checkExprAssignable(mod, optStrT, call.Args[0].Value, ss, call.Args[0].Pos, fmt.Sprintf("argument of '%s'", name))
		}
	case "isDirectory", "isRegularFile":
		if len(call.Args) != 1 {
			c.diags.Errorf(call.Pos, "wrong number of arguments in call to '%s': expected 1, got %d", name, len(call.Args))
		} else {
			c.checkExprAssignable(mod, optStrT, call.Args[0].Value, ss, call.Args[0].Pos, fmt.Sprintf("argument of '%s'", name))
		}
	case "makeError":
		if len(call.Args) != 3 {
			c.diags.Errorf(call.Pos, "wrong number of arguments in call to 'makeError': expected 3, got %d", len(call.Args))
		} else {
			c.checkExprAssignable(mod, optStrT, call.Args[0].Value, ss, call.Args[0].Pos, "domain argument of 'makeError'")
			c.checkExprAssignable(mod, &ast.NamedType{Name: "i64"}, call.Args[1].Value, ss, call.Args[1].Pos, "code argument of 'makeError'")
			c.checkExprAssignable(mod, optStrT, call.Args[2].Value, ss, call.Args[2].Pos, "message argument of 'makeError'")
		}
	case "writeFile":
		if len(call.Args) != 2 {
			c.diags.Errorf(call.Pos, "wrong number of arguments in call to 'writeFile': expected 2, got %d", len(call.Args))
		} else {
			c.checkExprAssignable(mod, optStrT, call.Args[0].Value, ss, call.Args[0].Pos, "path argument of 'writeFile'")
			c.checkExprAssignable(mod, optStrT, call.Args[1].Value, ss, call.Args[1].Pos, "content argument of 'writeFile'")
		}
	case "abs":
		if len(call.Args) != 1 {
			c.diags.Errorf(call.Pos, "wrong number of arguments in call to 'abs': expected 1, got %d", len(call.Args))
		}
	case "min", "max":
		if len(call.Args) != 2 {
			c.diags.Errorf(call.Pos, "wrong number of arguments in call to '%s': expected 2, got %d", name, len(call.Args))
		}
	case "clamp":
		if len(call.Args) != 3 {
			c.diags.Errorf(call.Pos, "wrong number of arguments in call to 'clamp': expected 3, got %d", len(call.Args))
		}
	case "assert":
		if len(call.Args) < 1 || len(call.Args) > 2 {
			c.diags.Errorf(call.Pos, "wrong number of arguments in call to 'assert': expected 1 or 2, got %d", len(call.Args))
		} else {
			c.checkExprAssignable(mod, &ast.NamedType{Name: "bool"}, call.Args[0].Value, ss, call.Args[0].Pos, "condition argument of 'assert'")
			if len(call.Args) == 2 {
				c.checkExprAssignable(mod, &ast.NamedType{Name: "String"}, call.Args[1].Value, ss, call.Args[1].Pos, "message argument of 'assert'")
			}
		}
	case "assertEq":
		if len(call.Args) < 2 || len(call.Args) > 3 {
			c.diags.Errorf(call.Pos, "wrong number of arguments in call to 'assertEq': expected 2 or 3, got %d", len(call.Args))
		} else {
			lt := c.inferExprType(mod, call.Args[0].Value, ss)
			rt := c.inferExprType(mod, call.Args[1].Value, ss)
			if lt != nil && rt != nil && !isNilType(lt) && !isNilType(rt) {
				if !c.typesMatch(mod, lt, rt) && !c.typesMatch(mod, rt, lt) {
					// Allow numeric literal vs numeric type
					lLit := isIntLiteralExpr(call.Args[0].Value) || isFloatLiteralExpr(call.Args[0].Value)
					rLit := isIntLiteralExpr(call.Args[1].Value) || isFloatLiteralExpr(call.Args[1].Value)
					lNum := false
					rNum := false
					if nt, ok := lt.(*ast.NamedType); ok && nt.Module == "" {
						lNum = isNumericTypeName(nt.Name)
					}
					if nt, ok := rt.(*ast.NamedType); ok && nt.Module == "" {
						rNum = isNumericTypeName(nt.Name)
					}
					if !((lLit && rNum) || (rLit && lNum) || (lNum && rNum)) {
						c.diags.Errorf(call.Pos, "type mismatch in 'assertEq': cannot compare '%s' and '%s'", FormatType(lt), FormatType(rt))
					}
				}
			}
			if len(call.Args) == 3 {
				c.checkExprAssignable(mod, &ast.NamedType{Name: "String"}, call.Args[2].Value, ss, call.Args[2].Pos, "message argument of 'assertEq'")
			}
		}
	}
}

// --- Phase 2: Operator type checks, undefined identifier checks, return-path analysis ---

// checkUnaryOp verifies Phase 2 rule ⑥ for unary expressions.
func (c *Checker) checkUnaryOp(mod *ModuleInfo, e *ast.UnaryExpr, ss *ScopeStack) {
	opT := c.inferExprType(mod, e.Operand, ss)
	if opT == nil || c.isActiveTypeParam(opT) {
		return
	}
	switch e.Op {
	case token.BANG:
		if !isBoolType(opT) {
			c.diags.Errorf(e.Pos, "cannot apply '!' to non-bool type '%s'", FormatType(opT))
		}
	case token.MINUS, token.PLUS:
		if nt, ok := opT.(*ast.NamedType); !ok || nt.Module != "" || !isNumericTypeName(nt.Name) {
			c.diags.Errorf(e.Pos, "cannot apply unary '%s' to non-numeric type '%s'", e.Op.String(), FormatType(opT))
		}
	case token.BITNOT:
		if nt, ok := opT.(*ast.NamedType); !ok || nt.Module != "" || !isIntTypeName(nt.Name) {
			c.diags.Errorf(e.Pos, "cannot apply 'bitnot' to non-integer type '%s'", FormatType(opT))
		}
	case token.STAR:
		if _, ok := opT.(*ast.CPtrType); !ok {
			c.diags.Errorf(e.Pos, "cannot dereference non-typed-pointer type '%s'", FormatType(opT))
		}
	}
}

// checkBinaryOp verifies Phase 2 rule ⑥ for binary expressions.
func (c *Checker) checkBinaryOp(mod *ModuleInfo, e *ast.BinaryExpr, ss *ScopeStack) {
	lt := c.inferExprType(mod, e.Left, ss)
	rt := c.inferExprType(mod, e.Right, ss)
	if c.isActiveTypeParam(lt) || c.isActiveTypeParam(rt) {
		return
	}

	isNamedScalar := func(t ast.TypeExpr) (string, bool) {
		nt, ok := t.(*ast.NamedType)
		if !ok || nt.Module != "" {
			return "", false
		}
		return canonicalScalarName(nt.Name), true
	}

	lName, lScalar := isNamedScalar(lt)
	rName, rScalar := isNamedScalar(rt)
	lIntLit := isIntLiteralExpr(e.Left)
	rIntLit := isIntLiteralExpr(e.Right)
	lFloatLit := isFloatLiteralExpr(e.Left)
	rFloatLit := isFloatLiteralExpr(e.Right)

	// Helper: check two numeric operands for domain compatibility (int vs float variable mismatch).
	checkNumericPair := func(opStr string, requireInt bool) {
		if lt != nil {
			if !lScalar || (requireInt && !isIntTypeName(lName)) || (!requireInt && !isNumericTypeName(lName)) {
				kind := "numeric"
				if requireInt {
					kind = "integer"
				}
				c.diags.Errorf(e.Pos, "operator '%s' requires %s operands, got '%s'", opStr, kind, FormatType(lt))
				return
			}
		}
		if rt != nil {
			if !rScalar || (requireInt && !isIntTypeName(rName)) || (!requireInt && !isNumericTypeName(rName)) {
				kind := "numeric"
				if requireInt {
					kind = "integer"
				}
				c.diags.Errorf(e.Pos, "operator '%s' requires %s operands, got '%s'", opStr, kind, FormatType(rt))
				return
			}
		}
		if lt != nil && rt != nil && !requireInt {
			// Reject mixing concrete non-literal integer variable with concrete float variable
			lIsConcreteInt := isIntTypeName(lName) && !lIntLit
			rIsConcreteInt := isIntTypeName(rName) && !rIntLit
			lIsConcreteFloat := isFloatTypeName(lName) && !lFloatLit
			rIsConcreteFloat := isFloatTypeName(rName) && !rFloatLit
			if (lIsConcreteInt && rIsConcreteFloat) || (lIsConcreteFloat && rIsConcreteInt) {
				c.diags.ErrorWithHint(
					e.Pos,
					fmt.Sprintf("cannot apply '%s' to mismatched numeric types '%s' and '%s'", opStr, FormatType(lt), FormatType(rt)),
					"convert one operand explicitly with 'as'",
				)
			}
		}
	}

	isStringLike := func(t ast.TypeExpr) bool {
		if opt, ok := t.(*ast.OptionalType); ok {
			t = opt.Inner
		}
		if nt, ok := t.(*ast.NamedType); ok && nt.Module == "" {
			return nt.Name == "String" || nt.Name == "NSString"
		}
		return false
	}

	switch e.Op {
	case token.PLUS:
		// String concatenation: String/String? + String/String? (Owift nil-safe concat)
		if isStringLike(lt) || isStringLike(rt) {
			if lt != nil && rt != nil {
				if !isStringLike(lt) || !isStringLike(rt) {
					c.diags.Errorf(e.Pos, "cannot apply '+' to '%s' and '%s'", FormatType(lt), FormatType(rt))
				}
			}
			return
		}
		checkNumericPair("+", false)

	case token.MINUS, token.STAR, token.SLASH:
		checkNumericPair(e.Op.String(), false)

	case token.PERCENT, token.BITAND, token.BITOR, token.XOR, token.SHL, token.SHR:
		checkNumericPair(e.Op.String(), true)

	case token.AND_AND, token.OR_OR:
		if lt != nil && !isBoolType(lt) {
			c.diags.Errorf(e.Left.Span(), "operator '%s' requires 'bool' operands, got '%s'", e.Op.String(), FormatType(lt))
		}
		if rt != nil && !isBoolType(rt) {
			c.diags.Errorf(e.Right.Span(), "operator '%s' requires 'bool' operands, got '%s'", e.Op.String(), FormatType(rt))
		}

	case token.LT, token.LTE, token.GT, token.GTE:
		if lScalar && (lName == "String" || lName == "NSString") || rScalar && (rName == "String" || rName == "NSString") {
			if lt != nil && rt != nil {
				lStr := lScalar && (lName == "String" || lName == "NSString")
				rStr := rScalar && (rName == "String" || rName == "NSString")
				if !lStr || !rStr {
					c.diags.Errorf(e.Pos, "cannot compare '%s' and '%s' with '%s'", FormatType(lt), FormatType(rt), e.Op.String())
				}
			}
			return
		}
		checkNumericPair(e.Op.String(), false)

	case token.EQ, token.NEQ:
		if lt == nil || rt == nil {
			return
		}
		if isNilType(lt) || isNilType(rt) {
			other := lt
			if isNilType(lt) {
				other = rt
			}
			if isNilType(other) {
				return
			}
			if _, isOpt := other.(*ast.OptionalType); isOpt || isCPtrLike(other) {
				return
			}
			// Non-optional scalar/POD types cannot be compared to nil
			if nt, ok := other.(*ast.NamedType); ok && nt.Module == "" {
				cn := canonicalScalarName(nt.Name)
				if isNumericTypeName(cn) || cn == "bool" || cn == "String" {
					c.diags.Errorf(e.Pos, "cannot compare non-optional type '%s' with 'nil'", FormatType(other))
				}
			}
			return
		}
		// Allow comparing numeric literals with any numeric type
		if (lIntLit || lFloatLit) && rScalar && isNumericTypeName(rName) {
			return
		}
		if (rIntLit || rFloatLit) && lScalar && isNumericTypeName(lName) {
			return
		}
		if lScalar && rScalar && isNumericTypeName(lName) && isNumericTypeName(rName) {
			return
		}
		if !c.typesMatch(mod, lt, rt) && !c.typesMatch(mod, rt, lt) {
			c.diags.Errorf(e.Pos, "cannot compare incompatible types '%s' and '%s' with '%s'", FormatType(lt), FormatType(rt), e.Op.String())
		}

	case token.RANGE_FULL, token.RANGE_HALF:
		checkNumericPair(e.Op.String(), true)

	case token.COALESCE:
		if lt == nil || rt == nil {
			return
		}
		if opt, isOpt := lt.(*ast.OptionalType); isOpt {
			// Right side can be opt.Inner or OptionalType(opt.Inner)
			c.checkExprAssignable(mod, lt, e.Right, ss, e.Right.Span(), "'??' fallback")
			_ = opt
		}
	}
}

// builtinGlobalNames lists Owift built-ins and common C/ObjC globals allowed without explicit declaration.
var builtinGlobalNames = map[string]bool{
	// Owift runtime built-ins
	"print": true, "nslog": true, "args": true,
	"readFile": true, "writeFile": true, "fileExists": true,
	"isDirectory": true, "isRegularFile": true, "makeError": true,
	"nowMs": true, "sleepMs": true, "fromCodePoint": true,
	"abs": true, "min": true, "max": true, "clamp": true,
	"assert": true, "assertEq": true,
	// Common C stdlib / math functions and macros
	"memcpy": true, "memset": true, "memmove": true, "memcmp": true,
	"malloc": true, "calloc": true, "realloc": true, "free": true,
	"strlen": true, "strcmp": true, "strncmp": true, "strcpy": true, "strncpy": true,
	"printf": true, "fprintf": true, "snprintf": true, "sprintf": true,
	"exit": true, "abort": true, "getenv": true, "system": true,
	"sqrt": true, "sqrtf": true, "sin": true, "sinf": true, "cos": true, "cosf": true,
	"tan": true, "tanf": true, "atan2": true, "atan2f": true, "pow": true, "powf": true,
	"fabs": true, "fabsf": true, "floor": true, "floorf": true, "ceil": true, "ceilf": true,
	"round": true, "roundf": true, "log": true, "logf": true, "log2": true, "log2f": true,
	"exp": true, "expf": true, "fmod": true, "fmodf": true,
	// Common C/ObjC constants & keywords
	"NULL": true, "YES": true, "NO": true, "M_PI": true,
	"INT8_MAX": true, "INT8_MIN": true, "INT16_MAX": true, "INT16_MIN": true,
	"INT32_MAX": true, "INT32_MIN": true, "INT64_MAX": true, "INT64_MIN": true,
	"UINT8_MAX": true, "UINT16_MAX": true, "UINT32_MAX": true, "UINT64_MAX": true,
	"FLT_MAX": true, "FLT_MIN": true, "DBL_MAX": true, "DBL_MIN": true,
	"stdin": true, "stdout": true, "stderr": true,
}

func isAppleSDKPrefix(name string) bool {
	for _, p := range []string{
		"NS", "CG", "CF", "CA", "AV", "AU", "Audio", "MTL", "CV", "CM", "CI", "WK",
		"kCF", "kCG", "kCA", "kAudio", "kCV", "kCM", "dispatch_", "objc_", "OBJC_",
	} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// checkIdentResolved verifies Phase 2 rule ⑦: reports undefined variables/functions.
func (c *Checker) checkIdentResolved(mod *ModuleInfo, id *ast.IdentExpr, ss *ScopeStack, isCallee bool) {
	name := id.Name
	if name == "" || name == "_" {
		return
	}
	if ss != nil {
		if _, ok := ss.Current().Lookup(name); ok {
			return
		}
	}
	if mod != nil {
		if _, ok := mod.Scope.Lookup(name); ok {
			return
		}
		if _, isAlias := mod.Aliases[name]; isAlias {
			return
		}
	}
	if c.modules.Has(name) {
		return
	}
	if builtinGlobalNames[name] {
		return
	}
	if c.bridge != nil {
		if _, ok := c.bridge.Classes[name]; ok {
			return
		}
		if _, ok := c.bridge.Protocols[name]; ok {
			return
		}
		if _, ok := c.bridge.Structs[name]; ok {
			return
		}
		if _, ok := c.bridge.Functions[name]; ok {
			return
		}
		if _, ok := c.bridge.Constants[name]; ok {
			return
		}
	}
	if isAppleSDKPrefix(name) || (isCallee && name == "Set") {
		return
	}
	if isCallee {
		c.diags.Errorf(id.Pos, "undefined function '%s'", name)
	} else {
		c.diags.Errorf(id.Pos, "undefined identifier '%s'", name)
	}
}

// blockAlwaysReturns checks Phase 2 rule ⑧: whether every control-flow path in blk ends with a return.
func blockAlwaysReturns(blk *ast.BlockStmt) bool {
	return blockTerminates(blk, false)
}

// blockAlwaysExits checks whether every control-flow path in blk exits the current scope
// (via return, or via break/continue).
func blockAlwaysExits(blk *ast.BlockStmt) bool {
	return blockTerminates(blk, true)
}

func blockTerminates(blk *ast.BlockStmt, allowLoopExit bool) bool {
	if blk == nil {
		return false
	}
	for _, s := range blk.Stmts {
		if stmtTerminates(s, allowLoopExit) {
			return true
		}
	}
	return false
}

func stmtTerminates(stmt ast.Stmt, allowLoopExit bool) bool {
	if stmt == nil {
		return false
	}
	switch s := stmt.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BreakStmt, *ast.ContinueStmt:
		return allowLoopExit
	case *ast.BlockStmt:
		return blockTerminates(s, allowLoopExit)
	case *ast.IfStmt:
		if s.Else == nil {
			return false
		}
		return blockTerminates(s.Then, allowLoopExit) && stmtTerminates(s.Else, allowLoopExit)
	case *ast.WhileStmt:
		if b, ok := s.Cond.(*ast.BoolLit); ok && b.Value && !blockContainsBreak(s.Body) {
			return true
		}
		return false
	case *ast.SwitchStmt:
		return switchTerminates(s, allowLoopExit)
	case *ast.RawObjCStmt:
		// Conservative: raw @objc blocks may execute a C/ObjC return statement
		return strings.Contains(s.Body, "return")
	}
	return false
}

func switchTerminates(sw *ast.SwitchStmt, allowLoopExit bool) bool {
	if len(sw.Cases) == 0 {
		return false
	}
	hasDefault := false
	allEnumShorthand := true
	for _, sc := range sw.Cases {
		if sc.IsDefault {
			hasDefault = true
		} else {
			for _, p := range sc.Patterns {
				switch p.(type) {
				case *ast.EnumShorthandExpr, *ast.EnumPatternExpr, *ast.MemberExpr:
				default:
					allEnumShorthand = false
				}
			}
		}
		if !stmtsTerminate(sc.Body, allowLoopExit) {
			return false
		}
	}
	// If default is present, all paths are covered.
	// If switching on an enum without default, exhaustiveness is checked separately by checkSwitchStmt.
	return hasDefault || allEnumShorthand
}

func stmtsTerminate(stmts []ast.Stmt, allowLoopExit bool) bool {
	for _, s := range stmts {
		if stmtTerminates(s, allowLoopExit) {
			return true
		}
	}
	return false
}

func blockContainsBreak(blk *ast.BlockStmt) bool {
	if blk == nil {
		return false
	}
	for _, s := range blk.Stmts {
		switch st := s.(type) {
		case *ast.BreakStmt:
			return true
		case *ast.BlockStmt:
			if blockContainsBreak(st) {
				return true
			}
		case *ast.IfStmt:
			if blockContainsBreak(st.Then) {
				return true
			}
			if eb, ok := st.Else.(*ast.BlockStmt); ok && blockContainsBreak(eb) {
				return true
			}
			if ei, ok := st.Else.(*ast.IfStmt); ok {
				if blockContainsBreak(&ast.BlockStmt{Stmts: []ast.Stmt{ei}}) {
					return true
				}
			}
		case *ast.GuardStmt:
			if blockContainsBreak(st.Else) {
				return true
			}
		}
	}
	return false
}
