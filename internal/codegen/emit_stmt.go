package codegen

import (
	"fmt"
	"strings"

	"owift/internal/analyzer"
	"owift/internal/ast"
	"owift/internal/diagnostic"
	"owift/internal/token"
)

func (g *Generator) emitBlockStmts(w *lineWriter, mod *analyzer.ModuleInfo, blk *ast.BlockStmt, indent string, localTypes map[string]ast.TypeExpr) {
	if blk == nil {
		return
	}
	savedNarrow := cloneStringMap(g.narrowedValOpts)
	defer func() { g.narrowedValOpts = savedNarrow }()
	for _, s := range blk.Stmts {
		g.emitStmt(w, mod, s, indent, localTypes)
	}
}

func cloneStringMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func stripOuterParens(s string) string {
	for len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')' {
		depth := 0
		wrapsAll := true
		for i := 0; i < len(s); i++ {
			if s[i] == '(' {
				depth++
			} else if s[i] == ')' {
				depth--
				if depth == 0 && i < len(s)-1 {
					wrapsAll = false
					break
				}
			}
		}
		if !wrapsAll || depth != 0 {
			break
		}
		s = s[1 : len(s)-1]
	}
	return s
}

func (g *Generator) flushTryHoists(w *lineWriter, pos token.Pos, indent string) {
	if len(g.tryHoists) == 0 {
		return
	}
	for _, line := range g.tryHoists {
		w.writelnMapped(pos, diagnostic.OriginInternalBug, indent+line)
	}
	g.tryHoists = g.tryHoists[:0]
}

func codegenNarrowedNilIdent(cond ast.Expr) (string, bool) {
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

func (g *Generator) emitStmt(w *lineWriter, mod *analyzer.ModuleInfo, stmt ast.Stmt, indent string, localTypes map[string]ast.TypeExpr) {
	switch s := stmt.(type) {
	case *ast.VarDecl:
		if s.ElseErrBody != nil {
			tmpRes := fmt.Sprintf("_ow_res_%d", g.deferCounter)
			g.deferCounter++
			initT := g.inferExprType(mod, s.Init, localTypes)
			var valType ast.TypeExpr = s.Type
			var errType ast.TypeExpr = &ast.NamedType{Name: "NSError"}
			if valType == nil {
				if tt, ok := initT.(*ast.TupleType); ok && len(tt.Elems) >= 2 {
					valType = tt.Elems[0]
					if opt, isOpt := valType.(*ast.OptionalType); isOpt && !g.isValueType(mod, opt.Inner) {
						valType = opt.Inner
					}
					errType = tt.Elems[1]
					if opt, isOpt := errType.(*ast.OptionalType); isOpt {
						errType = opt.Inner
					}
				}
			}
			localTypes[s.Name] = valType
			errTypes := cloneLocalTypes(localTypes)
			errTypes[s.ElseErrName] = errType
			initCode := g.emitExpr(mod, s.Init, localTypes)
			g.flushTryHoists(w, s.Pos, indent)
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s__auto_type %s = %s;", indent, tmpRes, initCode))
			w.writeln(fmt.Sprintf("%sif (%s._1 != nil) {", indent, tmpRes))
			w.writeln(fmt.Sprintf("%s    %s = %s._1;", indent, g.cDecl(mod, errType, SafeLocalIdent(s.ElseErrName)), tmpRes))
			g.emitBlockStmts(w, mod, s.ElseErrBody, indent+"    ", errTypes)
			w.writeln(indent + "}")
			name := SafeLocalIdent(s.Name)
			valDecl := g.cDecl(mod, valType, name)
			if !s.IsLet && g.blockVars != nil && g.blockVars[s.Name] {
				valDecl = "__block " + valDecl
			}
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s%s = %s._0;", indent, valDecl, tmpRes))
			return
		}
		if tryExpr, isTry := s.Init.(*ast.TryExpr); isTry {
			tmpName := fmt.Sprintf("_ow_try_%d", g.deferCounter)
			g.deferCounter++
			initCode := g.emitExpr(mod, tryExpr.Expr, localTypes)
			g.flushTryHoists(w, s.Pos, indent)
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s__auto_type %s = %s;", indent, tmpName, initCode))
			zeroVal := "nil"
			if retTT, ok := g.curRetType.(*ast.TupleType); ok && len(retTT.Elems) == 2 {
				zeroVal = g.zeroValueExpr(mod, retTT.Elems[0])
			}
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sif (%s._1 != nil) { return (%s){ ._0 = %s, ._1 = %s._1 }; }", indent, tmpName, g.curRetCType, zeroVal, tmpName))
			if s.Name == "_" {
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s(void)(%s._0);", indent, tmpName))
				return
			}
			inferredType := s.Type
			if inferredType == nil {
				inferredType = g.inferExprType(mod, tryExpr, localTypes)
			}
			localTypes[s.Name] = inferredType
			qual := ""
			if !s.IsLet && g.blockVars != nil && g.blockVars[s.Name] {
				qual = "__block "
			}
			name := SafeLocalIdent(s.Name)
			declStr := ""
			if inferredType != nil {
				declStr = g.cDecl(mod, inferredType, name)
			} else {
				declStr = "__auto_type " + name
			}
			valExpr := fmt.Sprintf("%s._0", tmpName)
			if tryTupleT, ok := g.inferExprType(mod, tryExpr.Expr, localTypes).(*ast.TupleType); ok && len(tryTupleT.Elems) == 2 {
				if opt, isOpt := tryTupleT.Elems[0].(*ast.OptionalType); isOpt && g.isTaggedOptional(mod, opt.Inner) {
					valExpr = fmt.Sprintf("%s._0.value", tmpName)
				}
			}
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s%s%s = %s;", indent, qual, declStr, valExpr))
			return
		}
		if s.Name == "_" {
			if s.Init != nil {
				initCode := g.emitExprExpected(mod, s.Init, s.Type, localTypes)
				g.flushTryHoists(w, s.Pos, indent)
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s(void)(%s);", indent, initCode))
			}
			return
		}
		inferredType := s.Type
		if inferredType == nil {
			inferredType = g.inferExprType(mod, s.Init, localTypes)
		}
		localTypes[s.Name] = inferredType
		qual := ""
		if s.IsWeak {
			qual = "__weak "
		} else if s.IsUnowned {
			qual = "__unsafe_unretained "
		} else if !s.IsLet && g.blockVars != nil && g.blockVars[s.Name] {
			qual = "__block "
		}
		name := SafeLocalIdent(s.Name)

		// Mutable `var` collections use NSMutableArray / NSMutableDictionary / NSMutableSet
		isMutArr := false
		isMutDict := false
		isMutSet := false
		if !s.IsLet {
			if _, ok := inferredType.(*ast.ArrayType); ok {
				isMutArr = true
			} else if _, ok := s.Init.(*ast.ArrayLit); ok {
				isMutArr = true
			}
			if _, ok := inferredType.(*ast.DictType); ok {
				isMutDict = true
			} else if _, ok := s.Init.(*ast.DictLit); ok {
				isMutDict = true
			}
			if nt, ok := inferredType.(*ast.NamedType); ok && nt.Name == "Set" {
				isMutSet = true
			}
		}

		var declStr string
		if isMutArr {
			declStr = "NSMutableArray * " + name
		} else if isMutDict {
			declStr = "NSMutableDictionary * " + name
		} else if isMutSet {
			declStr = "NSMutableSet * " + name
		} else if inferredType != nil {
			declStr = g.cDecl(mod, inferredType, name)
		} else {
			declStr = g.inferExprCType(mod, s.Init, localTypes) + " " + name
		}

		if s.Init != nil {
			initCode := g.emitExprExpected(mod, s.Init, s.Type, localTypes)
			g.flushTryHoists(w, s.Pos, indent)
			if isMutArr {
				if al, ok := s.Init.(*ast.ArrayLit); ok && len(al.Elems) == 0 {
					initCode = "[NSMutableArray array]"
				} else {
					initCode = fmt.Sprintf("[(%s) mutableCopy]", initCode)
				}
			} else if isMutDict {
				if dl, ok := s.Init.(*ast.DictLit); ok && len(dl.Entries) == 0 {
					initCode = "[NSMutableDictionary dictionary]"
				} else {
					initCode = fmt.Sprintf("[(%s) mutableCopy]", initCode)
				}
			}
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s%s%s = %s;", indent, qual, declStr, initCode))
		} else if _, isCArray := inferredType.(*ast.CArrayType); isCArray {
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s%s%s = { 0 };", indent, qual, declStr))
		} else {
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s%s%s;", indent, qual, declStr))
		}

	case *ast.TupleDestructDecl:
		tmpName := fmt.Sprintf("_ow_tup_%d", g.deferCounter)
		g.deferCounter++
		initType := g.inferExprType(mod, s.Init, localTypes)
		initCode := g.emitExpr(mod, s.Init, localTypes)
		g.flushTryHoists(w, s.Pos, indent)
		w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s__auto_type %s = %s;", indent, tmpName, initCode))
		for i, name := range s.Names {
			if name == "_" {
				continue
			}
			if tt, ok := initType.(*ast.TupleType); ok && i < len(tt.Elems) {
				localTypes[name] = tt.Elems[i]
			}
			w.writeln(fmt.Sprintf("%s__auto_type %s = %s._%d;", indent, SafeLocalIdent(name), tmpName, i))
		}

	case *ast.AssignStmt:
		if idxExpr, ok := s.Target.(*ast.IndexExpr); ok {
			objCode := g.emitExpr(mod, idxExpr.Object, localTypes)
			idxCode := g.emitExpr(mod, idxExpr.Index, localTypes)
			objT := g.inferExprType(mod, idxExpr.Object, localTypes)

			if csT, isCSlice := objT.(*ast.CSliceType); isCSlice {
				valCode := g.emitExprExpected(mod, s.Value, csT.Elem, localTypes)
				g.flushTryHoists(w, s.Pos, indent)
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s(%s).ptr[(%s)] %s %s;", indent, objCode, idxCode, s.Op.String(), valCode))
				return
			}
			if caT, isCArray := objT.(*ast.CArrayType); isCArray {
				valCode := g.emitExprExpected(mod, s.Value, caT.Elem, localTypes)
				g.flushTryHoists(w, s.Pos, indent)
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s(%s).data[(%s)] %s %s;", indent, objCode, idxCode, s.Op.String(), valCode))
				return
			}
			if cpT, isCPtr := objT.(*ast.CPtrType); isCPtr {
				valCode := g.emitExprExpected(mod, s.Value, cpT.Elem, localTypes)
				g.flushTryHoists(w, s.Pos, indent)
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s(%s)[(%s)] %s %s;", indent, objCode, idxCode, s.Op.String(), valCode))
				return
			}

			valCode := g.emitExpr(mod, s.Value, localTypes)
			g.flushTryHoists(w, s.Pos, indent)

			var finalVal string
			if s.Op == token.ASSIGN {
				finalVal = g.boxIfPrimitive(mod, s.Value, valCode, localTypes)
			} else {
				unboxedLHS := g.emitExpr(mod, idxExpr, localTypes)
				opStr := strings.TrimSuffix(s.Op.String(), "=")
				finalVal = fmt.Sprintf("@((%s) %s (%s))", unboxedLHS, opStr, valCode)
			}

			switch objT.(type) {
			case *ast.ArrayType:
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s_ow_arr_set(%s, (NSInteger)(%s), %s);", indent, objCode, idxCode, finalVal))
			case *ast.DictType:
				keyCode := g.boxIfPrimitive(mod, idxExpr.Index, idxCode, localTypes)
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s_ow_dict_set(%s, %s, %s);", indent, objCode, keyCode, finalVal))
			default:
				rawLHS := g.emitRawIndexAccess(mod, idxExpr, localTypes)
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s%s = %s;", indent, rawLHS, finalVal))
			}
		} else {
			targetT := g.inferExprType(mod, s.Target, localTypes)
			valCode := g.emitExprExpected(mod, s.Value, targetT, localTypes)
			if s.Op == token.ASSIGN {
				if _, isArr := targetT.(*ast.ArrayType); isArr {
					if al, ok := s.Value.(*ast.ArrayLit); ok && len(al.Elems) == 0 {
						valCode = "[NSMutableArray array]"
					} else {
						valCode = fmt.Sprintf("[(%s) mutableCopy]", valCode)
					}
				} else if _, isDict := targetT.(*ast.DictType); isDict {
					if dl, ok := s.Value.(*ast.DictLit); ok && len(dl.Entries) == 0 {
						valCode = "[NSMutableDictionary dictionary]"
					} else {
						valCode = fmt.Sprintf("[(%s) mutableCopy]", valCode)
					}
				}
			}
			targetCode := g.emitExpr(mod, s.Target, localTypes)
			g.flushTryHoists(w, s.Pos, indent)
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s%s %s %s;", indent, targetCode, s.Op.String(), valCode))
		}

	case *ast.ExprStmt:
		if tryExpr, isTry := s.Expr.(*ast.TryExpr); isTry {
			tmpName := fmt.Sprintf("_ow_try_%d", g.deferCounter)
			g.deferCounter++
			initCode := g.emitExpr(mod, tryExpr.Expr, localTypes)
			g.flushTryHoists(w, s.Pos, indent)
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s__auto_type %s = %s;", indent, tmpName, initCode))
			zeroVal := "nil"
			if retTT, ok := g.curRetType.(*ast.TupleType); ok && len(retTT.Elems) == 2 {
				zeroVal = g.zeroValueExpr(mod, retTT.Elems[0])
			}
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sif (%s._1 != nil) { return (%s){ ._0 = %s, ._1 = %s._1 }; }", indent, tmpName, g.curRetCType, zeroVal, tmpName))
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s(void)(%s._0);", indent, tmpName))
			return
		}
		exprCode := g.emitExpr(mod, s.Expr, localTypes)
		g.flushTryHoists(w, s.Pos, indent)
		w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s%s;", indent, exprCode))

	case *ast.ReturnStmt:
		if s.Value != nil {
			if tryExpr, isTry := s.Value.(*ast.TryExpr); isTry {
				tmpName := fmt.Sprintf("_ow_try_%d", g.deferCounter)
				g.deferCounter++
				initCode := g.emitExpr(mod, tryExpr.Expr, localTypes)
				g.flushTryHoists(w, s.Pos, indent)
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s__auto_type %s = %s;", indent, tmpName, initCode))
				zeroVal := "nil"
				var retFirst ast.TypeExpr
				if retTT, ok := g.curRetType.(*ast.TupleType); ok && len(retTT.Elems) == 2 {
					retFirst = retTT.Elems[0]
					zeroVal = g.zeroValueExpr(mod, retFirst)
				}
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sif (%s._1 != nil) { return (%s){ ._0 = %s, ._1 = %s._1 }; }", indent, tmpName, g.curRetCType, zeroVal, tmpName))
				valExpr := fmt.Sprintf("%s._0", tmpName)
				if tryTupleT, ok := g.inferExprType(mod, tryExpr.Expr, localTypes).(*ast.TupleType); ok && len(tryTupleT.Elems) == 2 {
					if srcOpt, isSrcOpt := tryTupleT.Elems[0].(*ast.OptionalType); isSrcOpt && g.isTaggedOptional(mod, srcOpt.Inner) {
						if retOpt, isRetOpt := retFirst.(*ast.OptionalType); !isRetOpt || !g.isTaggedOptional(mod, retOpt.Inner) {
							valExpr = fmt.Sprintf("%s._0.value", tmpName)
						}
					}
				}
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sreturn (%s){ ._0 = %s, ._1 = nil };", indent, g.curRetCType, valExpr))
				return
			}
			if tup, ok := s.Value.(*ast.TupleExpr); ok && g.curRetCType != "" {
				tupCode := g.emitExprExpected(mod, tup, g.curRetType, localTypes)
				g.flushTryHoists(w, s.Pos, indent)
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sreturn (%s)%s;", indent, g.curRetCType, tupCode))
			} else {
				retCode := g.emitExprExpected(mod, s.Value, g.curRetType, localTypes)
				g.flushTryHoists(w, s.Pos, indent)
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sreturn %s;", indent, retCode))
			}
		} else {
			if g.inCMain {
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, indent+"return 0;")
			} else {
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, indent+"return;")
			}
		}

	case *ast.BreakStmt:
		w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, indent+"break;")

	case *ast.ContinueStmt:
		w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, indent+"continue;")

	case *ast.IfStmt:
		if s.IfLetName != "" {
			tmp := SafeLocalIdent(s.IfLetName)
			exprT := g.inferExprType(mod, s.IfLetExpr, localTypes)
			thenTypes := cloneLocalTypes(localTypes)
			if opt, ok := exprT.(*ast.OptionalType); ok && g.isTaggedOptional(mod, opt.Inner) {
				optVar := fmt.Sprintf("_ow_opt_%d", g.deferCounter)
				g.deferCounter++
				thenTypes[s.IfLetName] = opt.Inner
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s{ __auto_type %s = %s; if (%s.has_value) { %s = %s.value;", indent, optVar, g.emitExpr(mod, s.IfLetExpr, localTypes), optVar, g.cDecl(mod, opt.Inner, tmp), optVar))
				g.emitBlockStmts(w, mod, s.Then, indent+"    ", thenTypes)
				if s.Else != nil {
					w.writeln(indent + "} else {")
					if eb, ok := s.Else.(*ast.BlockStmt); ok {
						g.emitBlockStmts(w, mod, eb, indent+"    ", localTypes)
					} else {
						g.emitStmt(w, mod, s.Else, indent+"    ", localTypes)
					}
				}
				w.writeln(indent + "} }")
			} else {
				if opt, ok := exprT.(*ast.OptionalType); ok {
					thenTypes[s.IfLetName] = opt.Inner
				}
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s{ __auto_type %s = %s; if (%s != nil) {", indent, tmp, g.emitExpr(mod, s.IfLetExpr, localTypes), tmp))
				g.emitBlockStmts(w, mod, s.Then, indent+"    ", thenTypes)
				if s.Else != nil {
					w.writeln(indent + "} else {")
					if eb, ok := s.Else.(*ast.BlockStmt); ok {
						g.emitBlockStmts(w, mod, eb, indent+"    ", localTypes)
					} else {
						g.emitStmt(w, mod, s.Else, indent+"    ", localTypes)
					}
				}
				w.writeln(indent + "} }")
			}
		} else if s.AvailableVersion != "" {
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sif (@available(macOS %s, *)) {", indent, s.AvailableVersion))
			g.emitBlockStmts(w, mod, s.Then, indent+"    ", localTypes)
			if s.Else != nil {
				w.writeln(indent + "} else {")
				if eb, ok := s.Else.(*ast.BlockStmt); ok {
					g.emitBlockStmts(w, mod, eb, indent+"    ", localTypes)
				} else {
					g.emitStmt(w, mod, s.Else, indent+"    ", localTypes)
				}
			}
			w.writeln(indent + "}")
		} else {
			condCode := stripOuterParens(g.emitExpr(mod, s.Cond, localTypes))
			g.flushTryHoists(w, s.Pos, indent)
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sif (%s) {", indent, condCode))
			thenTypes := cloneLocalTypes(localTypes)
			savedNarrow := cloneStringMap(g.narrowedValOpts)
			if name, ok := codegenNarrowedNilIdent(s.Cond); ok {
				if opt, isOpt := localTypes[name].(*ast.OptionalType); isOpt && g.isTaggedOptional(mod, opt.Inner) {
					alias := fmt.Sprintf("_ow_nv_%d", g.deferCounter)
					g.deferCounter++
					w.writeln(fmt.Sprintf("%s    %s = %s.value;", indent, g.cDecl(mod, opt.Inner, alias), SafeLocalIdent(name)))
					thenTypes[name] = opt.Inner
					if g.narrowedValOpts == nil {
						g.narrowedValOpts = make(map[string]string)
					}
					g.narrowedValOpts[name] = alias
				}
			}
			g.emitBlockStmts(w, mod, s.Then, indent+"    ", thenTypes)
			g.narrowedValOpts = savedNarrow
			if s.Else != nil {
				w.writeln(indent + "} else {")
				if eb, ok := s.Else.(*ast.BlockStmt); ok {
					g.emitBlockStmts(w, mod, eb, indent+"    ", localTypes)
				} else {
					g.emitStmt(w, mod, s.Else, indent+"    ", localTypes)
				}
			}
			w.writeln(indent + "}")
		}

	case *ast.GuardStmt:
		if s.GuardLetName != "" {
			tmp := SafeLocalIdent(s.GuardLetName)
			exprT := g.inferExprType(mod, s.GuardLetExpr, localTypes)
			if opt, ok := exprT.(*ast.OptionalType); ok && g.isTaggedOptional(mod, opt.Inner) {
				optVar := fmt.Sprintf("_ow_opt_%d", g.deferCounter)
				g.deferCounter++
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s__auto_type %s = %s;", indent, optVar, g.emitExpr(mod, s.GuardLetExpr, localTypes)))
				w.writeln(fmt.Sprintf("%sif (!%s.has_value) {", indent, optVar))
				g.emitBlockStmts(w, mod, s.Else, indent+"    ", cloneLocalTypes(localTypes))
				w.writeln(indent + "}")
				localTypes[s.GuardLetName] = opt.Inner
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s%s = %s.value;", indent, g.cDecl(mod, opt.Inner, tmp), optVar))
			} else {
				var unwrappedType ast.TypeExpr
				if opt, ok := exprT.(*ast.OptionalType); ok {
					unwrappedType = opt.Inner
				} else {
					unwrappedType = exprT
				}
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s__auto_type %s = %s;", indent, tmp, g.emitExpr(mod, s.GuardLetExpr, localTypes)))
				w.writeln(fmt.Sprintf("%sif (%s == nil) {", indent, tmp))
				g.emitBlockStmts(w, mod, s.Else, indent+"    ", cloneLocalTypes(localTypes))
				w.writeln(indent + "}")
				localTypes[s.GuardLetName] = unwrappedType
			}
		} else {
			condCode := g.emitExpr(mod, s.Cond, localTypes)
			g.flushTryHoists(w, s.Pos, indent)
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sif (!(%s)) {", indent, condCode))
			g.emitBlockStmts(w, mod, s.Else, indent+"    ", cloneLocalTypes(localTypes))
			w.writeln(indent + "}")
			if name, ok := codegenNarrowedNilIdent(s.Cond); ok {
				if opt, isOpt := localTypes[name].(*ast.OptionalType); isOpt && g.isTaggedOptional(mod, opt.Inner) {
					alias := fmt.Sprintf("_ow_nv_%d", g.deferCounter)
					g.deferCounter++
					w.writeln(fmt.Sprintf("%s%s = %s.value;", indent, g.cDecl(mod, opt.Inner, alias), SafeLocalIdent(name)))
					localTypes[name] = opt.Inner
					if g.narrowedValOpts == nil {
						g.narrowedValOpts = make(map[string]string)
					}
					g.narrowedValOpts[name] = alias
				}
			}
		}

	case *ast.ForStmt:
		if bin, ok := s.Iter.(*ast.BinaryExpr); ok && (bin.Op == token.RANGE_HALF || bin.Op == token.RANGE_FULL) {
			cmp := "<"
			if bin.Op == token.RANGE_FULL {
				cmp = "<="
			}
			v := SafeLocalIdent(s.VarName)
			loopTypes := cloneLocalTypes(localTypes)
			loopTypes[s.VarName] = &ast.NamedType{Name: "isize"}
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sfor (NSInteger %s = %s; %s %s %s; %s++) {",
				indent, v, g.emitExpr(mod, bin.Left, localTypes), v, cmp, g.emitExpr(mod, bin.Right, localTypes), v))
			g.emitBlockStmts(w, mod, s.Body, indent+"    ", loopTypes)
			w.writeln(indent + "}")
		} else {
			v := SafeLocalIdent(s.VarName)
			loopTypes := cloneLocalTypes(localTypes)
			iterType := g.inferExprType(mod, s.Iter, localTypes)
			if arrT, ok := iterType.(*ast.ArrayType); ok {
				loopTypes[s.VarName] = arrT.Elem
				if unbox, isPrim := isBoxablePrimitive(arrT.Elem); isPrim {
					rawVar := "_ow_it_" + v
					w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sfor (NSNumber *%s in %s) {", indent, rawVar, g.emitExpr(mod, s.Iter, localTypes)))
					w.writeln(fmt.Sprintf("%s    %s = [%s %s];", indent, g.cDecl(mod, arrT.Elem, v), rawVar, unbox))
					g.emitBlockStmts(w, mod, s.Body, indent+"    ", loopTypes)
					w.writeln(indent + "}")
					return
				}
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sfor (%s in %s) {", indent, g.cDecl(mod, arrT.Elem, v), g.emitExpr(mod, s.Iter, localTypes)))
				g.emitBlockStmts(w, mod, s.Body, indent+"    ", loopTypes)
				w.writeln(indent + "}")
				return
			}
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sfor (id %s in %s) {", indent, v, g.emitExpr(mod, s.Iter, localTypes)))
			g.emitBlockStmts(w, mod, s.Body, indent+"    ", loopTypes)
			w.writeln(indent + "}")
		}

	case *ast.WhileStmt:
		w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%swhile (%s) {", indent, stripOuterParens(g.emitExpr(mod, s.Cond, localTypes))))
		g.emitBlockStmts(w, mod, s.Body, indent+"    ", localTypes)
		w.writeln(indent + "}")

	case *ast.SwitchStmt:
		g.emitSwitchStmt(w, mod, s, indent, localTypes)

	case *ast.DeferStmt:
		id := g.deferCounter
		g.deferCounter++
		w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s__attribute__((cleanup(_ow_defer_run))) void (^_ow_defer_%d)(void) = ^{", indent, id))
		g.emitBlockStmts(w, mod, s.Body, indent+"    ", localTypes)
		w.writeln(indent + "};")

	case *ast.RawObjCStmt:
		g.emitRawObjC(w, s, indent)

	case *ast.BlockStmt:
		w.writeln(indent + "{")
		g.emitBlockStmts(w, mod, s, indent+"    ", localTypes)
		w.writeln(indent + "}")
	}
}

func (g *Generator) emitSwitchStmt(w *lineWriter, mod *analyzer.ModuleInfo, s *ast.SwitchStmt, indent string, localTypes map[string]ast.TypeExpr) {
	valType := g.inferExprType(mod, s.Value, localTypes)
	isStringSwitch := false
	if nt, ok := valType.(*ast.NamedType); ok && (nt.Name == "String" || nt.Name == "NSString") {
		isStringSwitch = true
	}
	if !isStringSwitch {
		for _, sc := range s.Cases {
			for _, p := range sc.Patterns {
				if _, ok := p.(*ast.StringLit); ok {
					isStringSwitch = true
					break
				}
				if _, ok := p.(*ast.InterpStringExpr); ok {
					isStringSwitch = true
					break
				}
			}
		}
	}

	if isStringSwitch {
		tmpName := fmt.Sprintf("_ow_sw_%d", g.deferCounter)
		g.deferCounter++
		w.writeln(indent + "{")
		w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s    NSString * %s = %s;", indent, tmpName, g.emitExpr(mod, s.Value, localTypes)))
		firstBranch := true
		var defaultCase *ast.SwitchCase
		for i := range s.Cases {
			sc := &s.Cases[i]
			if sc.IsDefault {
				defaultCase = sc
				continue
			}
			var conds []string
			for _, p := range sc.Patterns {
				conds = append(conds, fmt.Sprintf("_ow_str_eq(%s, %s)", tmpName, g.emitExpr(mod, p, localTypes)))
			}
			kw := "else if"
			if firstBranch {
				kw = "if"
				firstBranch = false
			}
			w.writelnMapped(sc.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s    %s (%s) {", indent, kw, strings.Join(conds, " || ")))
			caseTypes := cloneLocalTypes(localTypes)
			for _, st := range sc.Body {
				g.emitStmt(w, mod, st, indent+"        ", caseTypes)
			}
			w.writeln(indent + "    }")
		}
		if defaultCase != nil {
			if firstBranch {
				w.writeln(indent + "    {")
			} else {
				w.writelnMapped(defaultCase.Pos, diagnostic.OriginInternalBug, indent+"    else {")
			}
			caseTypes := cloneLocalTypes(localTypes)
			for _, st := range defaultCase.Body {
				g.emitStmt(w, mod, st, indent+"        ", caseTypes)
			}
			w.writeln(indent + "    }")
		}
		w.writeln(indent + "}")
		return
	}

	// Tagged union (associated-value enum) switch
	if enumMod, enumDecl, isTagged := g.resolveTaggedEnumType(mod, valType); isTagged {
		tmpName := fmt.Sprintf("_ow_sw_%d", g.deferCounter)
		g.deferCounter++
		mangled := MangleSymbol(enumMod.Name, enumDecl.Name)
		tagPrefix := mangled + "_Tag_"
		w.writeln(indent + "{")
		w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s    __auto_type %s = %s;", indent, tmpName, g.emitExpr(mod, s.Value, localTypes)))
		w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s    switch (%s.tag) {", indent, tmpName))
		for _, sc := range s.Cases {
			caseTypes := cloneLocalTypes(localTypes)
			var bindLines []string
			if sc.IsDefault {
				w.writelnMapped(sc.Pos, diagnostic.OriginInternalBug, indent+"        default: {")
			} else {
				for idx, p := range sc.Patterns {
					var caseName string
					switch pat := p.(type) {
					case *ast.EnumPatternExpr:
						caseName = pat.CaseName
						for _, ec := range enumDecl.Cases {
							if ec.Name == caseName {
								safeCase := SafeLocalIdent(caseName)
								for bi, bName := range pat.Bindings {
									if bName != "_" && bi < len(ec.Payload) {
										pt := ec.Payload[bi]
										caseTypes[bName] = g.qualifyTypeInModule(enumMod, enumMod.Name, pt)
										bindLines = append(bindLines, fmt.Sprintf("%s            %s = %s.data.%s._%d;", indent, g.cDecl(enumMod, pt, SafeLocalIdent(bName)), tmpName, safeCase, bi))
									}
								}
								break
							}
						}
					case *ast.EnumShorthandExpr:
						caseName = pat.Name
					case *ast.MemberExpr:
						caseName = pat.Member
					}
					tagSym := tagPrefix + caseName
					if idx == len(sc.Patterns)-1 {
						w.writelnMapped(sc.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s        case %s: {", indent, tagSym))
					} else {
						w.writelnMapped(sc.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s        case %s:", indent, tagSym))
					}
				}
			}
			for _, bl := range bindLines {
				w.writeln(bl)
			}
			for _, st := range sc.Body {
				g.emitStmt(w, mod, st, indent+"            ", caseTypes)
			}
			endsWithTerm := false
			if len(sc.Body) > 0 {
				switch sc.Body[len(sc.Body)-1].(type) {
				case *ast.ReturnStmt, *ast.BreakStmt, *ast.ContinueStmt:
					endsWithTerm = true
				}
			}
			if !endsWithTerm {
				w.writeln(indent + "            break;")
			}
			w.writeln(indent + "        }")
		}
		w.writeln(indent + "    }")
		w.writeln(indent + "}")
		return
	}

	// Native C switch for integers, enums, and booleans (no implicit fallthrough)
	w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sswitch (%s) {", indent, g.emitExpr(mod, s.Value, localTypes)))
	for _, sc := range s.Cases {
		if sc.IsDefault {
			w.writelnMapped(sc.Pos, diagnostic.OriginInternalBug, indent+"    default: {")
		} else {
			for idx, p := range sc.Patterns {
				patCode := g.emitExprExpected(mod, p, valType, localTypes)
				if idx == len(sc.Patterns)-1 {
					w.writelnMapped(sc.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s    case %s: {", indent, patCode))
				} else {
					w.writelnMapped(sc.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s    case %s:", indent, patCode))
				}
			}
		}
		caseTypes := cloneLocalTypes(localTypes)
		for _, st := range sc.Body {
			g.emitStmt(w, mod, st, indent+"        ", caseTypes)
		}
		endsWithTerm := false
		if len(sc.Body) > 0 {
			switch sc.Body[len(sc.Body)-1].(type) {
			case *ast.ReturnStmt, *ast.BreakStmt, *ast.ContinueStmt:
				endsWithTerm = true
			}
		}
		if !endsWithTerm {
			w.writeln(indent + "        break;")
		}
		w.writeln(indent + "    }")
	}
	w.writeln(indent + "}")
}

func (g *Generator) emitRawObjC(w *lineWriter, raw *ast.RawObjCStmt, indent string) {
	body := raw.Body
	for _, interp := range raw.Interpolations {
		body = strings.ReplaceAll(body, "${"+interp+"}", SafeLocalIdent(interp))
	}
	for _, line := range strings.Split(strings.Trim(body, "\r\n"), "\n") {
		w.writelnMapped(raw.Pos, diagnostic.OriginObjCRaw, indent+line)
	}
}

