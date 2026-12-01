package codegen

import (
	"bytes"
	"fmt"
	"strings"

	"owift/pkg/ast"
	"owift/pkg/token"
)

type valueType string

const (
	typeVoid         valueType = "Void"
	typeInt          valueType = "Int"
	typeDouble       valueType = "Double"
	typeBool         valueType = "Bool"
	typeString       valueType = "String"
	typeID           valueType = "id"
	typeArray        valueType = "NSArray"
	typeMutableArray valueType = "NSMutableArray"
	typeSEL          valueType = "SEL"
	typeNSRect       valueType = "NSRect"
	typeNSPoint      valueType = "NSPoint"
	typeNSSize       valueType = "NSSize"
	typeNSRange      valueType = "NSRange"
)

type varInfo struct {
	typ       valueType
	elemType  valueType
	isMutable bool
}

var knownCFunctions = map[string]valueType{
	"NSLog":             typeVoid,
	"NSApplicationMain": typeInt,
	"NSMakeRect":        typeNSRect,
	"CGRectMake":        typeNSRect,
	"NSMakePoint":       typeNSPoint,
	"CGPointMake":       typeNSPoint,
	"NSMakeSize":        typeNSSize,
	"CGSizeMake":        typeNSSize,
	"NSMakeRange":       typeNSRange,
	"NSStringFromRect":  typeString,
	"NSStringFromPoint": typeString,
	"NSStringFromSize":  typeString,
	"NSStringFromClass": typeString,
}

type funcInfo struct {
	returnType valueType
}

type classInfo struct {
	decl    *ast.ClassDeclStmt
	props   map[string]valueType
	methods map[string]*ast.FuncDeclStmt
}

// UnitOutput holds the separated Objective-C header (.h) and implementation (.m)
// generated for a single .ow source unit.
type UnitOutput struct {
	Header string
	Impl   string
}

// Generator translates an owift AST into ARC-compliant Objective-C (.h / .m) source code.
type Generator struct {
	scopes          []map[string]varInfo
	funcs           map[string]funcInfo
	classes         map[string]*classInfo
	importHeaderMap map[string]string
	needStrConcat   bool
	needFromCStr    bool
	needPrint       bool
}

// New creates a new Objective-C code Generator.
func New() *Generator {
	return &Generator{
		scopes:          []map[string]varInfo{},
		funcs:           make(map[string]funcInfo),
		classes:         make(map[string]*classInfo),
		importHeaderMap: make(map[string]string),
	}
}

// SetImportHeaderMap configures the mapping from raw `import "..."` strings to
// generated `.h` filenames in the build directory.
func (g *Generator) SetImportHeaderMap(m map[string]string) {
	if m == nil {
		g.importHeaderMap = make(map[string]string)
		return
	}
	g.importHeaderMap = m
}

// RegisterExternalProgram registers exported classes and functions from an imported
// .ow unit so type inference and method dispatch work across unit boundaries.
func (g *Generator) RegisterExternalProgram(prog *ast.Program) {
	for _, stmt := range prog.Statements {
		switch s := stmt.(type) {
		case *ast.ClassDeclStmt:
			ci := &classInfo{
				decl:    s,
				props:   make(map[string]valueType),
				methods: make(map[string]*ast.FuncDeclStmt),
			}
			for _, prop := range s.Properties {
				ci.props[prop.Name] = g.resolvePropertyType(prop)
			}
			for _, m := range s.Methods {
				ci.methods[m.Name] = m
			}
			g.classes[s.Name] = ci

		case *ast.FuncDeclStmt:
			retType := typeVoid
			if s.ReturnType != "" {
				retType = mapExplicitType(s.ReturnType)
			}
			g.funcs[s.Name] = funcInfo{returnType: retType}
		}
	}
}

func (g *Generator) pushScope() {
	g.scopes = append(g.scopes, make(map[string]varInfo))
}

func (g *Generator) popScope() {
	if len(g.scopes) > 0 {
		g.scopes = g.scopes[:len(g.scopes)-1]
	}
}

func (g *Generator) defineVar(name string, info varInfo) {
	if len(g.scopes) == 0 {
		g.pushScope()
	}
	g.scopes[len(g.scopes)-1][name] = info
}

func (g *Generator) lookupVar(name string) (varInfo, bool) {
	for i := len(g.scopes) - 1; i >= 0; i-- {
		if info, ok := g.scopes[i][name]; ok {
			return info, true
		}
	}
	return varInfo{}, false
}

// Generate converts an entry-point prog into a single Objective-C .m source string.
func (g *Generator) Generate(prog *ast.Program) (string, error) {
	unit, err := g.GenerateUnit(prog, "", true)
	if err != nil {
		return "", err
	}
	return unit.Impl, nil
}

// GenerateUnit converts prog into separated Objective-C header (.h) and implementation (.m)
// files. When isEntry is false (an imported library unit), public declarations are placed
// in Header and non-static implementations (without main()) are placed in Impl.
func (g *Generator) GenerateUnit(prog *ast.Program, headerName string, isEntry bool) (UnitOutput, error) {
	var imports []*ast.ImportStmt
	var objcTopBlocks []*ast.ObjCTopBlockStmt
	var enumDecls []*ast.EnumDeclStmt
	var classDecls []*ast.ClassDeclStmt
	var funcDecls []*ast.FuncDeclStmt
	var mainStmts []ast.Statement

	// Pass 1a: Collect imports, top-level @objc_top blocks, enums, classes, and functions.
	for _, stmt := range prog.Statements {
		switch s := stmt.(type) {
		case *ast.ImportStmt:
			imports = append(imports, s)

		case *ast.ObjCTopBlockStmt:
			objcTopBlocks = append(objcTopBlocks, s)

		case *ast.EnumDeclStmt:
			enumDecls = append(enumDecls, s)

		case *ast.ClassDeclStmt:
			ci := &classInfo{
				decl:    s,
				props:   make(map[string]valueType),
				methods: make(map[string]*ast.FuncDeclStmt),
			}
			for _, prop := range s.Properties {
				ci.props[prop.Name] = g.resolvePropertyType(prop)
			}
			for _, m := range s.Methods {
				ci.methods[m.Name] = m
			}
			g.classes[s.Name] = ci
			classDecls = append(classDecls, s)

		case *ast.FuncDeclStmt:
			retType := typeVoid
			if s.ReturnType != "" {
				retType = mapExplicitType(s.ReturnType)
			}
			g.funcs[s.Name] = funcInfo{returnType: retType}
			funcDecls = append(funcDecls, s)

		default:
			mainStmts = append(mainStmts, stmt)
		}
	}

	var enumBuf bytes.Buffer
	var ifaceBuf bytes.Buffer
	var implBuf bytes.Buffer
	var protoBuf bytes.Buffer
	var funcBuf bytes.Buffer
	var mainBuf bytes.Buffer

	for _, en := range enumDecls {
		g.emitEnumDecl(&enumBuf, en)
	}

	// Pass 1b: Emit @class forward declarations and @interface blocks.
	if len(classDecls) > 0 {
		classNames := make([]string, len(classDecls))
		for i, cls := range classDecls {
			classNames[i] = SafeIdent(cls.Name)
		}
		ifaceBuf.WriteString(fmt.Sprintf("@class %s;\n\n", strings.Join(classNames, ", ")))

		for _, cls := range classDecls {
			g.emitClassInterface(&ifaceBuf, cls)
		}
	}

	// Pass 2a: Emit @implementation blocks for all classes.
	for _, cls := range classDecls {
		if err := g.emitClassImplementation(&implBuf, cls); err != nil {
			return UnitOutput{}, err
		}
	}

	// Pass 2b: Emit prototypes and implementations for all top-level functions.
	funcPrefix := "static "
	if !isEntry {
		funcPrefix = ""
	}
	for _, fn := range funcDecls {
		sig := g.formatFuncSignature(fn)
		protoBuf.WriteString(fmt.Sprintf("%s%s;\n", funcPrefix, sig))

		if err := g.emitFuncImplWithPrefix(&funcBuf, fn, funcPrefix); err != nil {
			return UnitOutput{}, err
		}
	}

	// Pass 2c: Emit top-level statements inside main()'s @autoreleasepool block (entry unit only).
	if isEntry {
		g.pushScope()
		for _, stmt := range mainStmts {
			if err := g.emitStatement(&mainBuf, stmt, "        "); err != nil {
				return UnitOutput{}, err
			}
		}
		g.popScope()
	}

	var importBuf bytes.Buffer
	importBuf.WriteString("#import <Cocoa/Cocoa.h>\n")
	seenImport := map[string]bool{"framework:Cocoa": true}
	for _, imp := range imports {
		key := "framework:" + imp.Name
		if imp.IsSystemHeader {
			key = "sys:" + imp.Name
		} else if imp.IsHeader {
			key = "hdr:" + imp.Name
		} else if imp.IsFile {
			key = "file:" + imp.Name
		}
		if seenImport[key] {
			continue
		}
		seenImport[key] = true

		if imp.IsSystemHeader {
			importBuf.WriteString(fmt.Sprintf("#import <%s>\n", imp.Name))
		} else if imp.IsHeader {
			header := imp.Name
			if mapped, ok := g.importHeaderMap[imp.Name]; ok {
				header = mapped
			}
			importBuf.WriteString(fmt.Sprintf("#import \"%s\"\n", escapeCString(header)))
		} else if imp.IsFile {
			header := strings.TrimSuffix(imp.Name, ".ow") + ".h"
			if mapped, ok := g.importHeaderMap[imp.Name]; ok {
				header = mapped
			}
			importBuf.WriteString(fmt.Sprintf("#import \"%s\"\n", escapeCString(header)))
		} else {
			importBuf.WriteString(fmt.Sprintf("#import <%s/%s.h>\n", imp.Name, imp.Name))
		}
	}
	importBuf.WriteString("\n")

	var objcTopBuf bytes.Buffer
	for _, tb := range objcTopBlocks {
		g.emitLineDirective(&objcTopBuf, tb.Pos())
		objcTopBuf.WriteString(tb.Code)
		if !strings.HasSuffix(tb.Code, "\n") {
			objcTopBuf.WriteString("\n")
		}
		objcTopBuf.WriteString("\n")
	}

	var helperBuf bytes.Buffer
	if g.needStrConcat {
		helperBuf.WriteString("static inline NSString *owift_str_concat(NSString *a, NSString *b) {\n")
		helperBuf.WriteString("    return [(a ?: @\"\") stringByAppendingString:(b ?: @\"\")];\n")
		helperBuf.WriteString("}\n\n")
	}
	if g.needFromCStr {
		helperBuf.WriteString("static inline NSString *owift_from_cstr(const char *s) {\n")
		helperBuf.WriteString("    return s ? [NSString stringWithUTF8String:s] : @\"\";\n")
		helperBuf.WriteString("}\n\n")
	}
	if g.needPrint {
		helperBuf.WriteString("static inline void owift_print(NSString *s) {\n")
		helperBuf.WriteString("    printf(\"%s\\n\", [(s ?: @\"\") UTF8String]);\n")
		helperBuf.WriteString("    fflush(stdout);\n")
		helperBuf.WriteString("}\n\n")
	}

	// Imported library unit: split into .h (public declarations) and .m (implementations).
	if !isEntry {
		var hdr bytes.Buffer
		hdr.Write(importBuf.Bytes())
		if objcTopBuf.Len() > 0 {
			hdr.Write(objcTopBuf.Bytes())
		}
		if enumBuf.Len() > 0 {
			hdr.Write(enumBuf.Bytes())
		}
		if ifaceBuf.Len() > 0 {
			hdr.Write(ifaceBuf.Bytes())
		}
		if protoBuf.Len() > 0 {
			hdr.Write(protoBuf.Bytes())
			hdr.WriteString("\n")
		}

		var impl bytes.Buffer
		if headerName != "" {
			impl.WriteString(fmt.Sprintf("#import \"%s\"\n\n", escapeCString(headerName)))
		} else {
			impl.Write(importBuf.Bytes())
		}
		if helperBuf.Len() > 0 {
			impl.Write(helperBuf.Bytes())
		}
		if implBuf.Len() > 0 {
			impl.Write(implBuf.Bytes())
		}
		if funcBuf.Len() > 0 {
			impl.Write(funcBuf.Bytes())
		}
		return UnitOutput{Header: hdr.String(), Impl: impl.String()}, nil
	}

	// Entry unit: single .m with main().
	var out bytes.Buffer
	out.Write(importBuf.Bytes())
	if helperBuf.Len() > 0 {
		out.Write(helperBuf.Bytes())
	}
	if objcTopBuf.Len() > 0 {
		out.Write(objcTopBuf.Bytes())
	}
	if enumBuf.Len() > 0 {
		out.Write(enumBuf.Bytes())
	}
	if ifaceBuf.Len() > 0 {
		out.Write(ifaceBuf.Bytes())
	}
	if protoBuf.Len() > 0 {
		out.Write(protoBuf.Bytes())
		out.WriteString("\n")
	}
	if implBuf.Len() > 0 {
		out.Write(implBuf.Bytes())
	}
	if funcBuf.Len() > 0 {
		out.Write(funcBuf.Bytes())
	}

	out.WriteString("int main(int argc, const char *argv[]) {\n")
	out.WriteString("    @autoreleasepool {\n")
	out.Write(mainBuf.Bytes())
	out.WriteString("    }\n")
	out.WriteString("    return 0;\n")
	out.WriteString("}\n")
	return UnitOutput{Impl: out.String()}, nil
}

func (g *Generator) emitEnumDecl(buf *bytes.Buffer, en *ast.EnumDeclStmt) {
	g.emitLineDirective(buf, en.Pos())
	safeName := SafeIdent(en.Name)
	var items []string
	for _, c := range en.Cases {
		items = append(items, safeName+capitalizeFirst(c))
	}
	buf.WriteString(fmt.Sprintf("typedef NS_ENUM(NSInteger, %s) { %s };\n\n", safeName, strings.Join(items, ", ")))
}

func (g *Generator) resolvePropertyType(prop *ast.PropertyDecl) valueType {
	if prop.TypeName != "" {
		return mapExplicitType(prop.TypeName)
	}
	if prop.DefaultValue != nil {
		switch prop.DefaultValue.(type) {
		case *ast.IntLiteral:
			return typeInt
		case *ast.FloatLiteral:
			return typeDouble
		case *ast.BoolLiteral:
			return typeBool
		case *ast.StringLiteral, *ast.StringInterpExpr:
			return typeString
		}
	}
	return typeID
}

func (g *Generator) emitClassInterface(buf *bytes.Buffer, cls *ast.ClassDeclStmt) {
	g.emitLineDirective(buf, cls.Pos())
	superName := cls.SuperClass
	if superName == "" {
		superName = "NSObject"
	}
	protoSuffix := ""
	if len(cls.Protocols) > 0 {
		protoSuffix = fmt.Sprintf(" <%s>", strings.Join(cls.Protocols, ", "))
	}
	buf.WriteString(fmt.Sprintf("@interface %s : %s%s\n", SafeIdent(cls.Name), superName, protoSuffix))

	ci := g.classes[cls.Name]
	for _, prop := range cls.Properties {
		propType := ci.props[prop.Name]
		ownership := "strong"
		if isPrimitiveType(propType) {
			ownership = "assign"
		} else if prop.IsWeak {
			ownership = "weak"
		}
		buf.WriteString(fmt.Sprintf("@property (nonatomic, %s) %s %s;\n", ownership, objcTypeName(propType), SafeIdent(prop.Name)))
	}

	for _, m := range cls.Methods {
		buf.WriteString(fmt.Sprintf("%s;\n", g.formatMethodSignature(m)))
	}

	buf.WriteString("@end\n\n")
}

func (g *Generator) emitClassImplementation(buf *bytes.Buffer, cls *ast.ClassDeclStmt) error {
	g.emitLineDirective(buf, cls.Pos())
	buf.WriteString(fmt.Sprintf("@implementation %s\n", SafeIdent(cls.Name)))

	// Generate -init if any property has a default initializer expression.
	hasDefaults := false
	for _, prop := range cls.Properties {
		if prop.DefaultValue != nil {
			hasDefaults = true
			break
		}
	}
	if hasDefaults {
		buf.WriteString("- (instancetype)init {\n")
		buf.WriteString("    self = [super init];\n")
		buf.WriteString("    if (self) {\n")
		g.pushScope()
		g.defineVar("self", varInfo{typ: valueType(cls.Name), isMutable: false})
		for _, prop := range cls.Properties {
			if prop.DefaultValue == nil {
				continue
			}
			valCode, _, err := g.emitExpression(prop.DefaultValue)
			if err != nil {
				g.popScope()
				return err
			}
			g.emitLineDirective(buf, prop.Pos())
			buf.WriteString(fmt.Sprintf("        _%s = %s;\n", SafeIdent(prop.Name), valCode))
		}
		g.popScope()
		buf.WriteString("    }\n")
		buf.WriteString("    return self;\n")
		buf.WriteString("}\n\n")
	}

	for _, m := range cls.Methods {
		g.emitLineDirective(buf, m.Pos())
		buf.WriteString(fmt.Sprintf("%s {\n", g.formatMethodSignature(m)))
		g.pushScope()
		g.defineVar("self", varInfo{typ: valueType(cls.Name), isMutable: false})
		for _, p := range m.Params {
			g.defineVar(p.Name, varInfo{
				typ:       mapExplicitType(p.TypeName),
				isMutable: false,
			})
		}
		for _, stmt := range m.Body.Statements {
			if err := g.emitStatement(buf, stmt, "    "); err != nil {
				g.popScope()
				return err
			}
		}
		g.popScope()
		buf.WriteString("}\n\n")
	}

	buf.WriteString("@end\n\n")
	return nil
}

func (g *Generator) formatMethodSignature(m *ast.FuncDeclStmt) string {
	retType := typeVoid
	if m.ReturnType != "" {
		retType = mapExplicitType(m.ReturnType)
	}
	safeMethod := SafeIdent(m.Name)
	if len(m.Params) == 0 {
		return fmt.Sprintf("- (%s)%s", objcTypeName(retType), safeMethod)
	}
	var parts []string
	for i, p := range m.Params {
		pType := mapExplicitType(p.TypeName)
		if i == 0 {
			parts = append(parts, fmt.Sprintf("%s:(%s)%s", safeMethod, objcTypeName(pType), SafeIdent(p.Name)))
		} else {
			parts = append(parts, fmt.Sprintf("%s:(%s)%s", p.Name, objcTypeName(pType), SafeIdent(p.Name)))
		}
	}
	return fmt.Sprintf("- (%s)%s", objcTypeName(retType), strings.Join(parts, " "))
}

func (g *Generator) formatFuncSignature(fn *ast.FuncDeclStmt) string {
	retType := typeVoid
	if fn.ReturnType != "" {
		retType = mapExplicitType(fn.ReturnType)
	}
	paramStr := "void"
	if len(fn.Params) > 0 {
		parts := make([]string, len(fn.Params))
		for i, p := range fn.Params {
			pType := mapExplicitType(p.TypeName)
			parts[i] = fmt.Sprintf("%s %s", objcTypeName(pType), SafeIdent(p.Name))
		}
		paramStr = strings.Join(parts, ", ")
	}
	return fmt.Sprintf("%s %s(%s)", objcTypeName(retType), SafeIdent(fn.Name), paramStr)
}

func (g *Generator) emitFuncImplWithPrefix(buf *bytes.Buffer, fn *ast.FuncDeclStmt, prefix string) error {
	g.emitLineDirective(buf, fn.Pos())
	buf.WriteString(fmt.Sprintf("%s%s {\n", prefix, g.formatFuncSignature(fn)))

	g.pushScope()
	for _, p := range fn.Params {
		g.defineVar(p.Name, varInfo{
			typ:       mapExplicitType(p.TypeName),
			isMutable: false,
		})
	}
	for _, stmt := range fn.Body.Statements {
		if err := g.emitStatement(buf, stmt, "    "); err != nil {
			g.popScope()
			return err
		}
	}
	g.popScope()

	buf.WriteString("}\n\n")
	return nil
}

func (g *Generator) emitLineDirective(buf *bytes.Buffer, pos token.Position) {
	if pos.Line > 0 && pos.File != "" {
		buf.WriteString(fmt.Sprintf("#line %d \"%s\"\n", pos.Line, escapeCString(pos.File)))
	}
}

func (g *Generator) emitBlockStatements(buf *bytes.Buffer, block *ast.BlockStmt, indent string) error {
	g.pushScope()
	for _, stmt := range block.Statements {
		if err := g.emitStatement(buf, stmt, indent); err != nil {
			g.popScope()
			return err
		}
	}
	g.popScope()
	return nil
}

func (g *Generator) emitStatement(buf *bytes.Buffer, stmt ast.Statement, indent string) error {
	g.emitLineDirective(buf, stmt.Pos())

	switch s := stmt.(type) {
	case *ast.VarDeclStmt:
		if arrLit, isArr := s.Value.(*ast.ArrayLiteral); isArr {
			arrCode, elemType, err := g.emitArrayLiteral(arrLit, s.IsMutable)
			if err != nil {
				return err
			}
			declType := typeArray
			if s.IsMutable {
				declType = typeMutableArray
			}
			g.defineVar(s.Name, varInfo{typ: declType, elemType: elemType, isMutable: s.IsMutable})
			buf.WriteString(fmt.Sprintf("%s%s %s = %s;\n", indent, objcTypeName(declType), SafeIdent(s.Name), arrCode))
			return nil
		}

		exprCode, exprType, err := g.emitExpression(s.Value)
		if err != nil {
			return err
		}
		declType := exprType
		if s.TypeName != "" {
			declType = mapExplicitType(s.TypeName)
		}
		g.defineVar(s.Name, varInfo{typ: declType, isMutable: s.IsMutable})
		buf.WriteString(fmt.Sprintf("%s%s %s = %s;\n", indent, objcTypeName(declType), SafeIdent(s.Name), exprCode))
		return nil

	case *ast.ObjCBlockStmt:
		resolved, err := g.resolveObjCBlockSymbols(s.Code, s.Pos())
		if err != nil {
			return err
		}
		buf.WriteString(resolved)
		if !strings.HasSuffix(resolved, "\n") {
			buf.WriteString("\n")
		}
		return nil

	case *ast.AssignStmt:
		info, exists := g.lookupVar(s.Name)
		if !exists {
			return fmt.Errorf("%s: error: assignment to undeclared variable '%s'", s.Pos().String(), s.Name)
		}
		if !info.isMutable {
			return fmt.Errorf("%s: error: cannot assign to immutable 'let' variable '%s'", s.Pos().String(), s.Name)
		}
		exprCode, _, err := g.emitExpression(s.Value)
		if err != nil {
			return err
		}
		buf.WriteString(fmt.Sprintf("%s%s = %s;\n", indent, SafeIdent(s.Name), exprCode))
		return nil

	case *ast.MemberAssignStmt:
		objCode, objType, err := g.emitExpression(s.Target.Object)
		if err != nil {
			return err
		}
		valCode, _, err := g.emitExpression(s.Value)
		if err != nil {
			return err
		}
		propName := s.Target.Property
		if _, isUserClass := g.classes[string(objType)]; isUserClass {
			propName = SafeIdent(propName)
		}
		setter := "set" + capitalizeFirst(propName)
		buf.WriteString(fmt.Sprintf("%s[%s %s:%s];\n", indent, objCode, setter, valCode))
		return nil

	case *ast.IfStmt:
		return g.emitIfStmt(buf, s, indent, false)

	case *ast.ForStmt:
		return g.emitForStmt(buf, s, indent)

	case *ast.BreakStmt:
		buf.WriteString(fmt.Sprintf("%sbreak;\n", indent))
		return nil

	case *ast.ContinueStmt:
		buf.WriteString(fmt.Sprintf("%scontinue;\n", indent))
		return nil

	case *ast.ReturnStmt:
		if s.Value == nil {
			buf.WriteString(fmt.Sprintf("%sreturn;\n", indent))
			return nil
		}
		exprCode, _, err := g.emitExpression(s.Value)
		if err != nil {
			return err
		}
		buf.WriteString(fmt.Sprintf("%sreturn %s;\n", indent, exprCode))
		return nil

	case *ast.ExprStmt:
		exprCode, _, err := g.emitExpression(s.Expr)
		if err != nil {
			return err
		}
		buf.WriteString(fmt.Sprintf("%s%s;\n", indent, exprCode))
		return nil

	default:
		return fmt.Errorf("%s: error: unsupported statement node %T", stmt.Pos().String(), stmt)
	}
}

func (g *Generator) emitIfStmt(buf *bytes.Buffer, s *ast.IfStmt, indent string, isElseIf bool) error {
	condCode, _, err := g.emitExpression(s.Condition)
	if err != nil {
		return err
	}
	if isElseIf {
		buf.WriteString(fmt.Sprintf(" else if (%s) {\n", condCode))
	} else {
		buf.WriteString(fmt.Sprintf("%sif (%s) {\n", indent, condCode))
	}
	if err := g.emitBlockStatements(buf, s.Consequence, indent+"    "); err != nil {
		return err
	}
	buf.WriteString(fmt.Sprintf("%s}", indent))

	if s.Alternative != nil {
		switch alt := s.Alternative.(type) {
		case *ast.IfStmt:
			if err := g.emitIfStmt(buf, alt, indent, true); err != nil {
				return err
			}
			return nil
		case *ast.BlockStmt:
			buf.WriteString(" else {\n")
			if err := g.emitBlockStatements(buf, alt, indent+"    "); err != nil {
				return err
			}
			buf.WriteString(fmt.Sprintf("%s}\n", indent))
			return nil
		}
	}

	buf.WriteString("\n")
	return nil
}

func (g *Generator) emitForStmt(buf *bytes.Buffer, s *ast.ForStmt, indent string) error {
	switch s.Kind {
	case ast.ForInfinite:
		buf.WriteString(fmt.Sprintf("%swhile (YES) {\n", indent))
		if err := g.emitBlockStatements(buf, s.Body, indent+"    "); err != nil {
			return err
		}
		buf.WriteString(fmt.Sprintf("%s}\n", indent))
		return nil

	case ast.ForCondition:
		condCode, _, err := g.emitExpression(s.Condition)
		if err != nil {
			return err
		}
		buf.WriteString(fmt.Sprintf("%swhile (%s) {\n", indent, condCode))
		if err := g.emitBlockStatements(buf, s.Body, indent+"    "); err != nil {
			return err
		}
		buf.WriteString(fmt.Sprintf("%s}\n", indent))
		return nil

	case ast.ForIn:
		collCode, _, err := g.emitExpression(s.Collection)
		if err != nil {
			return err
		}
		buf.WriteString(fmt.Sprintf("%sfor (id %s in %s) {\n", indent, SafeIdent(s.ItemName), collCode))
		g.pushScope()
		g.defineVar(s.ItemName, varInfo{typ: typeID, isMutable: false})
		for _, stmt := range s.Body.Statements {
			if err := g.emitStatement(buf, stmt, indent+"    "); err != nil {
				g.popScope()
				return err
			}
		}
		g.popScope()
		buf.WriteString(fmt.Sprintf("%s}\n", indent))
		return nil

	default:
		return fmt.Errorf("%s: error: unknown for loop kind", s.Pos().String())
	}
}

func (g *Generator) emitExpression(expr ast.Expression) (string, valueType, error) {
	switch e := expr.(type) {
	case *ast.IntLiteral:
		return e.Raw, typeInt, nil

	case *ast.FloatLiteral:
		return e.Raw, typeDouble, nil

	case *ast.BoolLiteral:
		if e.Value {
			return "YES", typeBool, nil
		}
		return "NO", typeBool, nil

	case *ast.NilLiteral:
		return "nil", typeID, nil

	case *ast.StringLiteral:
		return fmt.Sprintf("@\"%s\"", escapeCString(e.Value)), typeString, nil

	case *ast.StringInterpExpr:
		return g.emitStringInterp(e)

	case *ast.IdentExpr:
		if e.Name == "self" || e.Name == "super" {
			if info, ok := g.lookupVar(e.Name); ok {
				return e.Name, info.typ, nil
			}
			return e.Name, typeID, nil
		}
		info, ok := g.lookupVar(e.Name)
		if !ok {
			// Allow uppercase Cocoa class names / constants to pass through (e.g., NSApp, NSApplication).
			if isUppercaseStart(e.Name) {
				return e.Name, valueType(e.Name), nil
			}
			return "", typeID, fmt.Errorf("%s: error: use of undeclared identifier '%s'", e.Pos().String(), e.Name)
		}
		return SafeIdent(e.Name), info.typ, nil

	case *ast.MemberExpr:
		return g.emitMemberExpr(e)

	case *ast.ArrayLiteral:
		code, _, err := g.emitArrayLiteral(e, false)
		return code, typeArray, err

	case *ast.IndexExpr:
		return g.emitIndexExpr(e)

	case *ast.ObjCExpr:
		resolved, err := g.resolveObjCBlockSymbols(e.Code, e.Pos())
		if err != nil {
			return "", typeID, err
		}
		return fmt.Sprintf("(%s)", strings.TrimSpace(resolved)), typeID, nil

	case *ast.PrefixExpr:
		rightCode, rightType, err := g.emitExpression(e.Right)
		if err != nil {
			return "", typeID, err
		}
		if e.Operator == "!" {
			return fmt.Sprintf("(!%s)", rightCode), typeBool, nil
		}
		return fmt.Sprintf("(%s%s)", e.Operator, rightCode), rightType, nil

	case *ast.BinaryExpr:
		return g.emitBinaryExpr(e)

	case *ast.CallExpr:
		return g.emitCallExpr(e)

	default:
		return "", typeID, fmt.Errorf("%s: error: unsupported expression node %T", expr.Pos().String(), expr)
	}
}

func (g *Generator) emitMemberExpr(e *ast.MemberExpr) (string, valueType, error) {
	objCode, objType, err := g.emitExpression(e.Object)
	if err != nil {
		return "", typeID, err
	}
	if ci, ok := g.classes[string(objType)]; ok {
		propType := typeID
		if pt, found := ci.props[e.Property]; found {
			propType = pt
		}
		return fmt.Sprintf("[%s %s]", objCode, SafeIdent(e.Property)), propType, nil
	}
	// External Cocoa object property/getter: never mangle selector name.
	return fmt.Sprintf("[%s %s]", objCode, e.Property), typeID, nil
}

func (g *Generator) emitBinaryExpr(e *ast.BinaryExpr) (string, valueType, error) {
	leftCode, leftType, err := g.emitExpression(e.Left)
	if err != nil {
		return "", typeID, err
	}
	rightCode, rightType, err := g.emitExpression(e.Right)
	if err != nil {
		return "", typeID, err
	}

	if e.Operator == "+" && (leftType == typeString || rightType == typeString) {
		g.needStrConcat = true
		leftStr := coerceToNSString(leftCode, leftType)
		rightStr := coerceToNSString(rightCode, rightType)
		return fmt.Sprintf("owift_str_concat(%s, %s)", leftStr, rightStr), typeString, nil
	}

	resType := leftType
	switch e.Operator {
	case "==", "!=", "<", ">", "<=", ">=", "&&", "||":
		resType = typeBool
	default:
		if leftType == typeDouble || rightType == typeDouble {
			resType = typeDouble
		} else {
			resType = typeInt
		}
	}

	// Always parenthesize binary expressions to preserve owift precedence in C/Obj-C.
	return fmt.Sprintf("(%s %s %s)", leftCode, e.Operator, rightCode), resType, nil
}

func (g *Generator) emitStringInterp(e *ast.StringInterpExpr) (string, valueType, error) {
	var fmtBuf bytes.Buffer
	args := []string{}

	for _, part := range e.Parts {
		if !part.IsExpr {
			escaped := escapeCString(part.Text)
			escaped = strings.Replace(escaped, "%", "%%", -1)
			fmtBuf.WriteString(escaped)
			continue
		}
		code, typ, err := g.emitExpression(part.Expr)
		if err != nil {
			return "", typeID, err
		}
		spec, argExpr := formatSpecAndArg(code, typ)
		fmtBuf.WriteString(spec)
		args = append(args, argExpr)
	}

	if len(args) == 0 {
		return fmt.Sprintf("@\"%s\"", fmtBuf.String()), typeString, nil
	}
	return fmt.Sprintf("[NSString stringWithFormat:@\"%s\", %s]", fmtBuf.String(), strings.Join(args, ", ")), typeString, nil
}

func (g *Generator) emitCallExpr(e *ast.CallExpr) (string, valueType, error) {
	// Method call: obj.method(args...)
	if mem, ok := e.Function.(*ast.MemberExpr); ok {
		return g.emitMethodCall(mem, e.Args)
	}

	ident, ok := e.Function.(*ast.IdentExpr)
	if !ok {
		return "", typeID, fmt.Errorf("%s: error: unsupported call target", e.Pos().String())
	}

	if ident.Name == "print" {
		return g.emitPrintCall(e)
	}
	if ident.Name == "echo" {
		return g.emitEchoCall(e)
	}

	// Selector("onClick:") -> @selector(onClick:)
	if ident.Name == "Selector" && len(e.Args) == 1 {
		if strLit, ok := e.Args[0].Value.(*ast.StringLiteral); ok {
			return fmt.Sprintf("@selector(%s)", strLit.Value), typeSEL, nil
		}
	}

	// Known Cocoa/CoreGraphics C functions (e.g., NSMakeRect, NSLog)
	if retType, isCFn := knownCFunctions[ident.Name]; isCFn {
		argCodes := []string{}
		for _, arg := range e.Args {
			code, _, err := g.emitExpression(arg.Value)
			if err != nil {
				return "", typeID, err
			}
			argCodes = append(argCodes, code)
		}
		return fmt.Sprintf("%s(%s)", ident.Name, strings.Join(argCodes, ", ")), retType, nil
	}

	// Class instantiation: UserClass(...) or CocoaClass(...)
	if _, isUserClass := g.classes[ident.Name]; isUserClass || isUppercaseStart(ident.Name) {
		return g.emitConstructorCall(ident.Name, isUserClass, e.Args)
	}

	argCodes := []string{}
	for _, arg := range e.Args {
		code, _, err := g.emitExpression(arg.Value)
		if err != nil {
			return "", typeID, err
		}
		argCodes = append(argCodes, code)
	}

	if fnInfo, ok := g.funcs[ident.Name]; ok {
		return fmt.Sprintf("%s(%s)", SafeIdent(ident.Name), strings.Join(argCodes, ", ")), fnInfo.returnType, nil
	}

	// Direct C/Obj-C function call pass-through (e.g., NSLog)
	return fmt.Sprintf("%s(%s)", ident.Name, strings.Join(argCodes, ", ")), typeID, nil
}

func (g *Generator) emitConstructorCall(className string, isUserClass bool, args []ast.CallArg) (string, valueType, error) {
	targetName := className
	if isUserClass {
		targetName = SafeIdent(className)
	}
	if len(args) == 0 {
		return fmt.Sprintf("[[%s alloc] init]", targetName), valueType(className), nil
	}

	var parts []string
	for i, arg := range args {
		valCode, _, err := g.emitExpression(arg.Value)
		if err != nil {
			return "", typeID, err
		}
		if i == 0 {
			if arg.Label != "" {
				parts = append(parts, fmt.Sprintf("initWith%s:%s", capitalizeFirst(arg.Label), valCode))
			} else {
				parts = append(parts, fmt.Sprintf("init:%s", valCode))
			}
		} else {
			if arg.Label != "" {
				parts = append(parts, fmt.Sprintf("%s:%s", arg.Label, valCode))
			} else {
				parts = append(parts, fmt.Sprintf(":%s", valCode))
			}
		}
	}
	return fmt.Sprintf("[[%s alloc] %s]", targetName, strings.Join(parts, " ")), valueType(className), nil
}

func (g *Generator) emitMethodCall(mem *ast.MemberExpr, args []ast.CallArg) (string, valueType, error) {
	objCode, objType, err := g.emitExpression(mem.Object)
	if err != nil {
		return "", typeID, err
	}

	ci, isUserClass := g.classes[string(objType)]
	methodName := mem.Property
	retType := typeID
	var methodDecl *ast.FuncDeclStmt
	if isUserClass {
		methodName = SafeIdent(mem.Property)
		if m, found := ci.methods[mem.Property]; found {
			methodDecl = m
			if m.ReturnType != "" {
				retType = mapExplicitType(m.ReturnType)
			} else {
				retType = typeVoid
			}
		}
	}

	if len(args) == 0 {
		return fmt.Sprintf("[%s %s]", objCode, methodName), retType, nil
	}

	var parts []string
	for i, arg := range args {
		valCode, _, err := g.emitExpression(arg.Value)
		if err != nil {
			return "", typeID, err
		}
		if i == 0 {
			parts = append(parts, fmt.Sprintf("%s:%s", methodName, valCode))
		} else {
			label := arg.Label
			if label == "" && methodDecl != nil && i < len(methodDecl.Params) {
				label = methodDecl.Params[i].Name
			}
			if label != "" {
				parts = append(parts, fmt.Sprintf("%s:%s", label, valCode))
			} else {
				parts = append(parts, fmt.Sprintf(":%s", valCode))
			}
		}
	}

	return fmt.Sprintf("[%s %s]", objCode, strings.Join(parts, " ")), retType, nil
}

func (g *Generator) formatLogArgs(e *ast.CallExpr) (string, string, error) {
	var fmtParts []string
	var argExprs []string
	for _, arg := range e.Args {
		code, typ, err := g.emitExpression(arg.Value)
		if err != nil {
			return "", "", err
		}
		spec, formattedArg := formatSpecAndArg(code, typ)
		fmtParts = append(fmtParts, spec)
		argExprs = append(argExprs, formattedArg)
	}
	return strings.Join(fmtParts, " "), strings.Join(argExprs, ", "), nil
}

func (g *Generator) emitPrintCall(e *ast.CallExpr) (string, valueType, error) {
	g.needPrint = true
	if len(e.Args) == 0 {
		return `owift_print(@"")`, typeVoid, nil
	}
	fmtStr, argsStr, err := g.formatLogArgs(e)
	if err != nil {
		return "", typeID, err
	}
	return fmt.Sprintf("owift_print([NSString stringWithFormat:@\"%s\", %s])", fmtStr, argsStr), typeVoid, nil
}

func (g *Generator) emitEchoCall(e *ast.CallExpr) (string, valueType, error) {
	if len(e.Args) == 0 {
		return `NSLog(@"")`, typeVoid, nil
	}
	fmtStr, argsStr, err := g.formatLogArgs(e)
	if err != nil {
		return "", typeID, err
	}
	return fmt.Sprintf("NSLog(@\"%s\", %s)", fmtStr, argsStr), typeVoid, nil
}

func formatSpecAndArg(code string, typ valueType) (string, string) {
	switch typ {
	case typeInt:
		return "%ld", fmt.Sprintf("(long)(%s)", code)
	case typeDouble:
		return "%f", code
	case typeBool:
		return "%d", code
	case typeString:
		return "%@", fmt.Sprintf("(%s ?: @\"\")", code)
	default:
		return "%@", code
	}
}

func coerceToNSString(code string, typ valueType) string {
	if typ == typeString {
		return code
	}
	spec, arg := formatSpecAndArg(code, typ)
	return fmt.Sprintf("[NSString stringWithFormat:@\"%s\", %s]", spec, arg)
}

func (g *Generator) emitArrayLiteral(e *ast.ArrayLiteral, mutable bool) (string, valueType, error) {
	elemType := typeID
	var elemCodes []string
	for i, el := range e.Elements {
		code, typ, err := g.emitExpression(el)
		if err != nil {
			return "", typeID, err
		}
		if i == 0 {
			elemType = typ
		}
		// Box primitive numbers/booleans into NSNumber literals for NSArray compatibility.
		if typ == typeInt || typ == typeDouble || typ == typeBool {
			code = fmt.Sprintf("@(%s)", code)
		}
		elemCodes = append(elemCodes, code)
	}
	lit := fmt.Sprintf("@[%s]", strings.Join(elemCodes, ", "))
	if mutable {
		return fmt.Sprintf("[%s mutableCopy]", lit), elemType, nil
	}
	return lit, elemType, nil
}

func (g *Generator) emitIndexExpr(e *ast.IndexExpr) (string, valueType, error) {
	leftCode, _, err := g.emitExpression(e.Left)
	if err != nil {
		return "", typeID, err
	}
	idxCode, _, err := g.emitExpression(e.Index)
	if err != nil {
		return "", typeID, err
	}
	rawAccess := fmt.Sprintf("%s[%s]", leftCode, idxCode)

	// Unbox NSNumber * elements when indexing into a typed primitive NSArray.
	if ident, ok := e.Left.(*ast.IdentExpr); ok {
		if info, found := g.lookupVar(ident.Name); found {
			switch info.elemType {
			case typeInt:
				return fmt.Sprintf("[%s integerValue]", rawAccess), typeInt, nil
			case typeDouble:
				return fmt.Sprintf("[%s doubleValue]", rawAccess), typeDouble, nil
			case typeBool:
				return fmt.Sprintf("[%s boolValue]", rawAccess), typeBool, nil
			case typeString:
				return rawAccess, typeString, nil
			}
		}
	}
	return rawAccess, typeID, nil
}

func isPrimitiveType(t valueType) bool {
	switch t {
	case typeInt, typeDouble, typeBool, typeVoid, typeSEL, typeNSRect, typeNSPoint, typeNSSize, typeNSRange:
		return true
	default:
		return false
	}
}

func mapExplicitType(name string) valueType {
	switch name {
	case "Void":
		return typeVoid
	case "Int":
		return typeInt
	case "Double", "Float":
		return typeDouble
	case "Bool":
		return typeBool
	case "String":
		return typeString
	case "id":
		return typeID
	case "SEL":
		return typeSEL
	case "NSRect":
		return typeNSRect
	case "NSPoint":
		return typeNSPoint
	case "NSSize":
		return typeNSSize
	case "NSRange":
		return typeNSRange
	default:
		return valueType(name)
	}
}

func objcTypeName(t valueType) string {
	switch t {
	case typeVoid:
		return "void"
	case typeInt:
		return "NSInteger"
	case typeDouble:
		return "double"
	case typeBool:
		return "BOOL"
	case typeString:
		return "NSString *"
	case typeID:
		return "id"
	case typeArray:
		return "NSArray *"
	case typeMutableArray:
		return "NSMutableArray *"
	case typeSEL:
		return "SEL"
	case typeNSRect:
		return "NSRect"
	case typeNSPoint:
		return "NSPoint"
	case typeNSSize:
		return "NSSize"
	case typeNSRange:
		return "NSRange"
	default:
		return fmt.Sprintf("%s *", SafeIdent(string(t)))
	}
}

func isUppercaseStart(s string) bool {
	return len(s) > 0 && s[0] >= 'A' && s[0] <= 'Z'
}

func capitalizeFirst(s string) string {
	if s == "" {
		return ""
	}
	if s[0] >= 'a' && s[0] <= 'z' {
		return string(s[0]-'a'+'A') + s[1:]
	}
	return s
}

func escapeCString(s string) string {
	var buf bytes.Buffer
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			buf.WriteString(`\\`)
		case '"':
			buf.WriteString(`\"`)
		case '\n':
			buf.WriteString(`\n`)
		case '\t':
			buf.WriteString(`\t`)
		case '\r':
			buf.WriteString(`\r`)
		default:
			buf.WriteByte(s[i])
		}
	}
	return buf.String()
}

func isObjCIdentStart(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_'
}

func isObjCIdentPart(ch byte) bool {
	return isObjCIdentStart(ch) || (ch >= '0' && ch <= '9')
}

// resolveObjCBlockSymbols replaces `$ident` references inside an @objc { ... }
// block with the corresponding SafeIdent-mangled Objective-C symbol, while
// ignoring string literals and comments and rejecting undeclared symbols.
func (g *Generator) resolveObjCBlockSymbols(code string, pos token.Position) (string, error) {
	var buf bytes.Buffer
	n := len(code)
	i := 0

	for i < n {
		// Copy single-line comments verbatim.
		if code[i] == '/' && i+1 < n && code[i+1] == '/' {
			for i < n && code[i] != '\n' {
				buf.WriteByte(code[i])
				i++
			}
			continue
		}
		// Copy block comments verbatim.
		if code[i] == '/' && i+1 < n && code[i+1] == '*' {
			buf.WriteString("/*")
			i += 2
			for i < n {
				if code[i] == '*' && i+1 < n && code[i+1] == '/' {
					buf.WriteString("*/")
					i += 2
					break
				}
				buf.WriteByte(code[i])
				i++
			}
			continue
		}
		// Copy string/char literals verbatim.
		if code[i] == '"' || code[i] == '\'' {
			quote := code[i]
			buf.WriteByte(quote)
			i++
			for i < n {
				ch := code[i]
				buf.WriteByte(ch)
				i++
				if ch == '\\' && i < n {
					buf.WriteByte(code[i])
					i++
					continue
				}
				if ch == quote {
					break
				}
			}
			continue
		}
		// Handle @str(c_ptr) sugar -> owift_from_cstr(c_ptr)
		if code[i] == '@' && strings.HasPrefix(code[i:], "@str(") {
			argStart := i + len("@str(")
			depth := 1
			j := argStart
			for j < n && depth > 0 {
				if code[j] == '"' || code[j] == '\'' {
					q := code[j]
					j++
					for j < n {
						if code[j] == '\\' && j+1 < n {
							j += 2
							continue
						}
						if code[j] == q {
							j++
							break
						}
						j++
					}
					continue
				}
				if code[j] == '(' {
					depth++
				} else if code[j] == ')' {
					depth--
					if depth == 0 {
						break
					}
				}
				j++
			}
			if depth != 0 {
				return "", fmt.Errorf("%s: error: unterminated @str(...) in @objc block", pos.String())
			}
			innerResolved, err := g.resolveObjCBlockSymbols(code[argStart:j], pos)
			if err != nil {
				return "", err
			}
			g.needFromCStr = true
			buf.WriteString(fmt.Sprintf("owift_from_cstr(%s)", strings.TrimSpace(innerResolved)))
			i = j + 1
			continue
		}
		// Handle $symbol interpolation (and $sym.cstr, $sym.ptr, $$ escape).
		if code[i] == '$' && i+1 < n {
			if code[i+1] == '$' {
				buf.WriteByte('$')
				i += 2
				continue
			}
			if isObjCIdentStart(code[i+1]) {
				start := i + 1
				j := start + 1
				for j < n && isObjCIdentPart(code[j]) {
					j++
				}
				name := code[start:j]
				mapped, ok := g.lookupObjCSymbol(name)
				if !ok {
					return "", fmt.Errorf("%s: error: undeclared owift symbol '$%s' in @objc block", pos.String(), name)
				}
				// Check for .cstr or .ptr bridge sugar suffixes.
				if j+5 <= n && code[j:j+5] == ".cstr" && (j+5 == n || !isObjCIdentPart(code[j+5])) {
					buf.WriteString(fmt.Sprintf("[(%s ?: @\"\") UTF8String]", mapped))
					i = j + 5
					continue
				}
				if j+4 <= n && code[j:j+4] == ".ptr" && (j+4 == n || !isObjCIdentPart(code[j+4])) {
					buf.WriteString(fmt.Sprintf("(__bridge void *)(%s)", mapped))
					i = j + 4
					continue
				}
				buf.WriteString(mapped)
				i = j
				continue
			}
		}

		buf.WriteByte(code[i])
		i++
	}

	return buf.String(), nil
}

func (g *Generator) lookupObjCSymbol(name string) (string, bool) {
	if name == "self" || name == "super" {
		return name, true
	}
	if _, ok := g.lookupVar(name); ok {
		return SafeIdent(name), true
	}
	if _, ok := g.funcs[name]; ok {
		return SafeIdent(name), true
	}
	if _, ok := g.classes[name]; ok {
		return SafeIdent(name), true
	}
	return "", false
}
