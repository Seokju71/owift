package codegen

import (
	"fmt"
	"strconv"
	"strings"

	"owift/internal/analyzer"
	"owift/internal/ast"
	"owift/internal/bridge"
	"owift/internal/diagnostic"
	"owift/internal/token"
	"owift/internal/util"
)

// GeneratedUnit holds the emitted .h and .m contents for a single Owift module.
type GeneratedUnit struct {
	ModuleName string
	HeaderName string
	SourceName string
	Header     string
	Source     string
}

// Generator produces deterministic Objective-C/C .h and .m files and populates SourceMap.
type Generator struct {
	sm           *diagnostic.SourceMap
	analysis     *analyzer.Result
	Bridge       *bridge.Registry
	Frameworks   []string
	tupleDefs    *util.OrderedMap[string, *ast.TupleType]
	optDefs      *util.OrderedMap[string, ast.TypeExpr]
	csliceDefs   *util.OrderedMap[string, ast.TypeExpr]
	deferCounter int
	curRetCType   string
	curRetType    ast.TypeExpr
	blockVars     map[string]bool
	inoutVars     map[string]bool
	inCMain       bool
	inMutatingObj bool
	TestMode      bool
	typeSubst     map[string]ast.TypeExpr
}

// TestEntry describes a discovered Owift test function for GenerateTestRunner.
type TestEntry struct {
	ModuleName string
	FuncName   string
	CSymbol    string
}

// IsTestFunc reports whether fn is a zero-argument void test function (func test...() -> void).
func IsTestFunc(fn *ast.FuncDecl) bool {
	if fn == nil || fn.Body == nil || !strings.HasPrefix(fn.Name, "test") || len(fn.Params) != 0 {
		return false
	}
	if fn.ReturnType == nil {
		return true
	}
	nt, ok := fn.ReturnType.(*ast.NamedType)
	if !ok || nt.Module != "" {
		return false
	}
	canon := nt.Name
	if c, isSoft := token.CanonicalSoftType(nt.Name); isSoft {
		canon = c
	}
	return canon == "void"
}

// GenerateTestRunner emits a standalone Objective-C test harness unit that invokes all tests.
func GenerateTestRunner(tests []TestEntry) *GeneratedUnit {
	var b strings.Builder
	b.WriteString("#import <Foundation/Foundation.h>\n")
	b.WriteString("#include <stdio.h>\n")
	b.WriteString("#include <stdlib.h>\n\n")
	b.WriteString("static int _ow_cur_test_failed = 0;\n\n")
	b.WriteString("void _ow_test_assert(BOOL cond, const char *file, int line, NSString *msg) {\n")
	b.WriteString("    if (!cond) {\n")
	b.WriteString("        _ow_cur_test_failed = 1;\n")
	b.WriteString("        if (msg != nil) {\n")
	b.WriteString("            fprintf(stderr, \"  FAIL %s:%d: %s\\n\", file, line, [msg UTF8String]);\n")
	b.WriteString("        } else {\n")
	b.WriteString("            fprintf(stderr, \"  FAIL %s:%d: assertion failed\\n\", file, line);\n")
	b.WriteString("        }\n")
	b.WriteString("    }\n")
	b.WriteString("}\n\n")
	for _, t := range tests {
		b.WriteString(fmt.Sprintf("extern void %s(void);\n", t.CSymbol))
	}
	b.WriteString("\nint main(int argc, const char *argv[]) {\n")
	b.WriteString("    (void)argc; (void)argv;\n")
	b.WriteString("    int passed = 0;\n")
	b.WriteString("    int failed = 0;\n")
	b.WriteString("    @autoreleasepool {\n")
	for _, t := range tests {
		b.WriteString("        _ow_cur_test_failed = 0;\n")
		b.WriteString(fmt.Sprintf("        %s();\n", t.CSymbol))
		b.WriteString("        if (_ow_cur_test_failed == 0) {\n")
		b.WriteString(fmt.Sprintf("            printf(\"[PASS] %s.%s\\n\");\n", t.ModuleName, t.FuncName))
		b.WriteString("            passed++;\n")
		b.WriteString("        } else {\n")
		b.WriteString(fmt.Sprintf("            printf(\"[FAIL] %s.%s\\n\");\n", t.ModuleName, t.FuncName))
		b.WriteString("            failed++;\n")
		b.WriteString("        }\n")
	}
	b.WriteString("    }\n")
	b.WriteString("    printf(\"\\nTests: %d passed, %d failed\\n\", passed, failed);\n")
	b.WriteString("    return failed == 0 ? 0 : 1;\n")
	b.WriteString("}\n")
	return &GeneratedUnit{
		ModuleName: "_ow_test_runner",
		HeaderName: "_ow_test_runner.h",
		SourceName: "_ow_test_runner.m",
		Header:     "#pragma once\n",
		Source:     b.String(),
	}
}

// NewGenerator creates a code generator backed by an in-memory SourceMap.
func NewGenerator(sm *diagnostic.SourceMap, analysis *analyzer.Result) *Generator {
	if sm == nil {
		sm = diagnostic.NewSourceMap()
	}
	reg := bridge.NewRegistry("12.0", "10.9")
	bridge.ApplyBuiltins(reg)
	return &Generator{
		sm:        sm,
		analysis:  analysis,
		Bridge:    reg,
		tupleDefs:  util.NewOrderedMap[string, *ast.TupleType](),
		optDefs:    util.NewOrderedMap[string, ast.TypeExpr](),
		csliceDefs: util.NewOrderedMap[string, ast.TypeExpr](),
	}
}

// lineWriter tracks generated line numbers and records SourceMap entries without #line.
type lineWriter struct {
	genFile string
	sm      *diagnostic.SourceMap
	buf     strings.Builder
	line    int
}

func newLineWriter(genFile string, sm *diagnostic.SourceMap) *lineWriter {
	return &lineWriter{genFile: genFile, sm: sm, line: 1}
}

func (w *lineWriter) writeln(s string) {
	w.buf.WriteString(s)
	w.buf.WriteByte('\n')
	w.line++
}

func (w *lineWriter) writelnMapped(pos token.Pos, origin diagnostic.ErrorOrigin, s string) {
	if w.sm != nil && pos.Line > 0 {
		w.sm.Add(diagnostic.SourceMapping{
			GenFile: w.genFile,
			GenLine: w.line,
			GenCol:  1,
			SrcFile: pos.File,
			SrcLine: pos.Line,
			SrcCol:  pos.Col,
			SrcLen:  pos.Length,
			Origin:  origin,
		})
	}
	w.writeln(s)
}

func (w *lineWriter) String() string {
	return w.buf.String()
}

// GenerateModule emits the .h and .m files for mod.
func (g *Generator) GenerateModule(mod *analyzer.ModuleInfo, isEntry bool) *GeneratedUnit {
	g.tupleDefs = util.NewOrderedMap[string, *ast.TupleType]()
	g.optDefs = util.NewOrderedMap[string, ast.TypeExpr]()
	g.csliceDefs = util.NewOrderedMap[string, ast.TypeExpr]()
	g.deferCounter = 0

	// Pre-scan module for tuple and value-optional types so typedefs are emitted in .h
	g.collectSyntheticTypes(mod)
	if g.moduleUsesStrings(mod) {
		g.optDefs.Set("_ow_opt_i64", &ast.NamedType{Name: "i64"})
		g.optDefs.Set("_ow_opt_f64", &ast.NamedType{Name: "f64"})
		g.tupleDefs.Set("_ow_tuple_opt_String_opt_NSError", &ast.TupleType{
			Elems: []ast.TypeExpr{
				&ast.OptionalType{Inner: &ast.NamedType{Name: "String"}},
				&ast.OptionalType{Inner: &ast.NamedType{Name: "NSError"}},
			},
		})
		g.tupleDefs.Set("_ow_tuple_bool_opt_NSError", &ast.TupleType{
			Elems: []ast.TypeExpr{
				&ast.NamedType{Name: "bool"},
				&ast.OptionalType{Inner: &ast.NamedType{Name: "NSError"}},
			},
		})
	}

	hdrName := mod.Name + ".h"
	srcName := mod.Name + ".m"
	h := newLineWriter(hdrName, g.sm)
	m := newLineWriter(srcName, g.sm)

	// --- Pass 1: Header (.h) ---
	h.writeln("#pragma once")
	h.writeln("#import <Foundation/Foundation.h>")
	for _, fw := range g.Frameworks {
		if fw == "" || fw == "Foundation" {
			continue
		}
		if fw == "IOKit" {
			h.writeln("#import <IOKit/IOKitLib.h>")
		} else {
			h.writeln(fmt.Sprintf("#import <%s/%s.h>", fw, fw))
		}
	}
	h.writeln("#include <stdint.h>")
	h.writeln("#include <stdbool.h>")
	h.writeln("#include <stddef.h>")
	h.writeln("#include <stdio.h>")
	h.writeln("#include <stdlib.h>")
	h.writeln("#include <errno.h>")
	h.writeln("#include <math.h>")
	h.writeln("")

	for _, dep := range mod.Imports {
		h.writeln(fmt.Sprintf("#import \"%s.h\"", dep))
	}
	if len(mod.Imports) > 0 {
		h.writeln("")
	}

	// Forward-declare module classes so tuple/optional typedefs can reference them.
	hasFwdClass := false
	for _, decl := range mod.File.Decls {
		if cd, ok := decl.(*ast.ClassDecl); ok {
			h.writeln(fmt.Sprintf("@class %s;", MangleSymbol(mod.Name, cd.Name)))
			hasFwdClass = true
		}
	}
	if hasFwdClass {
		h.writeln("")
	}

	// Emit tagged value-optional structs (guarded against multi-header redefinition)
	g.optDefs.Range(func(name string, inner ast.TypeExpr) bool {
		guard := "_OW_TYPE_" + name
		h.writeln(fmt.Sprintf("#ifndef %s", guard))
		h.writeln(fmt.Sprintf("#define %s", guard))
		h.writeln(fmt.Sprintf("typedef struct { BOOL has_value; %s value; } %s;", g.cType(mod, inner), name))
		h.writeln("#endif")
		return true
	})

	// Emit non-owning C slice view structs (guarded against multi-header redefinition)
	g.csliceDefs.Range(func(name string, elem ast.TypeExpr) bool {
		guard := "_OW_TYPE_" + name
		h.writeln(fmt.Sprintf("#ifndef %s", guard))
		h.writeln(fmt.Sprintf("#define %s", guard))
		h.writeln(fmt.Sprintf("typedef struct { %s *ptr; int64_t len; } %s;", g.cType(mod, elem), name))
		h.writeln("#endif")
		return true
	})

	// Emit tuple C structs (_0, _1, ... with __strong for ARC fields)
	g.tupleDefs.Range(func(name string, tt *ast.TupleType) bool {
		guard := "_OW_TYPE_" + name
		h.writeln(fmt.Sprintf("#ifndef %s", guard))
		h.writeln(fmt.Sprintf("#define %s", guard))
		h.writeln("typedef struct {")
		for i, el := range tt.Elems {
			h.writeln(fmt.Sprintf("    %s _%d;", g.cStructFieldType(mod, el), i))
		}
		h.writeln(fmt.Sprintf("} %s;", name))
		h.writeln("#endif")
		return true
	})
	if g.optDefs.Len() > 0 || g.csliceDefs.Len() > 0 || g.tupleDefs.Len() > 0 {
		h.writeln("")
	}

	// Emit exported declarations in .h
	for _, d := range mod.File.Decls {
		g.emitHeaderDecl(h, mod, d)
	}
	g.emitMonomorphized(h, mod, true)

	// --- Pass 2: Implementation (.m) ---
	m.writeln(fmt.Sprintf("#import \"%s\"", hdrName))
	m.writeln("#include <time.h>")
	m.writeln("#include <mach/mach_time.h>")
	m.writeln("")
	m.writeln("static inline int64_t _ow_abs_i64(int64_t v) { return v < 0 ? (v == INT64_MIN ? INT64_MAX : -v) : v; }")
	m.writeln("static inline int32_t _ow_abs_i32(int32_t v) { return v < 0 ? (v == INT32_MIN ? INT32_MAX : -v) : v; }")
	m.writeln("static inline int64_t _ow_now_ms(void) { mach_timebase_info_data_t tb; mach_timebase_info(&tb); return (int64_t)(((__uint128_t)mach_absolute_time() * tb.numer) / tb.denom / 1000000ULL); }")
	m.writeln("static inline void _ow_sleep_ms(int64_t ms) { if (ms <= 0) return; struct timespec ts; ts.tv_sec = (time_t)(ms / 1000); ts.tv_nsec = (long)((ms % 1000) * 1000000LL); while (nanosleep(&ts, &ts) == -1 && errno == EINTR) {} }")
	if g.TestMode {
		m.writeln("extern void _ow_test_assert(BOOL cond, const char *file, int line, NSString *msg);")
	}
	m.writeln("")

	// Emit defer cleanup helper if any defer exists in this module
	if g.moduleHasDefer(mod) {
		m.writeln("static inline void _ow_defer_run(void (^*block)(void)) { if (*block) { (*block)(); } }")
		m.writeln("")
	}
	if g.moduleUsesStrings(mod) {
		m.writeln("static inline NSString * _ow_str_concat(NSString *a, NSString *b) { return [(a ?: @\"\") stringByAppendingString:(b ?: @\"\")]; }")
		m.writeln("static inline BOOL _ow_str_eq(NSString *a, NSString *b) { return (a == b) || (a != nil && b != nil && [a isEqualToString:b]); }")
		m.writeln("static inline NSString * _ow_str_slice(NSString *s, NSInteger start, NSInteger len) { if (!s || len <= 0) return @\"\"; NSInteger n = (NSInteger)[s length]; if (start < 0) { len += start; start = 0; } if (start >= n || len <= 0) return @\"\"; if (start + len > n) len = n - start; return [s substringWithRange:NSMakeRange((NSUInteger)start, (NSUInteger)len)]; }")
		m.writeln("static inline NSString * _ow_str_sub_from(NSString *s, NSInteger idx) { if (!s) return @\"\"; NSInteger n = (NSInteger)[s length]; if (idx <= 0) return s; if (idx >= n) return @\"\"; return [s substringFromIndex:(NSUInteger)idx]; }")
		m.writeln("static inline NSString * _ow_str_sub_to(NSString *s, NSInteger idx) { if (!s || idx <= 0) return @\"\"; NSInteger n = (NSInteger)[s length]; if (idx >= n) return s; return [s substringToIndex:(NSUInteger)idx]; }")
		m.writeln("static inline NSString * _ow_str_replace(NSString *s, NSString *oldS, NSString *newS) { if (!s) return @\"\"; if (!oldS || [oldS length] == 0) return s; return [s stringByReplacingOccurrencesOfString:oldS withString:(newS ?: @\"\")]; }")
		m.writeln("static inline NSArray * _ow_str_split(NSString *s, NSString *sep) { if (!s) return @[]; if (!sep || [sep length] == 0) return @[s]; return [s componentsSeparatedByString:sep]; }")
		m.writeln("static inline BOOL _ow_str_contains(NSString *s, NSString *sub) { return (s != nil && sub != nil && [sub length] > 0 && [s rangeOfString:sub].location != NSNotFound); }")
		m.writeln("static inline int64_t _ow_str_index_of(NSString *s, NSString *sub) { if (!s || !sub || [sub length] == 0) return -1; NSRange r = [s rangeOfString:sub]; return r.location == NSNotFound ? (int64_t)-1 : (int64_t)r.location; }")
		m.writeln("static inline _ow_opt_i64 _ow_str_to_int(NSString *s) { _ow_opt_i64 none = { NO, 0 }; if (!s) return none; NSString *t = [s stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]]; if ([t length] == 0) return none; const char *cs = [t UTF8String]; char *end = NULL; errno = 0; long long v = strtoll(cs, &end, 10); if (end == cs || *end != '\\0' || errno == ERANGE) return none; return (_ow_opt_i64){ YES, (int64_t)v }; }")
		m.writeln("static inline _ow_opt_f64 _ow_str_to_float(NSString *s) { _ow_opt_f64 none = { NO, 0.0 }; if (!s) return none; NSString *t = [s stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]]; if ([t length] == 0) return none; const char *cs = [t UTF8String]; char *end = NULL; errno = 0; double v = strtod(cs, &end); if (end == cs || *end != '\\0' || errno == ERANGE || isnan(v) || isinf(v)) return none; return (_ow_opt_f64){ YES, v }; }")
		m.writeln("static inline id _ow_arr_get(NSArray *a, NSInteger i) { return (a != nil && i >= 0 && i < (NSInteger)[a count]) ? a[(NSUInteger)i] : nil; }")
		m.writeln("static inline void _ow_arr_set(NSMutableArray *a, NSInteger i, id v) { if (a != nil && v != nil && i >= 0 && i < (NSInteger)[a count]) { a[(NSUInteger)i] = v; } }")
		m.writeln("static inline id _ow_arr_pop(NSMutableArray *a) { if (!a || [a count] == 0) return nil; id v = [a lastObject]; [a removeLastObject]; return v; }")
		m.writeln("static inline void _ow_arr_remove_at(NSMutableArray *a, NSInteger i) { if (a != nil && i >= 0 && i < (NSInteger)[a count]) { [a removeObjectAtIndex:(NSUInteger)i]; } }")
		m.writeln("static inline void _ow_arr_insert(NSMutableArray *a, NSInteger i, id v) { if (!a || !v) return; NSInteger n = (NSInteger)[a count]; if (i < 0) i = 0; if (i > n) i = n; [a insertObject:v atIndex:(NSUInteger)i]; }")
		m.writeln("static inline id _ow_dict_get(NSDictionary *d, id k) { return (d != nil && k != nil) ? d[k] : nil; }")
		m.writeln("static inline void _ow_dict_set(NSMutableDictionary *d, id k, id v) { if (d != nil && k != nil && v != nil) { d[k] = v; } }")
		m.writeln("static inline BOOL _ow_dict_has(NSDictionary *d, id k) { return (d != nil && k != nil && d[k] != nil); }")
		m.writeln("static inline void _ow_dict_remove(NSMutableDictionary *d, id k) { if (d != nil && k != nil) { [d removeObjectForKey:k]; } }")
		m.writeln("static inline _ow_tuple_opt_String_opt_NSError _ow_io_read_file(NSString *path) { if (!path || [path length] == 0) { NSError *e = [NSError errorWithDomain:@\"owift.io\" code:22 userInfo:@{NSLocalizedDescriptionKey: @\"empty or nil path\"}]; return (_ow_tuple_opt_String_opt_NSError){ ._0 = nil, ._1 = e }; } NSError * __autoreleasing err = nil; NSString *s = [NSString stringWithContentsOfFile:path encoding:NSUTF8StringEncoding error:&err]; return (_ow_tuple_opt_String_opt_NSError){ ._0 = s, ._1 = err }; }")
		m.writeln("static inline _ow_tuple_bool_opt_NSError _ow_io_write_file(NSString *path, NSString *text) { if (!path || [path length] == 0) { NSError *e = [NSError errorWithDomain:@\"owift.io\" code:22 userInfo:@{NSLocalizedDescriptionKey: @\"empty or nil path\"}]; return (_ow_tuple_bool_opt_NSError){ ._0 = NO, ._1 = e }; } NSError * __autoreleasing err = nil; BOOL ok = [(text ?: @\"\") writeToFile:path atomically:YES encoding:NSUTF8StringEncoding error:&err]; return (_ow_tuple_bool_opt_NSError){ ._0 = ok, ._1 = err }; }")
		m.writeln("static inline BOOL _ow_io_file_exists(NSString *path) { return (path != nil && [path length] > 0 && [[NSFileManager defaultManager] fileExistsAtPath:path]); }")
		m.writeln("")
	}

	// Emit private (non-exported) types and static prototypes first
	for _, d := range mod.File.Decls {
		g.emitPrivateDeclForward(m, mod, d)
	}
	g.emitMonomorphized(m, mod, false)

	// Emit implementations
	var entryMain *ast.FuncDecl
	for _, d := range mod.File.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && isEntry && fn.Name == "main" {
			entryMain = fn
			continue
		}
		g.emitImplDecl(m, mod, d)
	}

	// Emit C entry point main() wrapped in @autoreleasepool
	if entryMain != nil {
		m.writelnMapped(entryMain.Pos, diagnostic.OriginInternalBug, "int main(int argc, const char *argv[]) {")
		m.writeln("    (void)argc; (void)argv;")
		m.writeln("    @autoreleasepool {")
		localTypes := make(map[string]ast.TypeExpr)
		g.blockVars = collectClosureMutatedVars(entryMain.Body)
		g.inCMain = true
		g.emitBlockStmts(m, mod, entryMain.Body, "        ", localTypes)
		g.inCMain = false
		g.blockVars = nil
		m.writeln("    }")
		m.writeln("    return 0;")
		m.writeln("}")
	}

	return &GeneratedUnit{
		ModuleName: mod.Name,
		HeaderName: hdrName,
		SourceName: srcName,
		Header:     h.String(),
		Source:     m.String(),
	}
}

func (g *Generator) collectSyntheticTypes(mod *analyzer.ModuleInfo) {
	var visitType func(t ast.TypeExpr)
	visitType = func(t ast.TypeExpr) {
		if t == nil {
			return
		}
		switch n := t.(type) {
		case *ast.TupleType:
			for _, el := range n.Elems {
				visitType(el)
			}
			g.tupleDefs.Set(analyzer.TupleStructName(n, mod.Name), n)
		case *ast.OptionalType:
			visitType(n.Inner)
			if g.isValueType(mod, n.Inner) {
				g.optDefs.Set(analyzer.OptStructName(n.Inner, mod.Name), n.Inner)
			}
		case *ast.ArrayType:
			visitType(n.Elem)
		case *ast.CSliceType:
			visitType(n.Elem)
			g.csliceDefs.Set(analyzer.CSliceStructName(n.Elem, mod.Name), n.Elem)
		case *ast.CPtrType:
			visitType(n.Elem)
		case *ast.DictType:
			visitType(n.Key)
			visitType(n.Value)
		case *ast.FuncType:
			for _, p := range n.Params {
				visitType(p)
			}
			visitType(n.Return)
		}
	}

	var visitExpr func(e ast.Expr)
	visitExpr = func(e ast.Expr) {
		if e == nil {
			return
		}
		switch n := e.(type) {
		case *ast.CSliceInitExpr:
			visitType(n.Elem)
			g.csliceDefs.Set(analyzer.CSliceStructName(n.Elem, mod.Name), n.Elem)
			visitExpr(n.Ptr)
			visitExpr(n.Count)
		case *ast.UnaryExpr:
			visitExpr(n.Operand)
		case *ast.BinaryExpr:
			visitExpr(n.Left)
			visitExpr(n.Right)
		case *ast.CastExpr:
			visitType(n.Type)
			visitExpr(n.Expr)
		case *ast.CallExpr:
			visitExpr(n.Callee)
			for _, a := range n.Args {
				visitExpr(a.Value)
			}
		case *ast.TupleExpr:
			for _, el := range n.Elems {
				visitExpr(el)
			}
		case *ast.MemberExpr:
			visitExpr(n.Object)
		case *ast.IndexExpr:
			visitExpr(n.Object)
			visitExpr(n.Index)
		}
	}

	var visitStmt func(s ast.Stmt)
	visitStmt = func(s ast.Stmt) {
		if s == nil {
			return
		}
		switch n := s.(type) {
		case *ast.VarDecl:
			visitType(n.Type)
			visitExpr(n.Init)
		case *ast.AssignStmt:
			visitExpr(n.Target)
			visitExpr(n.Value)
		case *ast.ExprStmt:
			visitExpr(n.Expr)
		case *ast.ReturnStmt:
			visitExpr(n.Value)
		case *ast.BlockStmt:
			for _, st := range n.Stmts {
				visitStmt(st)
			}
		case *ast.IfStmt:
			visitStmt(n.Then)
			visitStmt(n.Else)
		case *ast.GuardStmt:
			visitExpr(n.Cond)
			visitExpr(n.GuardLetExpr)
			visitStmt(n.Else)
		case *ast.ForStmt:
			visitStmt(n.Body)
		case *ast.WhileStmt:
			visitStmt(n.Body)
		case *ast.SwitchStmt:
			visitExpr(n.Value)
			for _, sc := range n.Cases {
				for _, p := range sc.Patterns {
					visitExpr(p)
				}
				for _, st := range sc.Body {
					visitStmt(st)
				}
			}
		case *ast.DeferStmt:
			visitStmt(n.Body)
		}
	}

	for _, d := range mod.File.Decls {
		switch n := d.(type) {
		case *ast.FuncDecl:
			if len(n.TypeParams) > 0 {
				continue
			}
			for _, p := range n.Params {
				visitType(p.Type)
			}
			visitType(n.ReturnType)
			visitStmt(n.Body)
		case *ast.ExternFuncDecl:
			for _, p := range n.Params {
				visitType(p.Type)
			}
			visitType(n.ReturnType)
		case *ast.VarDecl:
			visitType(n.Type)
		case *ast.EnumDecl:
			for _, ec := range n.Cases {
				for _, pt := range ec.Payload {
					visitType(pt)
				}
			}
		case *ast.ObjectDecl:
			if len(n.TypeParams) > 0 {
				continue
			}
			for _, mem := range n.Members {
				if v, ok := mem.(*ast.VarDecl); ok {
					visitType(v.Type)
				} else if fn, ok := mem.(*ast.FuncDecl); ok {
					for _, p := range fn.Params {
						visitType(p.Type)
					}
					visitType(fn.ReturnType)
					visitStmt(fn.Body)
				}
			}
		case *ast.ClassDecl:
			for _, mem := range n.Members {
				if v, ok := mem.(*ast.VarDecl); ok {
					visitType(v.Type)
				} else if fn, ok := mem.(*ast.FuncDecl); ok {
					for _, p := range fn.Params {
						visitType(p.Type)
					}
					visitType(fn.ReturnType)
					visitStmt(fn.Body)
				}
			}
		}
	}
}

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
		w.writelnMapped(e.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("typedef NS_ENUM(%s, %s) {", rawC, mangled))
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
			}
			w.writeln(fmt.Sprintf("@property (nonatomic, %s) %s;", attr, g.cDecl(mod, mm.Type, SafeLocalIdent(mm.Name))))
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

func (g *Generator) emitBlockStmts(w *lineWriter, mod *analyzer.ModuleInfo, blk *ast.BlockStmt, indent string, localTypes map[string]ast.TypeExpr) {
	if blk == nil {
		return
	}
	for _, s := range blk.Stmts {
		g.emitStmt(w, mod, s, indent, localTypes)
	}
}

func (g *Generator) emitStmt(w *lineWriter, mod *analyzer.ModuleInfo, stmt ast.Stmt, indent string, localTypes map[string]ast.TypeExpr) {
	switch s := stmt.(type) {
	case *ast.VarDecl:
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

		// Mutable `var` collections use NSMutableArray / NSMutableDictionary
		isMutArr := false
		isMutDict := false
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
		}

		var declStr string
		if isMutArr {
			declStr = "NSMutableArray * " + name
		} else if isMutDict {
			declStr = "NSMutableDictionary * " + name
		} else if inferredType != nil {
			declStr = g.cDecl(mod, inferredType, name)
		} else {
			declStr = g.inferExprCType(mod, s.Init, localTypes) + " " + name
		}

		if s.Init != nil {
			initCode := g.emitExprExpected(mod, s.Init, s.Type, localTypes)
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
		} else {
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s%s%s;", indent, qual, declStr))
		}

	case *ast.TupleDestructDecl:
		tmpName := fmt.Sprintf("_ow_tup_%d", g.deferCounter)
		g.deferCounter++
		initType := g.inferExprType(mod, s.Init, localTypes)
		w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s__auto_type %s = %s;", indent, tmpName, g.emitExpr(mod, s.Init, localTypes)))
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
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s(%s).ptr[(%s)] %s %s;", indent, objCode, idxCode, s.Op.String(), valCode))
				return
			}
			if cpT, isCPtr := objT.(*ast.CPtrType); isCPtr {
				valCode := g.emitExprExpected(mod, s.Value, cpT.Elem, localTypes)
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s(%s)[(%s)] %s %s;", indent, objCode, idxCode, s.Op.String(), valCode))
				return
			}

			valCode := g.emitExpr(mod, s.Value, localTypes)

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
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s%s %s %s;", indent, g.emitExpr(mod, s.Target, localTypes), s.Op.String(), g.emitExprExpected(mod, s.Value, targetT, localTypes)))
		}

	case *ast.ExprStmt:
		w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%s%s;", indent, g.emitExpr(mod, s.Expr, localTypes)))

	case *ast.ReturnStmt:
		if s.Value != nil {
			if tup, ok := s.Value.(*ast.TupleExpr); ok && g.curRetCType != "" {
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sreturn (%s)%s;", indent, g.curRetCType, g.emitExprExpected(mod, tup, g.curRetType, localTypes)))
			} else {
				w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sreturn %s;", indent, g.emitExprExpected(mod, s.Value, g.curRetType, localTypes)))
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
			if opt, ok := exprT.(*ast.OptionalType); ok && g.isValueType(mod, opt.Inner) {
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
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sif (%s) {", indent, g.emitExpr(mod, s.Cond, localTypes)))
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
		}

	case *ast.GuardStmt:
		if s.GuardLetName != "" {
			tmp := SafeLocalIdent(s.GuardLetName)
			exprT := g.inferExprType(mod, s.GuardLetExpr, localTypes)
			if opt, ok := exprT.(*ast.OptionalType); ok && g.isValueType(mod, opt.Inner) {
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
			w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%sif (!(%s)) {", indent, g.emitExpr(mod, s.Cond, localTypes)))
			g.emitBlockStmts(w, mod, s.Else, indent+"    ", cloneLocalTypes(localTypes))
			w.writeln(indent + "}")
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
		w.writelnMapped(s.Pos, diagnostic.OriginInternalBug, fmt.Sprintf("%swhile (%s) {", indent, g.emitExpr(mod, s.Cond, localTypes)))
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

func (g *Generator) emitExpr(mod *analyzer.ModuleInfo, expr ast.Expr, localTypes map[string]ast.TypeExpr) string {
	return g.emitExprExpected(mod, expr, nil, localTypes)
}

func (g *Generator) emitExprExpected(mod *analyzer.ModuleInfo, expr ast.Expr, expected ast.TypeExpr, localTypes map[string]ast.TypeExpr) string {
	if expr == nil {
		return ""
	}
	if opt, ok := expected.(*ast.OptionalType); ok && g.isValueType(mod, opt.Inner) {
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
	case *ast.InterpStringExpr:
		return g.emitInterpString(mod, e, localTypes)
	case *ast.SelfExpr:
		if e.IsSuper {
			return "super"
		}
		return "self"
	case *ast.IdentExpr:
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
				if opt, ok := leftT.(*ast.OptionalType); ok && g.isValueType(mod, opt.Inner) {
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
			if !isNilExpr(e.Left) && !isNilExpr(e.Right) && (g.isStringExpr(mod, e.Left, localTypes) || g.isStringExpr(mod, e.Right, localTypes)) {
				return fmt.Sprintf("_ow_str_eq(%s, %s)", l, r)
			}
			return fmt.Sprintf("(%s == %s)", l, r)
		case token.NEQ:
			if !isNilExpr(e.Left) && !isNilExpr(e.Right) && (g.isStringExpr(mod, e.Left, localTypes) || g.isStringExpr(mod, e.Right, localTypes)) {
				return fmt.Sprintf("(!_ow_str_eq(%s, %s))", l, r)
			}
			return fmt.Sprintf("(%s != %s)", l, r)
		default:
			return fmt.Sprintf("(%s %s %s)", l, e.Op.String(), r)
		}

	case *ast.CastExpr:
		return fmt.Sprintf("((%s)(%s))", g.cType(mod, e.Type), g.emitExprExpected(mod, e.Expr, e.Type, localTypes))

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
			if _, isCSlice := objT.(*ast.CSliceType); isCSlice {
				return fmt.Sprintf("((%s).len)", g.emitExpr(mod, e.Object, localTypes))
			}
		}
		if e.Member == "ptr" {
			if _, isCSlice := g.inferExprType(mod, e.Object, localTypes).(*ast.CSliceType); isCSlice {
				return fmt.Sprintf("((%s).ptr)", g.emitExpr(mod, e.Object, localTypes))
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
			if opt, ok := innerT.(*ast.OptionalType); ok && g.isValueType(mod, opt.Inner) {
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

func (g *Generator) paramCDecl(mod *analyzer.ModuleInfo, p ast.Param) string {
	name := SafeLocalIdent(p.Name)
	if p.IsInout {
		return g.cType(mod, p.Type) + " * " + name
	}
	if p.IsVar {
		if _, isArr := p.Type.(*ast.ArrayType); isArr {
			return "NSMutableArray * " + name
		}
		if _, isDict := p.Type.(*ast.DictType); isDict {
			return "NSMutableDictionary * " + name
		}
	}
	return g.cDecl(mod, p.Type, name)
}

func (g *Generator) funcSignature(mod *analyzer.ModuleInfo, fn *ast.FuncDecl, isStatic bool) string {
	prefix := ""
	if isStatic {
		prefix = "static "
	}
	ret := g.cType(mod, fn.ReturnType)
	var params []string
	for _, p := range fn.Params {
		params = append(params, g.paramCDecl(mod, p))
	}
	paramStr := "void"
	if len(params) > 0 {
		paramStr = strings.Join(params, ", ")
	}
	return fmt.Sprintf("%s%s %s(%s)", prefix, ret, MangleSymbol(mod.Name, fn.Name), paramStr)
}

func (g *Generator) objectMethodSignature(mod *analyzer.ModuleInfo, objName string, fn *ast.FuncDecl, isStatic bool) string {
	prefix := ""
	if isStatic {
		prefix = "static "
	}
	ret := g.cType(mod, fn.ReturnType)
	selfType := MangleSymbol(mod.Name, objName)
	if fn.Mutating {
		selfType += " *"
	}
	params := []string{fmt.Sprintf("%s self", selfType)}
	for _, p := range fn.Params {
		params = append(params, g.paramCDecl(mod, p))
	}
	return fmt.Sprintf("%s%s %s_%s(%s)", prefix, ret, MangleSymbol(mod.Name, objName), fn.Name, strings.Join(params, ", "))
}

func (g *Generator) objcMethodHeader(mod *analyzer.ModuleInfo, fn *ast.FuncDecl) string {
	ret := g.cType(mod, fn.ReturnType)
	if len(fn.Params) == 0 {
		return fmt.Sprintf("- (%s)%s", ret, fn.Name)
	}
	var parts []string
	for i, p := range fn.Params {
		label := p.Label
		if i == 0 {
			label = fn.Name
		} else if label == "" {
			label = p.Name
		}
		pCType := g.cType(mod, p.Type)
		if p.IsInout {
			pCType += " *"
		}
		parts = append(parts, fmt.Sprintf("%s:(%s)%s", label, pCType, SafeLocalIdent(p.Name)))
	}
	return fmt.Sprintf("- (%s)%s", ret, strings.Join(parts, " "))
}

func (g *Generator) cType(mod *analyzer.ModuleInfo, t ast.TypeExpr) string {
	t = g.applySubst(t)
	if t == nil {
		return "void"
	}
	switch n := t.(type) {
	case *ast.NamedType:
		if len(n.TypeArgs) > 0 {
			targetMod := mod.Name
			if n.Module != "" {
				targetMod = n.Module
				if resolved, ok := mod.Aliases[n.Module]; ok {
					targetMod = resolved
				}
			}
			canonArgs := g.canonicalizeTypeArgs(mod, n.TypeArgs)
			return analyzer.MangleGenericSymbol(targetMod, n.Name, canonArgs)
		}
		canon := n.Name
		if c, ok := token.CanonicalSoftType(n.Name); ok {
			canon = c
		}
		switch canon {
		case "void":
			return "void"
		case "i8":
			return "int8_t"
		case "ui8":
			return "uint8_t"
		case "i16":
			return "int16_t"
		case "ui16":
			return "uint16_t"
		case "i32":
			return "int32_t"
		case "ui32":
			return "uint32_t"
		case "i64":
			return "int64_t"
		case "ui64":
			return "uint64_t"
		case "isize":
			return "NSInteger"
		case "usize":
			return "NSUInteger"
		case "f32":
			return "float"
		case "f64":
			return "double"
		case "bool":
			return "BOOL"
		case "String":
			return "NSString *"
		case "@cPtr":
			return "void *"
		case "@cStr":
			return "const char *"
		}
		if n.Module != "" {
			targetMod := n.Module
			if resolved, ok := mod.Aliases[n.Module]; ok {
				targetMod = resolved
			}
			mangled := MangleSymbol(targetMod, n.Name)
			if g.analysis != nil {
				if tMod, ok := g.analysis.Modules.Get(targetMod); ok {
					if sym, ok := tMod.Scope.Lookup(n.Name); ok {
						switch sym.Kind {
						case analyzer.SymObject, analyzer.SymEnum:
							return mangled
						case analyzer.SymClass:
							return mangled + " *"
						case analyzer.SymProtocol:
							return fmt.Sprintf("id<%s>", mangled)
						}
					}
				}
			}
			return mangled
		}
		if sym, ok := mod.Scope.Lookup(n.Name); ok {
			mangled := MangleSymbol(mod.Name, n.Name)
			switch sym.Kind {
			case analyzer.SymObject, analyzer.SymEnum:
				return mangled
			case analyzer.SymClass:
				return mangled + " *"
			case analyzer.SymProtocol:
				return fmt.Sprintf("id<%s>", mangled)
			}
		}
		// Cocoa protocol / struct / class fallback
		if g.Bridge != nil {
			if _, isProto := g.Bridge.Protocols[n.Name]; isProto {
				return fmt.Sprintf("id<%s>", n.Name)
			}
			if _, isStruct := g.Bridge.Structs[n.Name]; isStruct {
				return n.Name
			}
		}
		if n.Name == "NSRect" || n.Name == "NSPoint" || n.Name == "NSSize" {
			return n.Name
		}
		return n.Name + " *"

	case *ast.OptionalType:
		if g.isValueType(mod, n.Inner) {
			return analyzer.OptStructName(n.Inner, mod.Name)
		}
		return g.cType(mod, n.Inner)

	case *ast.ArrayType:
		return "NSArray *" // Type erasure (never NSArray<T>*)

	case *ast.CSliceType:
		return analyzer.CSliceStructName(n.Elem, mod.Name)

	case *ast.CPtrType:
		return g.cType(mod, n.Elem) + " *"

	case *ast.DictType:
		return "NSDictionary *" // Type erasure (never NSDictionary<K,V>*)

	case *ast.TupleType:
		return analyzer.TupleStructName(n, mod.Name)

	case *ast.FuncType:
		ret := g.cType(mod, n.Return)
		params := make([]string, len(n.Params))
		for i, p := range n.Params {
			params[i] = g.cType(mod, p)
		}
		pStr := "void"
		if len(params) > 0 {
			pStr = strings.Join(params, ", ")
		}
		if n.IsCFn {
			return fmt.Sprintf("%s (*)(%s)", ret, pStr)
		}
		return fmt.Sprintf("%s (^)(%s)", ret, pStr)
	}
	return "id"
}

func (g *Generator) cStructFieldType(mod *analyzer.ModuleInfo, t ast.TypeExpr) string {
	ct := g.cType(mod, t)
	if !g.isValueType(mod, t) && strings.HasSuffix(ct, "*") {
		return ct + " __strong"
	}
	return ct
}

func (g *Generator) isValueType(mod *analyzer.ModuleInfo, t ast.TypeExpr) bool {
	if _, isCSlice := t.(*ast.CSliceType); isCSlice {
		return true
	}
	if _, isCPtr := t.(*ast.CPtrType); isCPtr {
		return true
	}
	nt, ok := t.(*ast.NamedType)
	if !ok {
		return false
	}
	switch nt.Name {
	case "i8", "ui8", "i16", "ui16", "i32", "ui32", "i64", "ui64",
		"isize", "usize", "int", "uint", "f32", "f64", "float", "double",
		"bool", "void", "Void", "@cPtr", "@cStr", "NSRect", "NSPoint", "NSSize":
		return true
	}
	if sym, ok := mod.Scope.Lookup(nt.Name); ok {
		return sym.Kind == analyzer.SymObject || sym.Kind == analyzer.SymEnum
	}
	return false
}

func (g *Generator) isProtocolName(mod *analyzer.ModuleInfo, name string) bool {
	if name == "NSApplicationDelegate" {
		return true
	}
	if sym, ok := mod.Scope.Lookup(name); ok && sym.Kind == analyzer.SymProtocol {
		return true
	}
	return false
}

func isNilExpr(e ast.Expr) bool {
	_, ok := e.(*ast.NilLit)
	return ok
}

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
	case "indexOf":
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

func (g *Generator) resolveTaggedEnumType(mod *analyzer.ModuleInfo, t ast.TypeExpr) (*analyzer.ModuleInfo, *ast.EnumDecl, bool) {
	t = g.applySubst(t)
	if opt, ok := t.(*ast.OptionalType); ok {
		t = opt.Inner
	}
	nt, ok := t.(*ast.NamedType)
	if !ok {
		return nil, nil, false
	}
	lookupMod := mod
	if nt.Module != "" && g.analysis != nil {
		tModName := nt.Module
		if resolved, isAlias := mod.Aliases[nt.Module]; isAlias {
			tModName = resolved
		}
		if tm, ok := g.analysis.Modules.Get(tModName); ok {
			lookupMod = tm
		}
	}
	if lookupMod == nil {
		return nil, nil, false
	}
	if sym, found := lookupMod.Scope.Lookup(nt.Name); found && sym.Kind == analyzer.SymEnum {
		if ed, ok := sym.Decl.(*ast.EnumDecl); ok && ed.HasAssociatedValues() {
			return lookupMod, ed, true
		}
	}
	return nil, nil, false
}

func (g *Generator) resolveObjectType(mod *analyzer.ModuleInfo, t ast.TypeExpr) (string, *ast.ObjectDecl, bool) {
	if opt, ok := t.(*ast.OptionalType); ok {
		t = opt.Inner
	}
	nt, ok := t.(*ast.NamedType)
	if !ok {
		return "", nil, false
	}
	lookupMod := mod
	modName := mod.Name
	if nt.Module != "" && g.analysis != nil {
		tModName := nt.Module
		if resolved, isAlias := mod.Aliases[nt.Module]; isAlias {
			tModName = resolved
		}
		if tm, ok := g.analysis.Modules.Get(tModName); ok {
			lookupMod = tm
			modName = tModName
		}
	}
	if sym, found := lookupMod.Scope.Lookup(nt.Name); found && sym.Kind == analyzer.SymObject {
		if decl, ok := sym.Decl.(*ast.ObjectDecl); ok {
			return modName, decl, true
		}
	}
	return "", nil, false
}

func (g *Generator) emitObjectInitCall(mod *analyzer.ModuleInfo, objMod string, obj *ast.ObjectDecl, args []ast.CallArg, localTypes map[string]ast.TypeExpr) string {
	mangled := MangleSymbol(objMod, obj.Name)
	if len(args) == 0 {
		return fmt.Sprintf("(%s){ 0 }", mangled)
	}
	var fieldNames []string
	fieldTypes := make(map[string]ast.TypeExpr)
	for _, m := range obj.Members {
		if vd, ok := m.(*ast.VarDecl); ok {
			safeName := SafeLocalIdent(vd.Name)
			fieldNames = append(fieldNames, safeName)
			fieldTypes[safeName] = vd.Type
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

func (g *Generator) emitObjectMethodCall(mod *analyzer.ModuleInfo, obj ast.Expr, method string, args []ast.CallArg, localTypes map[string]ast.TypeExpr) (string, bool) {
	recvType := g.applySubst(g.inferExprType(mod, obj, localTypes))
	objMod, objDecl, ok := g.resolveObjectType(mod, recvType)
	if !ok {
		return "", false
	}
	var targetFn *ast.FuncDecl
	for _, m := range objDecl.Members {
		if fn, ok := m.(*ast.FuncDecl); ok && fn.Name == method {
			targetFn = fn
			break
		}
	}
	if targetFn == nil {
		return "", false
	}

	var typeArgs []ast.TypeExpr
	if opt, ok := recvType.(*ast.OptionalType); ok {
		recvType = opt.Inner
	}
	if nt, ok := recvType.(*ast.NamedType); ok && len(nt.TypeArgs) > 0 {
		typeArgs = nt.TypeArgs
	}
	var subst map[string]ast.TypeExpr
	if len(objDecl.TypeParams) > 0 && len(typeArgs) == len(objDecl.TypeParams) {
		subst = analyzer.BuildTypeSubst(objDecl.TypeParams, typeArgs)
	}

	recv := g.emitExpr(mod, obj, localTypes)
	_, isSelf := obj.(*ast.SelfExpr)
	objID, isObjID := obj.(*ast.IdentExpr)
	isInoutObj := isObjID && g.inoutVars != nil && g.inoutVars[objID.Name]
	var selfArg string
	if targetFn.Mutating {
		if isSelf && g.inMutatingObj {
			selfArg = "self"
		} else if isInoutObj {
			selfArg = SafeLocalIdent(objID.Name)
		} else {
			selfArg = fmt.Sprintf("&(%s)", recv)
		}
	} else {
		if isSelf && g.inMutatingObj {
			selfArg = "(*self)"
		} else if isInoutObj {
			selfArg = fmt.Sprintf("(*%s)", SafeLocalIdent(objID.Name))
		} else {
			selfArg = recv
		}
	}

	callArgs := make([]string, 0, 1+len(args))
	callArgs = append(callArgs, selfArg)
	for i, a := range args {
		var pType ast.TypeExpr
		if i < len(targetFn.Params) {
			pType = analyzer.SubstituteType(targetFn.Params[i].Type, subst)
		}
		callArgs = append(callArgs, g.emitExprExpected(mod, a.Value, pType, localTypes))
	}
	objSym := MangleSymbol(objMod, objDecl.Name)
	if len(objDecl.TypeParams) > 0 && len(typeArgs) == len(objDecl.TypeParams) {
		canonArgs := g.canonicalizeTypeArgs(mod, typeArgs)
		objSym = analyzer.MangleGenericSymbol(objMod, objDecl.Name, canonArgs)
	}
	fnSym := fmt.Sprintf("%s_%s", objSym, method)
	return fmt.Sprintf("%s(%s)", fnSym, strings.Join(callArgs, ", ")), true
}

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
	if len(userParams) == 0 && g.Bridge != nil && className != "" {
		if rc, err := g.Bridge.ResolveMethod(className, methodName, argLabelsOf(args), isClassCall); err == nil {
			segs := strings.Split(strings.TrimSuffix(rc.Selector, ":"), ":")
			if len(segs) == len(args) {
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

func isClosureType(t ast.TypeExpr) bool {
	if opt, ok := t.(*ast.OptionalType); ok {
		t = opt.Inner
	}
	ft, ok := t.(*ast.FuncType)
	return ok && !ft.IsCFn
}

func collectClosureMutatedVars(blk *ast.BlockStmt) map[string]bool {
	mutated := make(map[string]bool)
	var walkStmt func(s ast.Stmt, inClosure bool)
	var walkExpr func(e ast.Expr, inClosure bool)

	walkExpr = func(e ast.Expr, inClosure bool) {
		if e == nil {
			return
		}
		switch n := e.(type) {
		case *ast.ClosureExpr:
			walkStmt(n.Body, true)
		case *ast.UnaryExpr:
			walkExpr(n.Operand, inClosure)
		case *ast.BinaryExpr:
			walkExpr(n.Left, inClosure)
			walkExpr(n.Right, inClosure)
		case *ast.CastExpr:
			walkExpr(n.Expr, inClosure)
		case *ast.CallExpr:
			walkExpr(n.Callee, inClosure)
			for _, a := range n.Args {
				walkExpr(a.Value, inClosure)
			}
		case *ast.MemberExpr:
			walkExpr(n.Object, inClosure)
		case *ast.IndexExpr:
			walkExpr(n.Object, inClosure)
			walkExpr(n.Index, inClosure)
		case *ast.InterpStringExpr:
			for _, p := range n.Parts {
				walkExpr(p, inClosure)
			}
		case *ast.ArrayLit:
			for _, el := range n.Elems {
				walkExpr(el, inClosure)
			}
		case *ast.DictLit:
			for _, ent := range n.Entries {
				walkExpr(ent.Key, inClosure)
				walkExpr(ent.Value, inClosure)
			}
		}
	}

	walkStmt = func(s ast.Stmt, inClosure bool) {
		if s == nil {
			return
		}
		switch n := s.(type) {
		case *ast.BlockStmt:
			for _, st := range n.Stmts {
				walkStmt(st, inClosure)
			}
		case *ast.VarDecl:
			walkExpr(n.Init, inClosure)
		case *ast.AssignStmt:
			if inClosure {
				if id, ok := n.Target.(*ast.IdentExpr); ok {
					mutated[id.Name] = true
				}
			}
			walkExpr(n.Target, inClosure)
			walkExpr(n.Value, inClosure)
		case *ast.ExprStmt:
			walkExpr(n.Expr, inClosure)
		case *ast.ReturnStmt:
			walkExpr(n.Value, inClosure)
		case *ast.IfStmt:
			walkExpr(n.Cond, inClosure)
			walkExpr(n.IfLetExpr, inClosure)
			walkStmt(n.Then, inClosure)
			walkStmt(n.Else, inClosure)
		case *ast.GuardStmt:
			walkExpr(n.Cond, inClosure)
			walkExpr(n.GuardLetExpr, inClosure)
			walkStmt(n.Else, inClosure)
		case *ast.ForStmt:
			walkExpr(n.Iter, inClosure)
			walkStmt(n.Body, inClosure)
		case *ast.WhileStmt:
			walkExpr(n.Cond, inClosure)
			walkStmt(n.Body, inClosure)
		case *ast.SwitchStmt:
			walkExpr(n.Value, inClosure)
			for _, sc := range n.Cases {
				for _, p := range sc.Patterns {
					walkExpr(p, inClosure)
				}
				for _, st := range sc.Body {
					walkStmt(st, inClosure)
				}
			}
		case *ast.DeferStmt:
			walkStmt(n.Body, true)
		}
	}

	walkStmt(blk, false)
	return mutated
}

func (g *Generator) cDecl(mod *analyzer.ModuleInfo, t ast.TypeExpr, name string) string {
	if opt, ok := t.(*ast.OptionalType); ok {
		if _, isFt := opt.Inner.(*ast.FuncType); isFt {
			t = opt.Inner
		}
	}
	if ft, ok := t.(*ast.FuncType); ok {
		ret := g.cType(mod, ft.Return)
		params := make([]string, len(ft.Params))
		for i, p := range ft.Params {
			params[i] = g.cType(mod, p)
		}
		pStr := "void"
		if len(params) > 0 {
			pStr = strings.Join(params, ", ")
		}
		if ft.IsCFn {
			return fmt.Sprintf("%s (*%s)(%s)", ret, name, pStr)
		}
		return fmt.Sprintf("%s (^%s)(%s)", ret, name, pStr)
	}
	return fmt.Sprintf("%s %s", g.cType(mod, t), name)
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
		}
	}
	return "", false
}

func cloneLocalTypes(src map[string]ast.TypeExpr) map[string]ast.TypeExpr {
	dst := make(map[string]ast.TypeExpr, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func (g *Generator) inferExprType(mod *analyzer.ModuleInfo, expr ast.Expr, localTypes map[string]ast.TypeExpr) ast.TypeExpr {
	if expr == nil {
		return nil
	}
	switch e := expr.(type) {
	case *ast.IntLit:
		return &ast.NamedType{Name: "i64"}
	case *ast.FloatLit:
		return &ast.NamedType{Name: "f64"}
	case *ast.BoolLit:
		return &ast.NamedType{Name: "bool"}
	case *ast.StringLit, *ast.InterpStringExpr:
		return &ast.NamedType{Name: "String"}
	case *ast.CastExpr:
		return e.Type
	case *ast.UnaryExpr:
		if e.Op == token.BANG {
			return &ast.NamedType{Name: "bool"}
		}
		if e.Op == token.AMP {
			opT := g.inferExprType(mod, e.Operand, localTypes)
			if opT != nil {
				return &ast.CPtrType{Elem: opT}
			}
		}
		if e.Op == token.STAR {
			opT := g.inferExprType(mod, e.Operand, localTypes)
			if pt, ok := opT.(*ast.CPtrType); ok {
				return pt.Elem
			}
		}
		return g.inferExprType(mod, e.Operand, localTypes)
	case *ast.ArrayLit:
		if len(e.Elems) > 0 {
			return &ast.ArrayType{Elem: g.inferExprType(mod, e.Elems[0], localTypes)}
		}
		return &ast.ArrayType{}
	case *ast.DictLit:
		return &ast.DictType{Key: e.KeyType, Value: e.ValueType}
	case *ast.ClosureExpr:
		paramTypes := make([]ast.TypeExpr, len(e.Params))
		for i, p := range e.Params {
			paramTypes[i] = p.Type
		}
		return &ast.FuncType{Params: paramTypes, Return: e.ReturnType}
	case *ast.IdentExpr:
		if localTypes != nil {
			if t, ok := localTypes[e.Name]; ok {
				return t
			}
		}
		if g.Bridge != nil {
			if ct, ok := g.Bridge.Constants[e.Name]; ok {
				return &ast.NamedType{Name: ct}
			}
		}
		if sym, ok := mod.Scope.Lookup(e.Name); ok {
			return sym.Type
		}
	case *ast.SelfExpr:
		if !e.IsSuper && localTypes != nil {
			if t, ok := localTypes["self"]; ok {
				return t
			}
		}
	case *ast.CSliceInitExpr:
		return &ast.CSliceType{Pos: e.Pos, Elem: e.Elem}
	case *ast.IndexExpr:
		return g.indexedElemType(mod, e, localTypes)
	case *ast.MemberExpr:
		if id, ok := e.Object.(*ast.IdentExpr); ok {
			if sym, found := mod.Scope.Lookup(id.Name); found && sym.Kind == analyzer.SymEnum {
				return &ast.NamedType{Name: id.Name}
			}
		}
		if outerMem, ok := e.Object.(*ast.MemberExpr); ok {
			if modID, ok := outerMem.Object.(*ast.IdentExpr); ok && g.analysis != nil {
				tModName := modID.Name
				if resolved, isAlias := mod.Aliases[modID.Name]; isAlias {
					tModName = resolved
				}
				if targetMod, ok := g.analysis.Modules.Get(tModName); ok {
					if sym, found := targetMod.Scope.Lookup(outerMem.Member); found && sym.Kind == analyzer.SymEnum {
						return &ast.NamedType{Module: tModName, Name: outerMem.Member}
					}
				}
			}
		}
		if e.Member == "count" {
			objT := g.inferExprType(mod, e.Object, localTypes)
			if _, isArr := objT.(*ast.ArrayType); isArr {
				return &ast.NamedType{Name: "usize"}
			}
			if _, isDict := objT.(*ast.DictType); isDict {
				return &ast.NamedType{Name: "usize"}
			}
			if _, isCSlice := objT.(*ast.CSliceType); isCSlice {
				return &ast.NamedType{Name: "i64"}
			}
		}
		if e.Member == "ptr" {
			if cs, isCSlice := g.inferExprType(mod, e.Object, localTypes).(*ast.CSliceType); isCSlice {
				return &ast.CPtrType{Pos: e.Pos, Elem: cs.Elem}
			}
		}
		objT := g.inferExprType(mod, e.Object, localTypes)
		if opt, ok := objT.(*ast.OptionalType); ok {
			objT = opt.Inner
		}
		if tt, ok := objT.(*ast.TupleType); ok && strings.HasPrefix(e.Member, "_") {
			if idx, err := strconv.Atoi(e.Member[1:]); err == nil && idx >= 0 && idx < len(tt.Elems) {
				return tt.Elems[idx]
			}
		}
		if nt, ok := objT.(*ast.NamedType); ok {
			lookupMod := mod
			if nt.Module != "" && g.analysis != nil {
				tModName := nt.Module
				if resolved, ok := mod.Aliases[nt.Module]; ok {
					tModName = resolved
				}
				if tm, ok := g.analysis.Modules.Get(tModName); ok {
					lookupMod = tm
				}
			}
			if sym, found := lookupMod.Scope.Lookup(nt.Name); found {
				switch decl := sym.Decl.(type) {
				case *ast.ClassDecl:
					for _, mem := range decl.Members {
						if vd, ok := mem.(*ast.VarDecl); ok && vd.Name == e.Member {
							return vd.Type
						}
					}
				case *ast.ObjectDecl:
					var subst map[string]ast.TypeExpr
					if len(decl.TypeParams) > 0 && len(nt.TypeArgs) == len(decl.TypeParams) {
						subst = analyzer.BuildTypeSubst(decl.TypeParams, nt.TypeArgs)
					}
					for _, mem := range decl.Members {
						if vd, ok := mem.(*ast.VarDecl); ok && vd.Name == e.Member {
							return g.applySubst(analyzer.SubstituteType(vd.Type, subst))
						}
					}
				}
			}
		}
	case *ast.CallExpr:
		switch cal := e.Callee.(type) {
		case *ast.IdentExpr:
			switch cal.Name {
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
			case "nowMs":
				if _, shadowed := mod.Scope.Lookup(cal.Name); !shadowed {
					return &ast.NamedType{Name: "i64"}
				}
			case "sleepMs":
				if _, shadowed := mod.Scope.Lookup(cal.Name); !shadowed {
					return &ast.NamedType{Name: "void"}
				}
			case "abs":
				if _, shadowed := mod.Scope.Lookup(cal.Name); !shadowed && len(e.Args) == 1 {
					if t := g.inferExprType(mod, e.Args[0].Value, localTypes); t != nil {
						return t
					}
					return &ast.NamedType{Name: "i64"}
				}
			case "min", "max":
				if _, shadowed := mod.Scope.Lookup(cal.Name); !shadowed && len(e.Args) == 2 {
					return promoteNumericTypes(
						g.inferExprType(mod, e.Args[0].Value, localTypes),
						g.inferExprType(mod, e.Args[1].Value, localTypes),
					)
				}
			case "clamp":
				if _, shadowed := mod.Scope.Lookup(cal.Name); !shadowed && len(e.Args) == 3 {
					ab := promoteNumericTypes(
						g.inferExprType(mod, e.Args[0].Value, localTypes),
						g.inferExprType(mod, e.Args[1].Value, localTypes),
					)
					return promoteNumericTypes(ab, g.inferExprType(mod, e.Args[2].Value, localTypes))
				}
			}
			if localTypes != nil {
				if lt, ok := localTypes[cal.Name]; ok {
					if ft, ok := lt.(*ast.FuncType); ok {
						return ft.Return
					}
				}
			}
			if g.isCocoaClass(cal.Name) {
				return &ast.NamedType{Name: cal.Name}
			}
			if g.Bridge != nil {
				if fnInfo, ok := g.Bridge.Functions[cal.Name]; ok {
					return &ast.NamedType{Name: fnInfo.ReturnType}
				}
			}
			if sym, ok := mod.Scope.Lookup(cal.Name); ok {
				if sym.Kind == analyzer.SymClass {
					return &ast.NamedType{Name: cal.Name}
				}
				if sym.Kind == analyzer.SymObject {
					if objDecl, ok := sym.Decl.(*ast.ObjectDecl); ok && len(objDecl.TypeParams) > 0 {
						return &ast.NamedType{Name: cal.Name, TypeArgs: g.callTypeArgs(mod, e)}
					}
					return &ast.NamedType{Name: cal.Name}
				}
				if fnDecl, ok := sym.Decl.(*ast.FuncDecl); ok && len(fnDecl.TypeParams) > 0 {
					if tArgs := g.callTypeArgs(mod, e); len(tArgs) == len(fnDecl.TypeParams) {
						return g.applySubst(analyzer.SubstituteType(sym.Type, analyzer.BuildTypeSubst(fnDecl.TypeParams, tArgs)))
					}
				}
				return g.applySubst(sym.Type)
			}
		case *ast.MemberExpr:
			switch ct := g.inferExprType(mod, cal.Object, localTypes).(type) {
			case *ast.ArrayType:
				switch cal.Member {
				case "isEmpty", "contains":
					return &ast.NamedType{Name: "bool"}
				case "first", "last", "pop":
					return ct.Elem
				case "join":
					return &ast.NamedType{Name: "String"}
				case "append", "removeAt", "insert", "clear":
					return &ast.NamedType{Name: "void"}
				}
			case *ast.DictType:
				switch cal.Member {
				case "isEmpty", "has":
					return &ast.NamedType{Name: "bool"}
				case "keys":
					return &ast.ArrayType{Elem: ct.Key}
				case "values":
					return &ast.ArrayType{Elem: ct.Value}
				case "remove", "clear":
					return &ast.NamedType{Name: "void"}
				}
			}
			if objID, ok := cal.Object.(*ast.IdentExpr); ok && g.analysis != nil {
				targetModName := objID.Name
				if resolved, isAlias := mod.Aliases[objID.Name]; isAlias {
					targetModName = resolved
				}
				if targetMod, ok := g.analysis.Modules.Get(targetModName); ok {
					if sym, ok := targetMod.Scope.Lookup(cal.Member); ok {
						if sym.Kind == analyzer.SymClass {
							return &ast.NamedType{Name: cal.Member, Module: targetModName}
						}
						if sym.Kind == analyzer.SymObject {
							if objDecl, ok := sym.Decl.(*ast.ObjectDecl); ok && len(objDecl.TypeParams) > 0 {
								return &ast.NamedType{Name: cal.Member, Module: targetModName, TypeArgs: g.callTypeArgs(mod, e)}
							}
							return &ast.NamedType{Name: cal.Member, Module: targetModName}
						}
						retT := g.qualifyTypeInModule(targetMod, targetModName, sym.Type)
						if fnDecl, ok := sym.Decl.(*ast.FuncDecl); ok && len(fnDecl.TypeParams) > 0 {
							if tArgs := g.callTypeArgs(mod, e); len(tArgs) == len(fnDecl.TypeParams) {
								return g.applySubst(analyzer.SubstituteType(retT, analyzer.BuildTypeSubst(fnDecl.TypeParams, tArgs)))
							}
						}
						return g.applySubst(retT)
					}
				}
				if sym, found := mod.Scope.Lookup(objID.Name); found && sym.Kind == analyzer.SymEnum {
					return &ast.NamedType{Name: objID.Name}
				}
				if g.isCocoaClass(objID.Name) && g.Bridge != nil {
					if rc, err := g.Bridge.ResolveMethod(objID.Name, cal.Member, argLabelsOf(e.Args), true); err == nil {
						return &ast.NamedType{Name: rc.Method.ReturnType}
					}
				}
			}
			if outerMem, ok := cal.Object.(*ast.MemberExpr); ok && g.analysis != nil {
				if modID, ok := outerMem.Object.(*ast.IdentExpr); ok {
					tModName := modID.Name
					if resolved, isAlias := mod.Aliases[modID.Name]; isAlias {
						tModName = resolved
					}
					if targetMod, ok := g.analysis.Modules.Get(tModName); ok {
						if sym, found := targetMod.Scope.Lookup(outerMem.Member); found && sym.Kind == analyzer.SymEnum {
							return &ast.NamedType{Module: tModName, Name: outerMem.Member}
						}
					}
				}
			}
			recvObjType := g.applySubst(g.inferExprType(mod, cal.Object, localTypes))
			if _, objDecl, ok := g.resolveObjectType(mod, recvObjType); ok {
				var subst map[string]ast.TypeExpr
				if opt, ok := recvObjType.(*ast.OptionalType); ok {
					recvObjType = opt.Inner
				}
				if nt, ok := recvObjType.(*ast.NamedType); ok && len(objDecl.TypeParams) > 0 && len(nt.TypeArgs) == len(objDecl.TypeParams) {
					subst = analyzer.BuildTypeSubst(objDecl.TypeParams, nt.TypeArgs)
				}
				for _, m := range objDecl.Members {
					if fn, ok := m.(*ast.FuncDecl); ok && fn.Name == cal.Member {
						return g.applySubst(analyzer.SubstituteType(fn.ReturnType, subst))
					}
				}
			}
			if recvClass, ok := g.objCReceiverClass(mod, cal.Object, localTypes); ok {
				if rt := g.lookupClassMethodReturnType(mod, recvClass, cal.Member); rt != nil {
					return rt
				}
				if g.Bridge != nil {
					if recvClass == "String" {
						if rt := stringMethodReturnType(cal.Member); rt != nil {
							return rt
						}
					}
					if rc, err := g.Bridge.ResolveMethod(recvClass, cal.Member, argLabelsOf(e.Args), false); err == nil {
						return &ast.NamedType{Name: rc.Method.ReturnType}
					}
				}
			}
		}
	case *ast.ForceUnwrapExpr:
		if innerT := g.inferExprType(mod, e.Expr, localTypes); innerT != nil {
			if opt, ok := innerT.(*ast.OptionalType); ok {
				return opt.Inner
			}
			return innerT
		}
	case *ast.BinaryExpr:
		switch e.Op {
		case token.EQ, token.NEQ, token.LT, token.LTE, token.GT, token.GTE, token.AND_AND, token.OR_OR:
			return &ast.NamedType{Name: "bool"}
		case token.COALESCE:
			if lt := g.inferExprType(mod, e.Left, localTypes); lt != nil {
				if opt, ok := lt.(*ast.OptionalType); ok {
					return opt.Inner
				}
				return lt
			}
			return g.inferExprType(mod, e.Right, localTypes)
		}
		if lt := g.inferExprType(mod, e.Left, localTypes); lt != nil {
			return lt
		}
		return g.inferExprType(mod, e.Right, localTypes)
	}
	return nil
}

// qualifyTypeInModule attaches targetModName to unqualified NamedTypes defined in targetMod,
// so cross-module Optional/Array/Dict/Tuple return types preserve their owning module for codegen.
func (g *Generator) qualifyTypeInModule(targetMod *analyzer.ModuleInfo, targetModName string, t ast.TypeExpr) ast.TypeExpr {
	if t == nil || targetMod == nil {
		return t
	}
	switch ty := t.(type) {
	case *ast.NamedType:
		if ty.Module == "" {
			if _, inTarget := targetMod.Scope.Lookup(ty.Name); inTarget {
				return &ast.NamedType{Pos: ty.Pos, Module: targetModName, Name: ty.Name}
			}
		}
		return ty
	case *ast.OptionalType:
		return &ast.OptionalType{Pos: ty.Pos, Inner: g.qualifyTypeInModule(targetMod, targetModName, ty.Inner)}
	case *ast.ArrayType:
		return &ast.ArrayType{Pos: ty.Pos, Elem: g.qualifyTypeInModule(targetMod, targetModName, ty.Elem)}
	case *ast.DictType:
		return &ast.DictType{
			Pos:   ty.Pos,
			Key:   g.qualifyTypeInModule(targetMod, targetModName, ty.Key),
			Value: g.qualifyTypeInModule(targetMod, targetModName, ty.Value),
		}
	case *ast.TupleType:
		elems := make([]ast.TypeExpr, len(ty.Elems))
		for i, el := range ty.Elems {
			elems[i] = g.qualifyTypeInModule(targetMod, targetModName, el)
		}
		return &ast.TupleType{Pos: ty.Pos, Elems: elems}
	}
	return t
}

func (g *Generator) lookupClassMethodReturnType(mod *analyzer.ModuleInfo, recvClass, methodName string) ast.TypeExpr {
	lookupMod := mod
	modName := ""
	className := recvClass
	if dot := strings.IndexByte(recvClass, '.'); dot >= 0 && g.analysis != nil {
		modName = recvClass[:dot]
		className = recvClass[dot+1:]
		if tm, ok := g.analysis.Modules.Get(modName); ok {
			lookupMod = tm
		}
	}
	if lookupMod == nil {
		return nil
	}
	sym, found := lookupMod.Scope.Lookup(className)
	if !found || sym.Kind != analyzer.SymClass {
		return nil
	}
	cls, ok := sym.Decl.(*ast.ClassDecl)
	if !ok {
		return nil
	}
	for _, m := range cls.Members {
		if fn, ok := m.(*ast.FuncDecl); ok && fn.Name == methodName {
			if modName != "" {
				return g.qualifyTypeInModule(lookupMod, modName, fn.ReturnType)
			}
			return fn.ReturnType
		}
	}
	return nil
}

func (g *Generator) inferExprCType(mod *analyzer.ModuleInfo, expr ast.Expr, localTypes map[string]ast.TypeExpr) string {
	switch expr.(type) {
	case *ast.IntLit:
		return "int64_t"
	case *ast.FloatLit:
		return "double"
	case *ast.BoolLit:
		return "BOOL"
	case *ast.StringLit, *ast.InterpStringExpr:
		return "NSString *"
	case *ast.ArrayLit:
		return "NSArray *"
	case *ast.DictLit:
		return "NSDictionary *"
	default:
		return "__auto_type"
	}
}

func (g *Generator) moduleUsesStrings(mod *analyzer.ModuleInfo) bool {
	for _, d := range mod.File.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && !fn.NoARC {
			return true
		}
		if _, ok := d.(*ast.ClassDecl); ok {
			return true
		}
	}
	return false
}

func (g *Generator) moduleHasDefer(mod *analyzer.ModuleInfo) bool {
	var has func(s ast.Stmt) bool
	has = func(s ast.Stmt) bool {
		if s == nil {
			return false
		}
		switch n := s.(type) {
		case *ast.DeferStmt:
			return true
		case *ast.BlockStmt:
			for _, st := range n.Stmts {
				if has(st) {
					return true
				}
			}
		case *ast.IfStmt:
			return has(n.Then) || has(n.Else)
		case *ast.GuardStmt:
			return has(n.Else)
		case *ast.ForStmt:
			return has(n.Body)
		case *ast.WhileStmt:
			return has(n.Body)
		case *ast.SwitchStmt:
			for _, sc := range n.Cases {
				for _, st := range sc.Body {
					if has(st) {
						return true
					}
				}
			}
		}
		return false
	}
	for _, d := range mod.File.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && has(fn.Body) {
			return true
		}
	}
	return false
}

func (g *Generator) emitAbsCall(mod *analyzer.ModuleInfo, argExpr ast.Expr, xCode string, localTypes map[string]ast.TypeExpr) string {
	t := g.inferExprType(mod, argExpr, localTypes)
	if nt, ok := t.(*ast.NamedType); ok {
		canon := nt.Name
		if c, ok := token.CanonicalSoftType(nt.Name); ok {
			canon = c
		}
		switch canon {
		case "f32":
			return fmt.Sprintf("fabsf(%s)", xCode)
		case "f64":
			return fmt.Sprintf("fabs(%s)", xCode)
		case "ui8", "ui16", "ui32", "ui64", "usize":
			return fmt.Sprintf("(%s)", xCode)
		case "i8", "i16", "i32":
			return fmt.Sprintf("_ow_abs_i32((int32_t)(%s))", xCode)
		case "i64", "isize":
			return fmt.Sprintf("_ow_abs_i64((int64_t)(%s))", xCode)
		}
	}
	idNum := g.deferCounter
	g.deferCounter++
	return fmt.Sprintf("({ __auto_type _ow_v_%d = (%s); _ow_v_%d < 0 ? -_ow_v_%d : _ow_v_%d; })", idNum, xCode, idNum, idNum, idNum)
}

func promoteNumericTypes(a, b ast.TypeExpr) ast.TypeExpr {
	canonName := func(t ast.TypeExpr) string {
		if nt, ok := t.(*ast.NamedType); ok {
			if c, ok := token.CanonicalSoftType(nt.Name); ok {
				return c
			}
			return nt.Name
		}
		return ""
	}
	an, bn := canonName(a), canonName(b)
	if an == "f64" || bn == "f64" {
		return &ast.NamedType{Name: "f64"}
	}
	if an == "f32" || bn == "f32" {
		return &ast.NamedType{Name: "f32"}
	}
	if an == "ui64" || bn == "ui64" {
		return &ast.NamedType{Name: "ui64"}
	}
	if an == "i64" || bn == "i64" {
		return &ast.NamedType{Name: "i64"}
	}
	if a != nil {
		return a
	}
	if b != nil {
		return b
	}
	return &ast.NamedType{Name: "i64"}
}
