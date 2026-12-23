package codegen

import (
	"fmt"

	"owift/internal/analyzer"
	"owift/internal/ast"
	"owift/internal/token"
)

func (g *Generator) isStringExpr(mod *analyzer.ModuleInfo, e ast.Expr, localTypes map[string]ast.TypeExpr) bool {
	t := g.inferExprType(mod, e, localTypes)
	if opt, ok := t.(*ast.OptionalType); ok {
		t = opt.Inner
	}
	nt, ok := t.(*ast.NamedType)
	return ok && nt.Name == "String"
}

func stringMethodReturnType(method string) ast.TypeExpr {
	switch method {
	case "length":
		return &ast.NamedType{Name: "usize"}
	case "isEmpty", "contains", "startsWith", "endsWith":
		return &ast.NamedType{Name: "bool"}
	case "indexOf", "charCodeAt":
		return &ast.NamedType{Name: "i64"}
	case "toInt":
		return &ast.OptionalType{Inner: &ast.NamedType{Name: "i64"}}
	case "toFloat":
		return &ast.OptionalType{Inner: &ast.NamedType{Name: "f64"}}
	case "replace", "remove", "slice", "substringFrom", "substringTo", "trim", "upper", "lower":
		return &ast.NamedType{Name: "String"}
	case "split":
		return &ast.ArrayType{Elem: &ast.NamedType{Name: "String"}}
	}
	return nil
}

func (g *Generator) emitStringMethodCall(mod *analyzer.ModuleInfo, obj ast.Expr, method string, args []ast.CallArg, localTypes map[string]ast.TypeExpr) (string, bool) {
	recv := g.emitExpr(mod, obj, localTypes)
	arg := func(i int) string {
		return g.emitExpr(mod, args[i].Value, localTypes)
	}
	switch method {
	case "length":
		if len(args) == 0 {
			return fmt.Sprintf("((NSUInteger)[%s length])", recv), true
		}
	case "isEmpty":
		if len(args) == 0 {
			return fmt.Sprintf("([%s length] == 0)", recv), true
		}
	case "contains":
		if len(args) == 1 {
			return fmt.Sprintf("_ow_str_contains(%s, %s)", recv, arg(0)), true
		}
	case "startsWith":
		if len(args) == 1 {
			return fmt.Sprintf("[%s hasPrefix:%s]", recv, arg(0)), true
		}
	case "endsWith":
		if len(args) == 1 {
			return fmt.Sprintf("[%s hasSuffix:%s]", recv, arg(0)), true
		}
	case "replace":
		if len(args) == 2 {
			return fmt.Sprintf("_ow_str_replace(%s, %s, %s)", recv, arg(0), arg(1)), true
		}
	case "remove":
		if len(args) == 1 {
			return fmt.Sprintf("_ow_str_replace(%s, %s, @\"\")", recv, arg(0)), true
		}
	case "slice":
		if len(args) == 2 {
			return fmt.Sprintf("_ow_str_slice(%s, (NSInteger)(%s), (NSInteger)(%s))", recv, arg(0), arg(1)), true
		}
	case "substringFrom":
		if len(args) == 1 {
			return fmt.Sprintf("_ow_str_sub_from(%s, (NSInteger)(%s))", recv, arg(0)), true
		}
	case "substringTo":
		if len(args) == 1 {
			return fmt.Sprintf("_ow_str_sub_to(%s, (NSInteger)(%s))", recv, arg(0)), true
		}
	case "charCodeAt":
		if len(args) == 1 {
			return fmt.Sprintf("_ow_str_char_code_at(%s, (NSInteger)(%s))", recv, arg(0)), true
		}
	case "trim":
		if len(args) == 0 {
			return fmt.Sprintf("[%s stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]]", recv), true
		}
	case "upper":
		if len(args) == 0 {
			return fmt.Sprintf("[%s uppercaseString]", recv), true
		}
	case "lower":
		if len(args) == 0 {
			return fmt.Sprintf("[%s lowercaseString]", recv), true
		}
	case "split":
		if len(args) == 1 {
			return fmt.Sprintf("_ow_str_split(%s, %s)", recv, arg(0)), true
		}
	case "indexOf":
		if len(args) == 1 {
			return fmt.Sprintf("_ow_str_index_of(%s, %s)", recv, arg(0)), true
		}
	case "toInt":
		if len(args) == 0 {
			return fmt.Sprintf("_ow_str_to_int(%s)", recv), true
		}
	case "toFloat":
		if len(args) == 0 {
			return fmt.Sprintf("_ow_str_to_float(%s)", recv), true
		}
	}
	return "", false
}


func isBoxablePrimitive(t ast.TypeExpr) (string, bool) {
	if opt, ok := t.(*ast.OptionalType); ok {
		t = opt.Inner
	}
	nt, ok := t.(*ast.NamedType)
	if !ok {
		return "", false
	}
	canon := nt.Name
	if c, ok := token.CanonicalSoftType(nt.Name); ok {
		canon = c
	}
	switch canon {
	case "i8", "i16", "i32":
		return "intValue", true
	case "ui8", "ui16", "ui32":
		return "unsignedIntValue", true
	case "i64":
		return "longLongValue", true
	case "ui64":
		return "unsignedLongLongValue", true
	case "isize":
		return "integerValue", true
	case "usize":
		return "unsignedIntegerValue", true
	case "f32":
		return "floatValue", true
	case "f64":
		return "doubleValue", true
	case "bool":
		return "boolValue", true
	default:
		return "", false
	}
}

func (g *Generator) boxIfPrimitive(mod *analyzer.ModuleInfo, expr ast.Expr, exprCode string, localTypes map[string]ast.TypeExpr) string {
	t := g.inferExprType(mod, expr, localTypes)
	if _, ok := isBoxablePrimitive(t); ok {
		return fmt.Sprintf("@(%s)", exprCode)
	}
	return exprCode
}

func (g *Generator) indexedElemType(mod *analyzer.ModuleInfo, idx *ast.IndexExpr, localTypes map[string]ast.TypeExpr) ast.TypeExpr {
	objT := g.inferExprType(mod, idx.Object, localTypes)
	switch ct := objT.(type) {
	case *ast.ArrayType:
		return ct.Elem
	case *ast.CSliceType:
		return ct.Elem
	case *ast.CArrayType:
		return ct.Elem
	case *ast.CPtrType:
		return ct.Elem
	case *ast.DictType:
		return ct.Value
	}
	return nil
}

func (g *Generator) emitRawIndexAccess(mod *analyzer.ModuleInfo, idx *ast.IndexExpr, localTypes map[string]ast.TypeExpr) string {
	objCode := g.emitExpr(mod, idx.Object, localTypes)
	idxCode := g.emitExpr(mod, idx.Index, localTypes)
	switch g.inferExprType(mod, idx.Object, localTypes).(type) {
	case *ast.ArrayType:
		return fmt.Sprintf("_ow_arr_get(%s, (NSInteger)(%s))", objCode, idxCode)
	case *ast.DictType:
		keyCode := g.boxIfPrimitive(mod, idx.Index, idxCode, localTypes)
		return fmt.Sprintf("_ow_dict_get(%s, %s)", objCode, keyCode)
	default:
		return fmt.Sprintf("%s[%s]", objCode, idxCode)
	}
}

func (g *Generator) unboxIfPrimitive(elemT ast.TypeExpr, rawExpr string) string {
	if elemT != nil {
		if unbox, isPrim := isBoxablePrimitive(elemT); isPrim {
			return fmt.Sprintf("[(%s) %s]", rawExpr, unbox)
		}
	}
	return rawExpr
}

func (g *Generator) emitCollectionMethodCall(mod *analyzer.ModuleInfo, obj ast.Expr, method string, args []ast.CallArg, localTypes map[string]ast.TypeExpr) (string, bool) {
	objT := g.inferExprType(mod, obj, localTypes)
	recv := g.emitExpr(mod, obj, localTypes)
	arg := func(i int) string {
		return g.emitExpr(mod, args[i].Value, localTypes)
	}

	switch ct := objT.(type) {
	case *ast.ArrayType:
		switch method {
		case "append":
			if len(args) == 1 {
				boxed := g.boxIfPrimitive(mod, args[0].Value, arg(0), localTypes)
				return fmt.Sprintf("({ id _ow_v = (%s); if (_ow_v != nil) [%s addObject:_ow_v]; })", boxed, recv), true
			}
		case "isEmpty":
			if len(args) == 0 {
				return fmt.Sprintf("([%s count] == 0)", recv), true
			}
		case "contains":
			if len(args) == 1 {
				boxed := g.boxIfPrimitive(mod, args[0].Value, arg(0), localTypes)
				return fmt.Sprintf("({ id _ow_v = (%s); _ow_v != nil && [%s containsObject:_ow_v]; })", boxed, recv), true
			}
		case "first":
			if len(args) == 0 {
				raw := fmt.Sprintf("_ow_arr_get(%s, 0)", recv)
				return g.unboxIfPrimitive(ct.Elem, raw), true
			}
		case "last":
			if len(args) == 0 {
				raw := fmt.Sprintf("[%s lastObject]", recv)
				return g.unboxIfPrimitive(ct.Elem, raw), true
			}
		case "pop":
			if len(args) == 0 {
				raw := fmt.Sprintf("_ow_arr_pop(%s)", recv)
				return g.unboxIfPrimitive(ct.Elem, raw), true
			}
		case "removeAt":
			if len(args) == 1 {
				return fmt.Sprintf("_ow_arr_remove_at(%s, (NSInteger)(%s))", recv, arg(0)), true
			}
		case "insert":
			if len(args) == 2 {
				boxed := g.boxIfPrimitive(mod, args[1].Value, arg(1), localTypes)
				return fmt.Sprintf("_ow_arr_insert(%s, (NSInteger)(%s), %s)", recv, arg(0), boxed), true
			}
		case "clear":
			if len(args) == 0 {
				return fmt.Sprintf("[%s removeAllObjects]", recv), true
			}
		case "join":
			if len(args) == 1 {
				return fmt.Sprintf("[%s componentsJoinedByString:(%s ?: @\"\")]", recv, arg(0)), true
			}
		case "map":
			if len(args) == 1 {
				id := g.deferCounter
				g.deferCounter++
				elemArg := g.unboxIfPrimitive(ct.Elem, fmt.Sprintf("_ow_el_%d", id))
				callCode := fmt.Sprintf("_ow_fn_%d(%s)", id, elemArg)
				var resT ast.TypeExpr
				if fnT, ok := g.inferExprType(mod, args[0].Value, localTypes).(*ast.FuncType); ok {
					resT = fnT.Return
				} else if cl, ok := args[0].Value.(*ast.ClosureExpr); ok {
					resT = cl.ReturnType
				}
				if _, isPrim := isBoxablePrimitive(resT); isPrim {
					callCode = fmt.Sprintf("@(%s)", callCode)
				}
				return fmt.Sprintf("({ NSArray *_ow_src_%d = %s; NSMutableArray *_ow_out_%d = [NSMutableArray array]; __auto_type _ow_fn_%d = %s; for (id _ow_el_%d in _ow_src_%d) { id _ow_mv_%d = %s; if (_ow_mv_%d) [_ow_out_%d addObject:_ow_mv_%d]; } _ow_out_%d; })",
					id, recv, id, id, arg(0), id, id, id, callCode, id, id, id, id), true
			}
		case "filter":
			if len(args) == 1 {
				id := g.deferCounter
				g.deferCounter++
				elemArg := g.unboxIfPrimitive(ct.Elem, fmt.Sprintf("_ow_el_%d", id))
				return fmt.Sprintf("({ NSArray *_ow_src_%d = %s; NSMutableArray *_ow_out_%d = [NSMutableArray array]; __auto_type _ow_fn_%d = %s; for (id _ow_el_%d in _ow_src_%d) { if (_ow_fn_%d(%s)) [_ow_out_%d addObject:_ow_el_%d]; } _ow_out_%d; })",
					id, recv, id, id, arg(0), id, id, id, elemArg, id, id, id), true
			}
		case "reduce":
			if len(args) == 2 {
				id := g.deferCounter
				g.deferCounter++
				accCT := g.cType(mod, g.inferExprType(mod, args[0].Value, localTypes))
				if accCT == "" || accCT == "void" {
					accCT = "__auto_type"
				}
				elemArg := g.unboxIfPrimitive(ct.Elem, fmt.Sprintf("_ow_el_%d", id))
				return fmt.Sprintf("({ NSArray *_ow_src_%d = %s; %s _ow_acc_%d = %s; __auto_type _ow_fn_%d = %s; for (id _ow_el_%d in _ow_src_%d) { _ow_acc_%d = _ow_fn_%d(_ow_acc_%d, %s); } _ow_acc_%d; })",
					id, recv, accCT, id, arg(0), id, arg(1), id, id, id, id, id, elemArg, id), true
			}
		}
	case *ast.DictType:
		switch method {
		case "isEmpty":
			if len(args) == 0 {
				return fmt.Sprintf("([%s count] == 0)", recv), true
			}
		case "has":
			if len(args) == 1 {
				keyCode := g.boxIfPrimitive(mod, args[0].Value, arg(0), localTypes)
				return fmt.Sprintf("_ow_dict_has(%s, %s)", recv, keyCode), true
			}
		case "remove":
			if len(args) == 1 {
				keyCode := g.boxIfPrimitive(mod, args[0].Value, arg(0), localTypes)
				return fmt.Sprintf("_ow_dict_remove(%s, %s)", recv, keyCode), true
			}
		case "keys":
			if len(args) == 0 {
				return fmt.Sprintf("[%s allKeys]", recv), true
			}
		case "values":
			if len(args) == 0 {
				return fmt.Sprintf("[%s allValues]", recv), true
			}
		case "clear":
			if len(args) == 0 {
				return fmt.Sprintf("[%s removeAllObjects]", recv), true
			}
		case "mapValues":
			if len(args) == 1 {
				id := g.deferCounter
				g.deferCounter++
				valArg := g.unboxIfPrimitive(ct.Value, fmt.Sprintf("[%s objectForKey:_ow_k_%d]", fmt.Sprintf("_ow_src_%d", id), id))
				callCode := fmt.Sprintf("_ow_fn_%d(%s)", id, valArg)
				var resT ast.TypeExpr
				if fnT, ok := g.inferExprType(mod, args[0].Value, localTypes).(*ast.FuncType); ok {
					resT = fnT.Return
				} else if cl, ok := args[0].Value.(*ast.ClosureExpr); ok {
					resT = cl.ReturnType
				}
				if _, isPrim := isBoxablePrimitive(resT); isPrim {
					callCode = fmt.Sprintf("@(%s)", callCode)
				}
				return fmt.Sprintf("({ NSDictionary *_ow_src_%d = %s; NSMutableDictionary *_ow_out_%d = [NSMutableDictionary dictionary]; __auto_type _ow_fn_%d = %s; for (id _ow_k_%d in _ow_src_%d) { id _ow_mv_%d = %s; if (_ow_mv_%d) _ow_out_%d[_ow_k_%d] = _ow_mv_%d; } _ow_out_%d; })",
					id, recv, id, id, arg(0), id, id, id, callCode, id, id, id, id, id), true
			}
		case "filter":
			if len(args) == 1 {
				id := g.deferCounter
				g.deferCounter++
				keyArg := g.unboxIfPrimitive(ct.Key, fmt.Sprintf("_ow_k_%d", id))
				valArg := g.unboxIfPrimitive(ct.Value, fmt.Sprintf("[_ow_src_%d objectForKey:_ow_k_%d]", id, id))
				return fmt.Sprintf("({ NSDictionary *_ow_src_%d = %s; NSMutableDictionary *_ow_out_%d = [NSMutableDictionary dictionary]; __auto_type _ow_fn_%d = %s; for (id _ow_k_%d in _ow_src_%d) { if (_ow_fn_%d(%s, %s)) _ow_out_%d[_ow_k_%d] = [_ow_src_%d objectForKey:_ow_k_%d]; } _ow_out_%d; })",
					id, recv, id, id, arg(0), id, id, id, keyArg, valArg, id, id, id, id, id), true
			}
		}
	case *ast.NamedType:
		if ct.Name == "Set" {
			switch method {
			case "isEmpty":
				if len(args) == 0 {
					return fmt.Sprintf("([%s count] == 0)", recv), true
				}
			case "contains":
				if len(args) == 1 {
					boxed := g.boxIfPrimitive(mod, args[0].Value, arg(0), localTypes)
					return fmt.Sprintf("({ id _ow_v = (%s); _ow_v != nil && [%s containsObject:_ow_v]; })", boxed, recv), true
				}
			case "insert":
				if len(args) == 1 {
					boxed := g.boxIfPrimitive(mod, args[0].Value, arg(0), localTypes)
					return fmt.Sprintf("({ id _ow_v = (%s); if (_ow_v != nil) [%s addObject:_ow_v]; })", boxed, recv), true
				}
			case "remove":
				if len(args) == 1 {
					boxed := g.boxIfPrimitive(mod, args[0].Value, arg(0), localTypes)
					return fmt.Sprintf("({ id _ow_v = (%s); if (_ow_v != nil) [%s removeObject:_ow_v]; })", boxed, recv), true
				}
			case "clear":
				if len(args) == 0 {
					return fmt.Sprintf("[%s removeAllObjects]", recv), true
				}
			}
		}
	case *ast.CArrayType:
		if method == "asCStr" && len(args) == 0 {
			return fmt.Sprintf("((const char *)(%s).data)", recv), true
		}
	}
	return "", false
}

