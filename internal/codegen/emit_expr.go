package codegen

import (
	"fmt"
	"strconv"
	"strings"

	"owift/internal/analyzer"
	"owift/internal/ast"
	"owift/internal/token"
)

func isFloat32Type(t ast.TypeExpr) bool {
	for t != nil {
		if opt, ok := t.(*ast.OptionalType); ok {
			t = opt.Inner
			continue
		}
		break
	}
	nt, ok := t.(*ast.NamedType)
	if !ok {
		return false
	}
	if nt.Name == "f32" {
		return true
	}
	if canon, ok := token.CanonicalSoftType(nt.Name); ok && canon == "f32" {
		return true
	}
	return false
}

func isFloat64Type(t ast.TypeExpr) bool {
	for t != nil {
		if opt, ok := t.(*ast.OptionalType); ok {
			t = opt.Inner
			continue
		}
		break
	}
	nt, ok := t.(*ast.NamedType)
	if !ok {
		return false
	}
	if nt.Name == "f64" {
		return true
	}
	if canon, ok := token.CanonicalSoftType(nt.Name); ok && canon == "f64" {
		return true
	}
	return false
}

func (g *Generator) resolveCallParamTypes(mod *analyzer.ModuleInfo, callee ast.Expr, localTypes map[string]ast.TypeExpr) []ast.TypeExpr {
	extractDeclParams := func(sym *analyzer.Symbol) []ast.TypeExpr {
		if sym == nil {
			return nil
		}
		switch d := sym.Decl.(type) {
		case *ast.FuncDecl:
			out := make([]ast.TypeExpr, len(d.Params))
			for i, p := range d.Params {
				out[i] = p.Type
			}
			return out
		case *ast.ExternFuncDecl:
			out := make([]ast.TypeExpr, len(d.Params))
			for i, p := range d.Params {
				out[i] = p.Type
			}
			return out
		}
		if ft, ok := sym.Type.(*ast.FuncType); ok {
			return ft.Params
		}
		return nil
	}

	switch c := callee.(type) {
	case *ast.IdentExpr:
		if localTypes != nil {
			if ft, ok := localTypes[c.Name].(*ast.FuncType); ok {
				return ft.Params
			}
		}
		if sym, ok := mod.Scope.Lookup(c.Name); ok {
			return extractDeclParams(sym)
		}
	case *ast.MemberExpr:
		if objID, ok := c.Object.(*ast.IdentExpr); ok && g.analysis != nil {
			tModName := objID.Name
			if resolved, isAlias := mod.Aliases[objID.Name]; isAlias {
				tModName = resolved
			}
			if targetMod, ok := g.analysis.Modules.Get(tModName); ok {
				if sym, ok := targetMod.Scope.Lookup(c.Member); ok {
					return extractDeclParams(sym)
				}
			}
		}
	}
	return nil
}

func (g *Generator) zeroValueExpr(mod *analyzer.ModuleInfo, t ast.TypeExpr) string {
	if t == nil {
		return "nil"
	}
	switch n := t.(type) {
	case *ast.OptionalType:
		if g.isTaggedOptional(mod, n.Inner) {
			return fmt.Sprintf("(%s){ NO, 0 }", g.cType(mod, n))
		}
		return "nil"
	case *ast.CPtrType:
		return "NULL"
	case *ast.NamedType:
		switch n.Name {
		case "bool":
			return "NO"
		case "i8", "ui8", "i16", "ui16", "i32", "ui32", "i64", "ui64", "isize", "usize", "int", "uint", "f32", "f64", "float", "double":
			return "0"
		case "@cPtr", "@cStr":
			return "NULL"
		case "String":
			return "nil"
		}
		if g.isValueType(mod, n) {
			return fmt.Sprintf("(%s){ 0 }", g.cType(mod, n))
		}
		return "nil"
	case *ast.ArrayType, *ast.DictType:
		return "nil"
	}
	return "nil"
}

func (g *Generator) emitExpr(mod *analyzer.ModuleInfo, expr ast.Expr, localTypes map[string]ast.TypeExpr) string {
	return g.emitExprExpected(mod, expr, nil, localTypes)
}

func (g *Generator) emitExprExpected(mod *analyzer.ModuleInfo, expr ast.Expr, expected ast.TypeExpr, localTypes map[string]ast.TypeExpr) string {
	if expr == nil {
		return ""
	}
	if opt, ok := expected.(*ast.OptionalType); ok && g.isTaggedOptional(mod, opt.Inner) {
		optCType := g.cType(mod, expected)
		if _, isNil := expr.(*ast.NilLit); isNil {
			return fmt.Sprintf("((%s){ NO })", optCType)
		}
		exprT := g.inferExprType(mod, expr, localTypes)
		if _, alreadyOpt := exprT.(*ast.OptionalType); !alreadyOpt {
			innerVal := g.emitExprExpected(mod, expr, opt.Inner, localTypes)
			return fmt.Sprintf("((%s){ YES, (%s) })", optCType, innerVal)
		}
	}
	switch e := expr.(type) {
	case *ast.IntLit:
		lit := strings.ReplaceAll(e.Raw, "_", "")
		switch {
		case strings.HasSuffix(lit, "ui64"):
			return strings.TrimSuffix(lit, "ui64") + "ULL"
		case strings.HasSuffix(lit, "u64"):
			return strings.TrimSuffix(lit, "u64") + "ULL"
		case strings.HasSuffix(lit, "ui32"):
			return strings.TrimSuffix(lit, "ui32") + "U"
		case strings.HasSuffix(lit, "u32"):
			return strings.TrimSuffix(lit, "u32") + "U"
		case strings.HasSuffix(lit, "i64"):
			return strings.TrimSuffix(lit, "i64") + "LL"
		case strings.HasSuffix(lit, "i32"):
			return strings.TrimSuffix(lit, "i32")
		}
		isDecimal := !strings.HasPrefix(lit, "0x") && !strings.HasPrefix(lit, "0X") &&
			!strings.HasPrefix(lit, "0b") && !strings.HasPrefix(lit, "0B") &&
			!strings.HasPrefix(lit, "0o") && !strings.HasPrefix(lit, "0O")
		if isDecimal {
			if isFloat32Type(expected) {
				return lit + ".0f"
			}
			if isFloat64Type(expected) {
				return lit + ".0"
			}
		}
		return lit
	case *ast.FloatLit:
		lit := strings.ReplaceAll(e.Raw, "_", "")
		if strings.HasSuffix(lit, "f32") {
			base := strings.TrimSuffix(lit, "f32")
			if !strings.ContainsAny(base, ".eE") {
				base += ".0"
			}
			return base + "f"
		}
		if strings.HasSuffix(lit, "f64") {
			base := strings.TrimSuffix(lit, "f64")
			if !strings.ContainsAny(base, ".eE") {
				base += ".0"
			}
			return base
		}
		if isFloat32Type(expected) && !strings.HasSuffix(lit, "f") && !strings.HasSuffix(lit, "F") {
			return lit + "f"
		}
		return lit
	case *ast.BoolLit:
		if e.Value {
			return "YES"
		}
		return "NO"
	case *ast.NilLit:
		return "nil"
	case *ast.StringLit:
		return fmt.Sprintf("@%q", e.Value)
	case *ast.ByteStringLit:
		return fmt.Sprintf("%q", e.Value)
	case *ast.BitcastExpr:
		idNum := g.deferCounter
		g.deferCounter++
		ct := g.cType(mod, e.Type)
		src := g.emitExpr(mod, e.Expr, localTypes)
		return fmt.Sprintf("({ __auto_type _ow_bc_src_%d = (%s); %s _ow_bc_dst_%d; _Static_assert(sizeof(_ow_bc_dst_%d) == sizeof(_ow_bc_src_%d), \"bitcast size mismatch\"); memcpy(&_ow_bc_dst_%d, &_ow_bc_src_%d, sizeof(_ow_bc_dst_%d)); _ow_bc_dst_%d; })", idNum, src, ct, idNum, idNum, idNum, idNum, idNum, idNum, idNum)
	case *ast.InterpStringExpr:
		return g.emitInterpString(mod, e, localTypes)
	case *ast.SelfExpr:
		if e.IsSuper {
			return "super"
		}
		return "self"
	case *ast.IdentExpr:
		if g.narrowedValOpts != nil {
			if alias, ok := g.narrowedValOpts[e.Name]; ok {
				return alias
			}
		}
		if g.inoutVars != nil && g.inoutVars[e.Name] {
			return fmt.Sprintf("(*%s)", SafeLocalIdent(e.Name))
		}
		if localTypes != nil {
			if _, isLocal := localTypes[e.Name]; isLocal {
				return SafeLocalIdent(e.Name)
			}
		}
		if g.isCocoaSymbol(e.Name) {
			return e.Name
		}
		if sym, ok := mod.Scope.Lookup(e.Name); ok {
			if sym.Kind == analyzer.SymExternFunc {
				return e.Name
			}
			if fn, isFn := sym.Decl.(*ast.FuncDecl); isFn && fn.ExportName != "" {
				return fn.ExportName
			}
			return MangleSymbol(mod.Name, e.Name)
		}
		return SafeLocalIdent(e.Name)

	case *ast.SelectorExpr:
		return fmt.Sprintf("@selector(%s)", e.Name)

	case *ast.EnumShorthandExpr:
		if nt, ok := expected.(*ast.NamedType); ok {
			enumMod := mod.Name
			if nt.Module != "" {
				enumMod = nt.Module
				if resolved, isAlias := mod.Aliases[nt.Module]; isAlias {
					enumMod = resolved
				}
			}
			return MangleSymbol(enumMod, nt.Name) + "_" + e.Name
		}
		return e.Name

	case *ast.UnaryExpr:
		if e.Op == token.AMP {
			if id, ok := e.Operand.(*ast.IdentExpr); ok && g.inoutVars != nil && g.inoutVars[id.Name] {
				return SafeLocalIdent(id.Name)
			}
			return fmt.Sprintf("(&(%s))", g.emitExpr(mod, e.Operand, localTypes))
		}
		op := e.Op.String()
		if e.Op == token.BITNOT {
			op = "~"
		}
		var opExpected ast.TypeExpr
		if e.Op == token.MINUS || e.Op == token.PLUS {
			opExpected = expected
		}
		return fmt.Sprintf("(%s(%s))", op, g.emitExprExpected(mod, e.Operand, opExpected, localTypes))

	case *ast.BinaryExpr:
		leftExpected := expected
		rightExpected := expected
		switch e.Op {
		case token.EQ, token.NEQ, token.LT, token.LTE, token.GT, token.GTE,
			token.AND_AND, token.OR_OR,
			token.BITAND, token.BITOR, token.XOR, token.SHL, token.SHR, token.PERCENT:
			// Comparison/logical/bitwise/modulo ops must not inherit outer float expected type.
			leftExpected = nil
			rightExpected = nil
		}
		switch e.Op {
		case token.AND_AND, token.OR_OR, token.BITAND, token.BITOR, token.XOR, token.SHL, token.SHR, token.PERCENT:
			// Keep operands non-float for logical/bitwise/integer-modulo ops.
		case token.COALESCE:
			leftExpected = nil
			if leftT := g.inferExprType(mod, e.Left, localTypes); leftT != nil {
				if opt, ok := leftT.(*ast.OptionalType); ok {
					rightExpected = opt.Inner
				}
			}
		default:
			leftT := g.inferExprType(mod, e.Left, localTypes)
			rightT := g.inferExprType(mod, e.Right, localTypes)
			if isFloat32Type(leftT) {
				rightExpected = leftT
			} else if isFloat64Type(leftT) && !isFloat32Type(rightExpected) {
				rightExpected = leftT
			}
			if isFloat32Type(rightT) {
				leftExpected = rightT
			} else if isFloat64Type(rightT) && !isFloat32Type(leftExpected) {
				leftExpected = rightT
			}
		}
		l := g.emitExprExpected(mod, e.Left, leftExpected, localTypes)
		r := g.emitExprExpected(mod, e.Right, rightExpected, localTypes)
		switch e.Op {
		case token.BITAND:
			return fmt.Sprintf("((%s) & (%s))", l, r)
		case token.BITOR:
			return fmt.Sprintf("((%s) | (%s))", l, r)
		case token.XOR:
			return fmt.Sprintf("((%s) ^ (%s))", l, r)
		case token.SHL:
			return fmt.Sprintf("((%s) << (%s))", l, r)
		case token.SHR:
			return fmt.Sprintf("((%s) >> (%s))", l, r)
		case token.COALESCE:
			tmpVar := fmt.Sprintf("_ow_co_%d", g.deferCounter)
			g.deferCounter++
			if leftT := g.inferExprType(mod, e.Left, localTypes); leftT != nil {
				if opt, ok := leftT.(*ast.OptionalType); ok && g.isTaggedOptional(mod, opt.Inner) {
					return fmt.Sprintf("({ __auto_type %s = (%s); %s.has_value ? %s.value : (%s); })", tmpVar, l, tmpVar, tmpVar, r)
				}
			}
			if idxExpr, ok := e.Left.(*ast.IndexExpr); ok {
				if elemT := g.indexedElemType(mod, idxExpr, localTypes); elemT != nil {
					if unbox, isPrim := isBoxablePrimitive(elemT); isPrim {
						rawIdx := g.emitRawIndexAccess(mod, idxExpr, localTypes)
						return fmt.Sprintf("({ id %s = (%s); %s != nil ? [%s %s] : (%s); })", tmpVar, rawIdx, tmpVar, tmpVar, unbox, r)
					}
				}
			}
			return fmt.Sprintf("({ __auto_type %s = (%s); %s != nil ? %s : (%s); })", tmpVar, l, tmpVar, tmpVar, r)
		case token.PLUS:
			if g.isStringExpr(mod, e.Left, localTypes) || g.isStringExpr(mod, e.Right, localTypes) {
				return fmt.Sprintf("_ow_str_concat(%s, %s)", l, r)
			}
			return fmt.Sprintf("(%s + %s)", l, r)
		case token.EQ:
			if isNilExpr(e.Right) {
				if lt := g.inferExprType(mod, e.Left, localTypes); lt != nil {
					if opt, ok := lt.(*ast.OptionalType); ok && g.isTaggedOptional(mod, opt.Inner) {
						return fmt.Sprintf("(!(%s).has_value)", l)
					}
				}
			}
			if isNilExpr(e.Left) {
				if rt := g.inferExprType(mod, e.Right, localTypes); rt != nil {
					if opt, ok := rt.(*ast.OptionalType); ok && g.isTaggedOptional(mod, opt.Inner) {
						return fmt.Sprintf("(!(%s).has_value)", r)
					}
				}
			}
			if !isNilExpr(e.Left) && !isNilExpr(e.Right) && (g.isStringExpr(mod, e.Left, localTypes) || g.isStringExpr(mod, e.Right, localTypes)) {
				return fmt.Sprintf("_ow_str_eq(%s, %s)", l, r)
			}
			return fmt.Sprintf("(%s == %s)", l, r)
		case token.NEQ:
			if isNilExpr(e.Right) {
				if lt := g.inferExprType(mod, e.Left, localTypes); lt != nil {
					if opt, ok := lt.(*ast.OptionalType); ok && g.isTaggedOptional(mod, opt.Inner) {
						return fmt.Sprintf("((%s).has_value)", l)
					}
				}
			}
			if isNilExpr(e.Left) {
				if rt := g.inferExprType(mod, e.Right, localTypes); rt != nil {
					if opt, ok := rt.(*ast.OptionalType); ok && g.isTaggedOptional(mod, opt.Inner) {
						return fmt.Sprintf("((%s).has_value)", r)
					}
				}
			}
			if !isNilExpr(e.Left) && !isNilExpr(e.Right) && (g.isStringExpr(mod, e.Left, localTypes) || g.isStringExpr(mod, e.Right, localTypes)) {
				return fmt.Sprintf("(!_ow_str_eq(%s, %s))", l, r)
			}
			return fmt.Sprintf("(%s != %s)", l, r)
		case token.LT, token.LTE, token.GT, token.GTE:
			if g.isStringExpr(mod, e.Left, localTypes) || g.isStringExpr(mod, e.Right, localTypes) {
				return fmt.Sprintf("([(%s ?: @\"\") compare:(%s ?: @\"\")] %s NSOrderedSame)", l, r, e.Op.String())
			}
			return fmt.Sprintf("(%s %s %s)", l, e.Op.String(), r)
		default:
			return fmt.Sprintf("(%s %s %s)", l, e.Op.String(), r)
		}

	case *ast.CastExpr:
		return fmt.Sprintf("((%s)(%s))", g.cType(mod, e.Type), g.emitExprExpected(mod, e.Expr, e.Type, localTypes))

	case *ast.TryExpr:
		initCode := g.emitExpr(mod, e.Expr, localTypes)
		tmpName := fmt.Sprintf("_ow_try_%d", g.deferCounter)
		g.deferCounter++
		zeroVal := "nil"
		if retTT, ok := g.curRetType.(*ast.TupleType); ok && len(retTT.Elems) == 2 {
			zeroVal = g.zeroValueExpr(mod, retTT.Elems[0])
		}
		g.tryHoists = append(g.tryHoists, fmt.Sprintf("__auto_type %s = %s;", tmpName, initCode))
		if g.curRetCType != "" {
			g.tryHoists = append(g.tryHoists, fmt.Sprintf("if (%s._1 != nil) { return (%s){ ._0 = %s, ._1 = %s._1 }; }", tmpName, g.curRetCType, zeroVal, tmpName))
		}
		valExpr := fmt.Sprintf("%s._0", tmpName)
		if tryTupleT, ok := g.inferExprType(mod, e.Expr, localTypes).(*ast.TupleType); ok && len(tryTupleT.Elems) == 2 {
			if opt, isOpt := tryTupleT.Elems[0].(*ast.OptionalType); isOpt && g.isTaggedOptional(mod, opt.Inner) {
				valExpr = fmt.Sprintf("%s._0.value", tmpName)
			}
		}
		return valExpr

	case *ast.MemberExpr:
		// Module alias or module-qualified symbol: `dsp.render` -> `_ow_audio_dsp_render`
		if id, ok := e.Object.(*ast.IdentExpr); ok {
			if targetMod, isAlias := mod.Aliases[id.Name]; isAlias {
				if g.analysis != nil {
					if tm, ok := g.analysis.Modules.Get(targetMod); ok {
						if sym, ok := tm.Scope.Lookup(e.Member); ok && sym.Kind == analyzer.SymExternFunc {
							return e.Member
						}
					}
				}
				return MangleSymbol(targetMod, e.Member)
			}
			if g.analysis != nil && g.analysis.Modules.Has(id.Name) {
				if tm, ok := g.analysis.Modules.Get(id.Name); ok {
					if sym, ok := tm.Scope.Lookup(e.Member); ok && sym.Kind == analyzer.SymExternFunc {
						return e.Member
					}
				}
				return MangleSymbol(id.Name, e.Member)
			}
			// Enum case access: `Mode.idle` -> `_ow_mod_Mode_idle` (or `_ow_mod_Shape_point()` for tagged unit case)
			if sym, found := mod.Scope.Lookup(id.Name); found && sym.Kind == analyzer.SymEnum {
				base := MangleSymbol(mod.Name, id.Name) + "_" + e.Member
				if ed, ok := sym.Decl.(*ast.EnumDecl); ok && ed.HasAssociatedValues() {
					for _, ec := range ed.Cases {
						if ec.Name == e.Member && len(ec.Payload) == 0 {
							return base + "()"
						}
					}
				}
				return base
			}
		}
		// Module-qualified enum case access: `m.Mode.idle` -> `_ow_m_Mode_idle` (or `()` for tagged unit case)
		if outerMem, ok := e.Object.(*ast.MemberExpr); ok {
			if modID, ok := outerMem.Object.(*ast.IdentExpr); ok && g.analysis != nil {
				tModName := modID.Name
				if resolved, isAlias := mod.Aliases[modID.Name]; isAlias {
					tModName = resolved
				}
				if targetMod, ok := g.analysis.Modules.Get(tModName); ok {
					if sym, found := targetMod.Scope.Lookup(outerMem.Member); found && sym.Kind == analyzer.SymEnum {
						base := MangleSymbol(tModName, outerMem.Member) + "_" + e.Member
						if ed, ok := sym.Decl.(*ast.EnumDecl); ok && ed.HasAssociatedValues() {
							for _, ec := range ed.Cases {
								if ec.Name == e.Member && len(ec.Payload) == 0 {
									return base + "()"
								}
							}
						}
						return base
					}
				}
			}
		}
		if e.Member == "count" {
			objT := g.inferExprType(mod, e.Object, localTypes)
			if _, isArr := objT.(*ast.ArrayType); isArr {
				return fmt.Sprintf("((NSUInteger)[%s count])", g.emitExpr(mod, e.Object, localTypes))
			}
			if _, isDict := objT.(*ast.DictType); isDict {
				return fmt.Sprintf("((NSUInteger)[%s count])", g.emitExpr(mod, e.Object, localTypes))
			}
			if nt, isNamed := objT.(*ast.NamedType); isNamed && nt.Name == "Set" {
				return fmt.Sprintf("((NSUInteger)[%s count])", g.emitExpr(mod, e.Object, localTypes))
			}
			if _, isCSlice := objT.(*ast.CSliceType); isCSlice {
				return fmt.Sprintf("((%s).len)", g.emitExpr(mod, e.Object, localTypes))
			}
			if ca, isCArray := objT.(*ast.CArrayType); isCArray {
				return fmt.Sprintf("((int64_t)%d)", ca.Len)
			}
		}
		if e.Member == "ptr" {
			objT := g.inferExprType(mod, e.Object, localTypes)
			if _, isCSlice := objT.(*ast.CSliceType); isCSlice {
				return fmt.Sprintf("((%s).ptr)", g.emitExpr(mod, e.Object, localTypes))
			}
			if _, isCArray := objT.(*ast.CArrayType); isCArray {
				return fmt.Sprintf("((%s).data)", g.emitExpr(mod, e.Object, localTypes))
			}
		}
		if se, ok := e.Object.(*ast.SelfExpr); ok && !se.IsSuper && g.inMutatingObj {
			return fmt.Sprintf("self->%s", SafeLocalIdent(e.Member))
		}
		if id, ok := e.Object.(*ast.IdentExpr); ok && g.inoutVars != nil && g.inoutVars[id.Name] {
			return fmt.Sprintf("%s->%s", SafeLocalIdent(id.Name), SafeLocalIdent(e.Member))
		}
		return fmt.Sprintf("%s.%s", g.emitExpr(mod, e.Object, localTypes), e.Member)

	case *ast.CallExpr:
		if id, ok := e.Callee.(*ast.IdentExpr); ok {
			if id.Name == "print" && len(e.Args) == 1 {
				return g.emitPrintCall(mod, e.Args[0].Value, localTypes)
			}
			if id.Name == "nslog" && len(e.Args) == 1 {
				return fmt.Sprintf("NSLog(@\"%%@\", %s)", g.emitExpr(mod, e.Args[0].Value, localTypes))
			}
			if id.Name == "assert" && (len(e.Args) == 1 || len(e.Args) == 2) {
				condCode := g.emitExpr(mod, e.Args[0].Value, localTypes)
				msgCode := "nil"
				if len(e.Args) == 2 {
					msgCode = g.emitExpr(mod, e.Args[1].Value, localTypes)
				}
				return g.emitAssertExpr(e.Pos, condCode, msgCode)
			}
			if id.Name == "assertEq" && (len(e.Args) == 2 || len(e.Args) == 3) {
				aCode := g.emitExpr(mod, e.Args[0].Value, localTypes)
				bCode := g.emitExpr(mod, e.Args[1].Value, localTypes)
				aT := g.inferExprType(mod, e.Args[0].Value, localTypes)
				bT := g.inferExprType(mod, e.Args[1].Value, localTypes)
				eqExpr := fmt.Sprintf("((%s) == (%s))", aCode, bCode)
				if isStringType(aT) || isStringType(bT) {
					eqExpr = fmt.Sprintf("_ow_str_eq(%s, %s)", aCode, bCode)
				}
				msgCode := "nil"
				if len(e.Args) == 3 {
					msgCode = g.emitExpr(mod, e.Args[2].Value, localTypes)
				}
				return g.emitAssertExpr(e.Pos, eqExpr, msgCode)
			}
			if id.Name == "args" && len(e.Args) == 0 {
				return "[[NSProcessInfo processInfo] arguments]"
			}
			if id.Name == "readFile" && len(e.Args) == 1 {
				return fmt.Sprintf("_ow_io_read_file(%s)", g.emitExpr(mod, e.Args[0].Value, localTypes))
			}
			if id.Name == "writeFile" && len(e.Args) == 2 {
				return fmt.Sprintf("_ow_io_write_file(%s, %s)", g.emitExpr(mod, e.Args[0].Value, localTypes), g.emitExpr(mod, e.Args[1].Value, localTypes))
			}
			if id.Name == "fileExists" && len(e.Args) == 1 {
				return fmt.Sprintf("_ow_io_file_exists(%s)", g.emitExpr(mod, e.Args[0].Value, localTypes))
			}
			if id.Name == "isDirectory" && len(e.Args) == 1 {
				return fmt.Sprintf("_ow_io_is_dir(%s)", g.emitExpr(mod, e.Args[0].Value, localTypes))
			}
			if id.Name == "isRegularFile" && len(e.Args) == 1 {
				return fmt.Sprintf("_ow_io_is_file(%s)", g.emitExpr(mod, e.Args[0].Value, localTypes))
			}
			if id.Name == "makeError" && len(e.Args) == 3 {
				return fmt.Sprintf("_ow_make_error(%s, (int64_t)(%s), %s)",
					g.emitExpr(mod, e.Args[0].Value, localTypes),
					g.emitExpr(mod, e.Args[1].Value, localTypes),
					g.emitExpr(mod, e.Args[2].Value, localTypes))
			}
			if id.Name == "fromCodePoint" && len(e.Args) == 1 {
				return fmt.Sprintf("_ow_str_from_cp((int64_t)(%s))", g.emitExpr(mod, e.Args[0].Value, localTypes))
			}
			// Built-in pure C math & time helpers (if not shadowed by user declaration)
			if _, shadowed := mod.Scope.Lookup(id.Name); !shadowed {
				if localTypes == nil || localTypes[id.Name] == nil {
					switch id.Name {
					case "min":
						if len(e.Args) == 2 {
							a := g.emitExpr(mod, e.Args[0].Value, localTypes)
							b := g.emitExpr(mod, e.Args[1].Value, localTypes)
							idNum := g.deferCounter
							g.deferCounter++
							return fmt.Sprintf("({ __typeof__((%s) + (%s)) _ow_a_%d = (%s); __typeof__((%s) + (%s)) _ow_b_%d = (%s); _ow_a_%d < _ow_b_%d ? _ow_a_%d : _ow_b_%d; })", a, b, idNum, a, a, b, idNum, b, idNum, idNum, idNum, idNum)
						}
					case "max":
						if len(e.Args) == 2 {
							a := g.emitExpr(mod, e.Args[0].Value, localTypes)
							b := g.emitExpr(mod, e.Args[1].Value, localTypes)
							idNum := g.deferCounter
							g.deferCounter++
							return fmt.Sprintf("({ __typeof__((%s) + (%s)) _ow_a_%d = (%s); __typeof__((%s) + (%s)) _ow_b_%d = (%s); _ow_a_%d > _ow_b_%d ? _ow_a_%d : _ow_b_%d; })", a, b, idNum, a, a, b, idNum, b, idNum, idNum, idNum, idNum)
						}
					case "clamp":
						if len(e.Args) == 3 {
							x := g.emitExpr(mod, e.Args[0].Value, localTypes)
							lo := g.emitExpr(mod, e.Args[1].Value, localTypes)
							hi := g.emitExpr(mod, e.Args[2].Value, localTypes)
							idNum := g.deferCounter
							g.deferCounter++
							return fmt.Sprintf("({ __typeof__((%s) + (%s) + (%s)) _ow_x_%d = (%s); __typeof__((%s) + (%s) + (%s)) _ow_lo_%d = (%s); __typeof__((%s) + (%s) + (%s)) _ow_hi_%d = (%s); if (_ow_lo_%d > _ow_hi_%d) { __typeof__(_ow_lo_%d) _ow_t_%d = _ow_lo_%d; _ow_lo_%d = _ow_hi_%d; _ow_hi_%d = _ow_t_%d; } _ow_x_%d < _ow_lo_%d ? _ow_lo_%d : (_ow_x_%d > _ow_hi_%d ? _ow_hi_%d : _ow_x_%d); })",
								x, lo, hi, idNum, x,
								x, lo, hi, idNum, lo,
								x, lo, hi, idNum, hi,
								idNum, idNum, idNum, idNum, idNum, idNum, idNum, idNum, idNum,
								idNum, idNum, idNum, idNum, idNum, idNum, idNum)
						}
					case "abs":
						if len(e.Args) == 1 {
							x := g.emitExpr(mod, e.Args[0].Value, localTypes)
							return g.emitAbsCall(mod, e.Args[0].Value, x, localTypes)
						}
					case "nowMs":
						if len(e.Args) == 0 {
							return "_ow_now_ms()"
						}
					case "sleepMs":
						if len(e.Args) == 1 {
							return fmt.Sprintf("_ow_sleep_ms((int64_t)(%s))", g.emitExpr(mod, e.Args[0].Value, localTypes))
						}
					}
				}
			}
			// User class instantiation: Node() -> [[_ow_<mod>_Node alloc] init]
			if sym, found := mod.Scope.Lookup(id.Name); found && sym.Kind == analyzer.SymClass && len(e.Args) == 0 {
				return fmt.Sprintf("[[%s alloc] init]", MangleSymbol(mod.Name, id.Name))
			}
			// POD object instantiation: Vec2() or Vec2(x: 1.0, y: 2.0) or Pair<i64, f32>(1, 2.0)
			if sym, found := mod.Scope.Lookup(id.Name); found && sym.Kind == analyzer.SymObject {
				if objDecl, ok := sym.Decl.(*ast.ObjectDecl); ok {
					if len(objDecl.TypeParams) > 0 {
						if tArgs := g.callTypeArgs(mod, e); len(tArgs) == len(objDecl.TypeParams) {
							return g.emitGenericObjectInitCall(mod, mod.Name, objDecl, tArgs, e.Args, localTypes)
						}
					}
					return g.emitObjectInitCall(mod, mod.Name, objDecl, e.Args, localTypes)
				}
			}
			// Generic function call: swap<i64>(&a, &b) or swap(&a, &b)
			if sym, found := mod.Scope.Lookup(id.Name); found && sym.Kind == analyzer.SymFunc {
				if fnDecl, ok := sym.Decl.(*ast.FuncDecl); ok && len(fnDecl.TypeParams) > 0 {
					if tArgs := g.callTypeArgs(mod, e); len(tArgs) == len(fnDecl.TypeParams) {
						return g.emitGenericFuncCall(mod, mod.Name, fnDecl, tArgs, e.Args, localTypes)
					}
				}
			}
			// Set<T>() / Set<T>(arr) constructor
			if id.Name == "Set" {
				if len(e.Args) == 0 {
					return "[NSMutableSet set]"
				}
				if len(e.Args) == 1 {
					return fmt.Sprintf("[NSMutableSet setWithArray:%s]", g.emitExpr(mod, e.Args[0].Value, localTypes))
				}
			}
			// Cocoa class instantiation: NSWindow(contentRect: ...) -> [[NSWindow alloc] initWithContentRect:...]
			if g.isCocoaClass(id.Name) {
				return g.emitCocoaInitCall(mod, id.Name, e.Args, localTypes)
			}
		}
		if mem, ok := e.Callee.(*ast.MemberExpr); ok {
			// Built-in Array & Dict methods
			if code, handled := g.emitCollectionMethodCall(mod, mem.Object, mem.Member, e.Args, localTypes); handled {
				return code
			}
			// Built-in String methods
			if g.isStringExpr(mod, mem.Object, localTypes) {
				if code, handled := g.emitStringMethodCall(mod, mem.Object, mem.Member, e.Args, localTypes); handled {
					return code
				}
			}
			// Cross-module POD object instantiation & generic function calls: dsp.FilterState(...), util.swap<i64>(...)
			if objID, ok := mem.Object.(*ast.IdentExpr); ok && g.analysis != nil {
				tModName := objID.Name
				if resolved, isAlias := mod.Aliases[objID.Name]; isAlias {
					tModName = resolved
				}
				if targetMod, ok := g.analysis.Modules.Get(tModName); ok {
					if sym, found := targetMod.Scope.Lookup(mem.Member); found {
						if sym.Kind == analyzer.SymClass && len(e.Args) == 0 {
							return fmt.Sprintf("[[%s alloc] init]", MangleSymbol(tModName, mem.Member))
						}
						if sym.Kind == analyzer.SymObject {
							if objDecl, ok := sym.Decl.(*ast.ObjectDecl); ok {
								if len(objDecl.TypeParams) > 0 {
									if tArgs := g.callTypeArgs(mod, e); len(tArgs) == len(objDecl.TypeParams) {
										return g.emitGenericObjectInitCall(mod, tModName, objDecl, tArgs, e.Args, localTypes)
									}
								}
								return g.emitObjectInitCall(mod, tModName, objDecl, e.Args, localTypes)
							}
						} else if sym.Kind == analyzer.SymFunc {
							if fnDecl, ok := sym.Decl.(*ast.FuncDecl); ok && len(fnDecl.TypeParams) > 0 {
								if tArgs := g.callTypeArgs(mod, e); len(tArgs) == len(fnDecl.TypeParams) {
									return g.emitGenericFuncCall(mod, tModName, fnDecl, tArgs, e.Args, localTypes)
								}
							}
						}
					}
				}
			}
			// POD object method call: v.lengthSq() / v.translate(1.0, 2.0)
			if code, handled := g.emitObjectMethodCall(mod, mem.Object, mem.Member, e.Args, localTypes); handled {
				return code
			}
			// Cocoa class method: NSApplication.sharedApplication() -> [NSApplication sharedApplication]
			if objID, ok := mem.Object.(*ast.IdentExpr); ok && g.isCocoaClass(objID.Name) {
				return g.emitObjCMessage(mod, objID.Name, mem.Member, e.Args, localTypes, objID.Name, true)
			}
			// Objective-C instance method on user `class` or Cocoa object
			if className, isObjC := g.objCReceiverClass(mod, mem.Object, localTypes); isObjC {
				if !g.isClassClosureProperty(mod, className, mem.Member) {
					recv := g.emitExpr(mod, mem.Object, localTypes)
					return g.emitObjCMessage(mod, recv, mem.Member, e.Args, localTypes, className, false)
				}
			}
		}
		callee := g.emitExpr(mod, e.Callee, localTypes)
		paramTypes := g.resolveCallParamTypes(mod, e.Callee, localTypes)
		args := make([]string, len(e.Args))
		for i, a := range e.Args {
			var pType ast.TypeExpr
			if i < len(paramTypes) {
				pType = paramTypes[i]
			}
			args[i] = g.emitExprExpected(mod, a.Value, pType, localTypes)
		}
		return fmt.Sprintf("%s(%s)", callee, strings.Join(args, ", "))

	case *ast.IndexExpr:
		objT := g.inferExprType(mod, e.Object, localTypes)
		if _, isCSlice := objT.(*ast.CSliceType); isCSlice {
			return fmt.Sprintf("((%s).ptr[(%s)])", g.emitExpr(mod, e.Object, localTypes), g.emitExpr(mod, e.Index, localTypes))
		}
		if _, isCArray := objT.(*ast.CArrayType); isCArray {
			return fmt.Sprintf("((%s).data[(%s)])", g.emitExpr(mod, e.Object, localTypes), g.emitExpr(mod, e.Index, localTypes))
		}
		if _, isCPtr := objT.(*ast.CPtrType); isCPtr {
			return fmt.Sprintf("((%s)[(%s)])", g.emitExpr(mod, e.Object, localTypes), g.emitExpr(mod, e.Index, localTypes))
		}
		raw := g.emitRawIndexAccess(mod, e, localTypes)
		if elemT := g.indexedElemType(mod, e, localTypes); elemT != nil {
			if unbox, isPrim := isBoxablePrimitive(elemT); isPrim {
				return fmt.Sprintf("[(%s) %s]", raw, unbox)
			}
		}
		return raw

	case *ast.ForceUnwrapExpr:
		if innerT := g.inferExprType(mod, e.Expr, localTypes); innerT != nil {
			if opt, ok := innerT.(*ast.OptionalType); ok && g.isTaggedOptional(mod, opt.Inner) {
				return fmt.Sprintf("((%s).value)", g.emitExpr(mod, e.Expr, localTypes))
			}
		}
		return g.emitExpr(mod, e.Expr, localTypes)

	case *ast.ArrayLit:
		// Type-erased raw NSArray literal (never NSArray<T>*), boxing primitive elements
		elems := make([]string, len(e.Elems))
		for i, el := range e.Elems {
			code := g.emitExpr(mod, el, localTypes)
			elems[i] = g.boxIfPrimitive(mod, el, code, localTypes)
		}
		return fmt.Sprintf("@[%s]", strings.Join(elems, ", "))

	case *ast.CSliceInitExpr:
		structName := analyzer.CSliceStructName(e.Elem, mod.Name)
		elemCType := g.cType(mod, e.Elem)
		ptrCode := g.emitExpr(mod, e.Ptr, localTypes)
		countCode := g.emitExpr(mod, e.Count, localTypes)
		return fmt.Sprintf("(%s){ .ptr = (%s *)(%s), .len = (int64_t)(%s) }", structName, elemCType, ptrCode, countCode)

	case *ast.DictLit:
		entries := make([]string, len(e.Entries))
		for i, ent := range e.Entries {
			kCode := g.boxIfPrimitive(mod, ent.Key, g.emitExpr(mod, ent.Key, localTypes), localTypes)
			vCode := g.boxIfPrimitive(mod, ent.Value, g.emitExpr(mod, ent.Value, localTypes), localTypes)
			entries[i] = fmt.Sprintf("%s: %s", kCode, vCode)
		}
		return fmt.Sprintf("@{%s}", strings.Join(entries, ", "))

	case *ast.TupleExpr:
		var tupleExpected *ast.TupleType
		if tt, ok := expected.(*ast.TupleType); ok {
			tupleExpected = tt
		} else if opt, ok := expected.(*ast.OptionalType); ok {
			if tt, ok := opt.Inner.(*ast.TupleType); ok {
				tupleExpected = tt
			}
		}
		fields := make([]string, len(e.Elems))
		for i, el := range e.Elems {
			var elemExpected ast.TypeExpr
			if tupleExpected != nil && i < len(tupleExpected.Elems) {
				elemExpected = tupleExpected.Elems[i]
			}
			fields[i] = fmt.Sprintf("._%d = %s", i, g.emitExprExpected(mod, el, elemExpected, localTypes))
		}
		return fmt.Sprintf("{ %s }", strings.Join(fields, ", "))

	case *ast.ClosureExpr:
		savedHoists := g.tryHoists
		g.tryHoists = nil
		defer func() { g.tryHoists = savedHoists }()
		ret := g.cType(mod, e.ReturnType)
		closureTypes := cloneLocalTypes(localTypes)
		var params []string
		for _, p := range e.Params {
			closureTypes[p.Name] = p.Type
			params = append(params, g.cDecl(mod, p.Type, SafeLocalIdent(p.Name)))
		}
		paramStr := "void"
		if len(params) > 0 {
			paramStr = strings.Join(params, ", ")
		}
		if e.Body == nil || len(e.Body.Stmts) == 0 {
			return fmt.Sprintf("^%s(%s) {}", ret, paramStr)
		}
		// Inline single-expression closure body
		if len(e.Body.Stmts) == 1 {
			if es, ok := e.Body.Stmts[0].(*ast.ExprStmt); ok {
				if ret == "void" {
					return fmt.Sprintf("^%s(%s) { %s; }", ret, paramStr, g.emitExpr(mod, es.Expr, closureTypes))
				}
				return fmt.Sprintf("^%s(%s) { return %s; }", ret, paramStr, g.emitExprExpected(mod, es.Expr, e.ReturnType, closureTypes))
			}
		}
		// Multi-statement closure body
		sub := newLineWriter("", nil)
		for i, st := range e.Body.Stmts {
			isLast := i == len(e.Body.Stmts)-1
			if isLast && ret != "void" {
				if es, ok := st.(*ast.ExprStmt); ok {
					sub.writeln(fmt.Sprintf("        return %s;", g.emitExpr(mod, es.Expr, closureTypes)))
					continue
				}
			}
			g.emitStmt(sub, mod, st, "        ", closureTypes)
		}
		return fmt.Sprintf("^%s(%s) {\n%s    }", ret, paramStr, sub.String())
	}
	return ""
}

func (g *Generator) emitPrintCall(mod *analyzer.ModuleInfo, arg ast.Expr, localTypes map[string]ast.TypeExpr) string {
	code := g.emitExpr(mod, arg, localTypes)
	t := g.inferExprType(mod, arg, localTypes)
	if t != nil {
		spec, castExpr := g.formatSpecForType(t, code)
		if spec == "%@" {
			if nt, ok := t.(*ast.NamedType); ok && nt.Name == "String" {
				return fmt.Sprintf("printf(\"%%s\\n\", [(%s) UTF8String])", code)
			}
			return fmt.Sprintf("printf(\"%%s\\n\", [[NSString stringWithFormat:@\"%%@\", %s] UTF8String])", castExpr)
		}
		return fmt.Sprintf("printf(%q, %s)", spec+"\n", castExpr)
	}
	return fmt.Sprintf("printf(\"%%s\\n\", [(%s) UTF8String])", code)
}

func isStringType(t ast.TypeExpr) bool {
	if opt, ok := t.(*ast.OptionalType); ok {
		t = opt.Inner
	}
	nt, ok := t.(*ast.NamedType)
	return ok && (nt.Name == "String" || nt.Name == "NSString")
}

func (g *Generator) emitAssertExpr(pos token.Pos, condCode, msgCode string) string {
	fileLit := strconv.Quote(pos.File)
	if g.TestMode {
		return fmt.Sprintf("_ow_test_assert((%s), %s, %d, %s)", condCode, fileLit, pos.Line, msgCode)
	}
	if msgCode == "nil" {
		return fmt.Sprintf("({ if (!(%s)) { fprintf(stderr, \"Assertion failed at %%s:%%d\\n\", %s, %d); abort(); } })", condCode, fileLit, pos.Line)
	}
	return fmt.Sprintf("({ if (!(%s)) { fprintf(stderr, \"Assertion failed at %%s:%%d: %%s\\n\", %s, %d, [(%s) UTF8String]); abort(); } })", condCode, fileLit, pos.Line, msgCode)
}

// emitInterpString emits 64-bit non-truncating [NSString stringWithFormat:...] per SPEC §4.5.
func (g *Generator) emitInterpString(mod *analyzer.ModuleInfo, e *ast.InterpStringExpr, localTypes map[string]ast.TypeExpr) string {
	var fmtBuf strings.Builder
	var args []string
	for _, part := range e.Parts {
		if sl, ok := part.(*ast.StringLit); ok {
			escaped := strings.ReplaceAll(sl.Value, "%", "%%")
			fmtBuf.WriteString(escaped)
			continue
		}
		customFmt := ""
		actualPart := part
		if fe, ok := part.(*ast.FormattedExpr); ok {
			customFmt = fe.Format
			actualPart = fe.Expr
		}
		exprCode := g.emitExpr(mod, actualPart, localTypes)
		var partType ast.TypeExpr
		if id, ok := actualPart.(*ast.IdentExpr); ok && localTypes != nil {
			partType = localTypes[id.Name]
		}
		if partType == nil {
			partType = g.inferExprType(mod, actualPart, localTypes)
		}
		var spec, castExpr string
		if customFmt != "" {
			spec, castExpr = g.customFormatSpecForType(partType, exprCode, customFmt)
		} else {
			spec, castExpr = g.formatSpecForType(partType, exprCode)
		}
		fmtBuf.WriteString(spec)
		args = append(args, castExpr)
	}
	if len(args) == 0 {
		return fmt.Sprintf("@%q", fmtBuf.String())
	}
	return fmt.Sprintf("[NSString stringWithFormat:@%q, %s]", fmtBuf.String(), strings.Join(args, ", "))
}

func (g *Generator) formatSpecForType(t ast.TypeExpr, exprCode string) (string, string) {
	if nt, ok := t.(*ast.NamedType); ok {
		canon := nt.Name
		if c, ok := token.CanonicalSoftType(nt.Name); ok {
			canon = c
		}
		switch canon {
		case "i8", "i16":
			return "%d", fmt.Sprintf("(int)(%s)", exprCode)
		case "ui8", "ui16":
			return "%u", fmt.Sprintf("(unsigned int)(%s)", exprCode)
		case "i32":
			return "%d", fmt.Sprintf("(int32_t)(%s)", exprCode)
		case "ui32":
			return "%u", fmt.Sprintf("(uint32_t)(%s)", exprCode)
		case "i64":
			return "%lld", fmt.Sprintf("(long long)(%s)", exprCode)
		case "ui64":
			return "%llu", fmt.Sprintf("(unsigned long long)(%s)", exprCode)
		case "isize":
			return "%ld", fmt.Sprintf("(long)(%s)", exprCode)
		case "usize":
			return "%lu", fmt.Sprintf("(unsigned long)(%s)", exprCode)
		case "f32", "f64":
			return "%f", fmt.Sprintf("(double)(%s)", exprCode)
		case "@cPtr":
			return "%p", fmt.Sprintf("(void *)(%s)", exprCode)
		case "@cStr":
			return "%s", fmt.Sprintf("(const char *)(%s)", exprCode)
		case "bool":
			return "%@", fmt.Sprintf("((%s) ? @\"YES\" : @\"NO\")", exprCode)
		case "String":
			return "%@", fmt.Sprintf("(%s)", exprCode)
		}
	}
	if ft, ok := t.(*ast.FuncType); ok && ft.IsCFn {
		return "%p", fmt.Sprintf("(void *)(%s)", exprCode)
	}
	return "%@", fmt.Sprintf("(%s)", exprCode)
}

func (g *Generator) customFormatSpecForType(t ast.TypeExpr, exprCode, rawFmt string) (string, string) {
	f := strings.TrimPrefix(rawFmt, "%")
	if f == "" {
		return g.formatSpecForType(t, exprCode)
	}
	last := f[len(f)-1]
	canon := ""
	if nt, ok := t.(*ast.NamedType); ok {
		canon = nt.Name
		if c, ok := token.CanonicalSoftType(nt.Name); ok {
			canon = c
		}
	}

	switch last {
	case 'f', 'F', 'e', 'E', 'g', 'G':
		return "%" + f, fmt.Sprintf("(double)(%s)", exprCode)
	case 'd', 'i':
		prefix := f[:len(f)-1]
		switch canon {
		case "i64":
			if !strings.HasSuffix(prefix, "ll") {
				prefix += "ll"
			}
			return "%" + prefix + string(last), fmt.Sprintf("(long long)(%s)", exprCode)
		case "isize":
			if !strings.HasSuffix(prefix, "l") {
				prefix += "l"
			}
			return "%" + prefix + string(last), fmt.Sprintf("(long)(%s)", exprCode)
		default:
			return "%" + f, fmt.Sprintf("(int)(%s)", exprCode)
		}
	case 'u', 'x', 'X', 'o':
		prefix := f[:len(f)-1]
		switch canon {
		case "ui64", "i64":
			if !strings.HasSuffix(prefix, "ll") {
				prefix += "ll"
			}
			return "%" + prefix + string(last), fmt.Sprintf("(unsigned long long)(%s)", exprCode)
		case "usize", "isize":
			if !strings.HasSuffix(prefix, "l") {
				prefix += "l"
			}
			return "%" + prefix + string(last), fmt.Sprintf("(unsigned long)(%s)", exprCode)
		default:
			return "%" + f, fmt.Sprintf("(unsigned int)(%s)", exprCode)
		}
	case 'c':
		return "%" + f, fmt.Sprintf("(int)(%s)", exprCode)
	case 'p':
		return "%" + f, fmt.Sprintf("(void *)(%s)", exprCode)
	case 's':
		if canon == "String" {
			return "%" + f, fmt.Sprintf("[(%s) UTF8String]", exprCode)
		}
		return "%" + f, fmt.Sprintf("(const char *)(%s)", exprCode)
	case '@':
		return "%" + f, fmt.Sprintf("(%s)", exprCode)
	default:
		return "%" + f, fmt.Sprintf("(%s)", exprCode)
	}
}

