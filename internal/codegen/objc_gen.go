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
	carrayDefs   *util.OrderedMap[string, *ast.CArrayType]
	deferCounter int
	curRetCType   string
	curRetType    ast.TypeExpr
	blockVars     map[string]bool
	inoutVars     map[string]bool
	inCMain         bool
	inMutatingObj   bool
	TestMode        bool
	typeSubst       map[string]ast.TypeExpr
	tryHoists       []string
	narrowedValOpts map[string]string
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
	b.WriteString("#ifdef OWIFT_RT_GUARD\n__thread int _ow_noarc_depth = 0;\n#endif\n\n")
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
		carrayDefs: util.NewOrderedMap[string, *ast.CArrayType](),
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
	g.carrayDefs = util.NewOrderedMap[string, *ast.CArrayType]()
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
	h.writeln("#include <string.h>")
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

	// Emit fixed-size C stack array structs (guarded against multi-header redefinition)
	g.carrayDefs.Range(func(name string, ca *ast.CArrayType) bool {
		guard := "_OW_TYPE_" + name
		h.writeln(fmt.Sprintf("#ifndef %s", guard))
		h.writeln(fmt.Sprintf("#define %s", guard))
		h.writeln(fmt.Sprintf("typedef struct { %s data[%d]; } %s;", g.cType(mod, ca.Elem), ca.Len, name))
		h.writeln("#endif")
		return true
	})

	// Emit ARC field qualifier macro for Clang compatibility:
	// - Apple Clang 11+ / LLVM Clang 8+ (__has_feature(objc_arc_fields)): __strong
	// - Older Clang (e.g. macOS 10.13 High Sierra): __unsafe_unretained
	h.writeln("#ifndef _OW_ARC_FIELD")
	h.writeln("#if defined(__clang__) && __has_feature(objc_arc_fields)")
	h.writeln("#define _OW_ARC_FIELD __strong")
	h.writeln("#else")
	h.writeln("#define _OW_ARC_FIELD __unsafe_unretained")
	h.writeln("#endif")
	h.writeln("#endif")
	h.writeln("")

	// Emit tuple C structs (_0, _1, ... with _OW_ARC_FIELD for ARC fields)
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
	if g.optDefs.Len() > 0 || g.csliceDefs.Len() > 0 || g.carrayDefs.Len() > 0 || g.tupleDefs.Len() > 0 {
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
	m.writeln("#ifdef OWIFT_RT_GUARD")
	if isEntry {
		m.writeln("__thread int _ow_noarc_depth = 0;")
	} else {
		m.writeln("extern __thread int _ow_noarc_depth;")
	}
	m.writeln("static inline void _ow_rt_dec(int *p) { (void)p; if (_ow_noarc_depth > 0) _ow_noarc_depth--; }")
	m.writeln("static inline void _ow_rt_check(const char *op) { if (_ow_noarc_depth > 0) { fprintf(stderr, \"owift fatal: forbidden '%s' called inside @noarc context\\n\", op); abort(); } }")
	m.writeln("#define OWIFT_NOARC_ENTER() __attribute__((cleanup(_ow_rt_dec))) int _ow_rt_tok = (++_ow_noarc_depth)")
	m.writeln("#else")
	m.writeln("#define OWIFT_NOARC_ENTER() ((void)0)")
	m.writeln("#define _ow_rt_check(op) ((void)0)")
	m.writeln("#endif")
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
		m.writeln("static inline NSString * _ow_str_concat(NSString *a, NSString *b) { _ow_rt_check(\"string concat\"); return [(a ?: @\"\") stringByAppendingString:(b ?: @\"\")]; }")
		m.writeln("static inline BOOL _ow_str_eq(NSString *a, NSString *b) { return (a == b) || (a != nil && b != nil && [a isEqualToString:b]); }")
		m.writeln("static inline NSString * _ow_str_slice(NSString *s, NSInteger start, NSInteger len) { if (!s || len <= 0) return @\"\"; NSInteger n = (NSInteger)[s length]; if (start < 0) { len += start; start = 0; } if (start >= n || len <= 0) return @\"\"; if (start + len > n) len = n - start; return [s substringWithRange:NSMakeRange((NSUInteger)start, (NSUInteger)len)]; }")
		m.writeln("static inline NSString * _ow_str_sub_from(NSString *s, NSInteger idx) { if (!s) return @\"\"; NSInteger n = (NSInteger)[s length]; if (idx <= 0) return s; if (idx >= n) return @\"\"; return [s substringFromIndex:(NSUInteger)idx]; }")
		m.writeln("static inline NSString * _ow_str_sub_to(NSString *s, NSInteger idx) { if (!s || idx <= 0) return @\"\"; NSInteger n = (NSInteger)[s length]; if (idx >= n) return s; return [s substringToIndex:(NSUInteger)idx]; }")
		m.writeln("static inline NSString * _ow_str_replace(NSString *s, NSString *oldS, NSString *newS) { if (!s) return @\"\"; if (!oldS || [oldS length] == 0) return s; return [s stringByReplacingOccurrencesOfString:oldS withString:(newS ?: @\"\")]; }")
		m.writeln("static inline NSArray * _ow_str_split(NSString *s, NSString *sep) { if (!s) return @[]; if (!sep || [sep length] == 0) return @[s]; return [s componentsSeparatedByString:sep]; }")
		m.writeln("static inline BOOL _ow_str_contains(NSString *s, NSString *sub) { return (s != nil && sub != nil && [sub length] > 0 && [s rangeOfString:sub].location != NSNotFound); }")
		m.writeln("static inline int64_t _ow_str_index_of(NSString *s, NSString *sub) { if (!s || !sub || [sub length] == 0) return -1; NSRange r = [s rangeOfString:sub]; return r.location == NSNotFound ? (int64_t)-1 : (int64_t)r.location; }")
		m.writeln("static inline int64_t _ow_str_char_code_at(NSString *s, NSInteger i) { return (s != nil && i >= 0 && i < (NSInteger)[s length]) ? (int64_t)[s characterAtIndex:(NSUInteger)i] : -1; }")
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
		m.writeln("static inline _ow_tuple_opt_String_opt_NSError _ow_io_read_file(NSString *path) { _ow_rt_check(\"readFile\"); if (!path || [path length] == 0) { NSError *e = [NSError errorWithDomain:@\"owift.io\" code:22 userInfo:@{NSLocalizedDescriptionKey: @\"empty or nil path\"}]; return (_ow_tuple_opt_String_opt_NSError){ ._0 = nil, ._1 = e }; } NSError * __autoreleasing err = nil; NSString *s = [NSString stringWithContentsOfFile:path encoding:NSUTF8StringEncoding error:&err]; return (_ow_tuple_opt_String_opt_NSError){ ._0 = s, ._1 = err }; }")
		m.writeln("static inline _ow_tuple_bool_opt_NSError _ow_io_write_file(NSString *path, NSString *text) { _ow_rt_check(\"writeFile\"); if (!path || [path length] == 0) { NSError *e = [NSError errorWithDomain:@\"owift.io\" code:22 userInfo:@{NSLocalizedDescriptionKey: @\"empty or nil path\"}]; return (_ow_tuple_bool_opt_NSError){ ._0 = NO, ._1 = e }; } NSError * __autoreleasing err = nil; BOOL ok = [(text ?: @\"\") writeToFile:path atomically:YES encoding:NSUTF8StringEncoding error:&err]; return (_ow_tuple_bool_opt_NSError){ ._0 = ok, ._1 = err }; }")
		m.writeln("static inline BOOL _ow_io_file_exists(NSString *path) { return (path != nil && [path length] > 0 && [[NSFileManager defaultManager] fileExistsAtPath:path]); }")
		m.writeln("static inline BOOL _ow_io_is_dir(NSString *path) { if (!path || [path length] == 0) return NO; BOOL dirFlag = NO; BOOL ex = [[NSFileManager defaultManager] fileExistsAtPath:path isDirectory:&dirFlag]; return (ex && dirFlag); }")
		m.writeln("static inline BOOL _ow_io_is_file(NSString *path) { if (!path || [path length] == 0) return NO; BOOL dirFlag = NO; BOOL ex = [[NSFileManager defaultManager] fileExistsAtPath:path isDirectory:&dirFlag]; return (ex && !dirFlag); }")
		m.writeln("static inline NSError * _ow_make_error(NSString *domain, int64_t code, NSString *msg) { return [NSError errorWithDomain:(domain ?: @\"owift\") code:(NSInteger)code userInfo:@{NSLocalizedDescriptionKey: (msg ?: @\"\")}]; }")
		m.writeln("static inline NSString * _ow_str_from_cp(int64_t cp) { if (cp < 0 || cp > 0x10FFFF || (cp >= 0xD800 && cp <= 0xDFFF)) return @\"\"; uint32_t u = (uint32_t)cp; return [[NSString alloc] initWithBytes:&u length:4 encoding:NSUTF32LittleEndianStringEncoding] ?: @\"\"; }")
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
			if g.isTaggedOptional(mod, n.Inner) {
				g.optDefs.Set(analyzer.OptStructName(n.Inner, mod.Name), n.Inner)
			}
		case *ast.ArrayType:
			visitType(n.Elem)
		case *ast.CSliceType:
			visitType(n.Elem)
			g.csliceDefs.Set(analyzer.CSliceStructName(n.Elem, mod.Name), n.Elem)
		case *ast.CArrayType:
			visitType(n.Elem)
			g.carrayDefs.Set(analyzer.CArrayStructName(n.Elem, n.Len, mod.Name), n)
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
	symName := MangleSymbol(mod.Name, fn.Name)
	if fn.ExportName != "" {
		symName = fn.ExportName
	}
	return fmt.Sprintf("%s%s %s(%s)", prefix, ret, symName, paramStr)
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
		if n.Name == "Set" && n.Module == "" {
			return "NSSet *"
		}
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
		if strings.HasPrefix(n.Name, "Dict<") {
			return "NSDictionary *"
		}
		if strings.HasPrefix(n.Name, "[") && (strings.HasSuffix(n.Name, "]") || strings.HasSuffix(n.Name, "]?")) {
			return "NSArray *"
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
		if g.isTaggedOptional(mod, n.Inner) {
			return analyzer.OptStructName(n.Inner, mod.Name)
		}
		return g.cType(mod, n.Inner)

	case *ast.ArrayType:
		return "NSArray *" // Type erasure (never NSArray<T>*)

	case *ast.CSliceType:
		return analyzer.CSliceStructName(n.Elem, mod.Name)

	case *ast.CArrayType:
		return analyzer.CArrayStructName(n.Elem, n.Len, mod.Name)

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
		return ct + " _OW_ARC_FIELD"
	}
	return ct
}

// isTaggedOptional reports whether `inner?` uses a tagged `{has_value, value}`
// struct instead of native pointer nullability (Obj-C objects and `@cPtr<T>`).
func (g *Generator) isTaggedOptional(mod *analyzer.ModuleInfo, inner ast.TypeExpr) bool {
	if _, isCPtr := inner.(*ast.CPtrType); isCPtr {
		return false
	}
	if nt, isNamed := inner.(*ast.NamedType); isNamed && (nt.Name == "@cPtr" || nt.Name == "@cStr") {
		return false
	}
	return g.isValueType(mod, inner)
}

func (g *Generator) isValueType(mod *analyzer.ModuleInfo, t ast.TypeExpr) bool {
	if _, isCSlice := t.(*ast.CSliceType); isCSlice {
		return true
	}
	if _, isCArray := t.(*ast.CArrayType); isCArray {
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
	case *ast.ByteStringLit:
		return &ast.NamedType{Name: "@cStr"}
	case *ast.BitcastExpr:
		return e.Type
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
			if nt, isNamed := objT.(*ast.NamedType); isNamed && nt.Name == "Set" {
				return &ast.NamedType{Name: "usize"}
			}
			if _, isCSlice := objT.(*ast.CSliceType); isCSlice {
				return &ast.NamedType{Name: "i64"}
			}
			if _, isCArray := objT.(*ast.CArrayType); isCArray {
				return &ast.NamedType{Name: "i64"}
			}
		}
		if e.Member == "ptr" {
			if cs, isCSlice := g.inferExprType(mod, e.Object, localTypes).(*ast.CSliceType); isCSlice {
				return &ast.CPtrType{Pos: e.Pos, Elem: cs.Elem}
			}
			if ca, isCArray := g.inferExprType(mod, e.Object, localTypes).(*ast.CArrayType); isCArray {
				return &ast.CPtrType{Pos: e.Pos, Elem: ca.Elem}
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
							return g.qualifyTypeInModule(lookupMod, lookupMod.Name, vd.Type)
						}
					}
				case *ast.ObjectDecl:
					var subst map[string]ast.TypeExpr
					if len(decl.TypeParams) > 0 && len(nt.TypeArgs) == len(decl.TypeParams) {
						subst = analyzer.BuildTypeSubst(decl.TypeParams, nt.TypeArgs)
					}
					for _, mem := range decl.Members {
						if vd, ok := mem.(*ast.VarDecl); ok && vd.Name == e.Member {
							return g.applySubst(g.qualifyTypeInModule(lookupMod, lookupMod.Name, analyzer.SubstituteType(vd.Type, subst)))
						}
					}
				}
			}
		}
	case *ast.CallExpr:
		switch cal := e.Callee.(type) {
		case *ast.IdentExpr:
			switch cal.Name {
			case "Set":
				return &ast.NamedType{Name: "Set", TypeArgs: e.TypeArgs}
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
				if _, shadowed := mod.Scope.Lookup(cal.Name); !shadowed {
					return &ast.NamedType{Name: "bool"}
				}
			case "makeError":
				if _, shadowed := mod.Scope.Lookup(cal.Name); !shadowed {
					return &ast.NamedType{Name: "NSError"}
				}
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
				case "map":
					if len(e.Args) == 1 {
						if fnT, ok := g.inferExprType(mod, e.Args[0].Value, localTypes).(*ast.FuncType); ok && fnT.Return != nil {
							return &ast.ArrayType{Elem: fnT.Return}
						}
						if cl, ok := e.Args[0].Value.(*ast.ClosureExpr); ok && cl.ReturnType != nil {
							return &ast.ArrayType{Elem: cl.ReturnType}
						}
					}
					return &ast.ArrayType{Elem: ct.Elem}
				case "filter":
					return ct
				case "reduce":
					if len(e.Args) == 2 {
						return g.inferExprType(mod, e.Args[0].Value, localTypes)
					}
					return nil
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
				case "mapValues":
					if len(e.Args) == 1 {
						if fnT, ok := g.inferExprType(mod, e.Args[0].Value, localTypes).(*ast.FuncType); ok && fnT.Return != nil {
							return &ast.DictType{Key: ct.Key, Value: fnT.Return}
						}
						if cl, ok := e.Args[0].Value.(*ast.ClosureExpr); ok && cl.ReturnType != nil {
							return &ast.DictType{Key: ct.Key, Value: cl.ReturnType}
						}
					}
					return ct
				case "filter":
					return ct
				case "remove", "clear":
					return &ast.NamedType{Name: "void"}
				}
			case *ast.NamedType:
				if ct.Name == "Set" {
					switch cal.Member {
					case "isEmpty", "contains":
						return &ast.NamedType{Name: "bool"}
					case "insert", "remove", "clear":
						return &ast.NamedType{Name: "void"}
					}
				}
			case *ast.CArrayType:
				if cal.Member == "asCStr" {
					return &ast.NamedType{Name: "@cStr"}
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
					bridgeClass := recvClass
					if bridgeClass == "String" {
						bridgeClass = "NSString"
					}
					if rc, err := g.Bridge.ResolveMethod(bridgeClass, cal.Member, argLabelsOf(e.Args), false); err == nil {
						rt := rc.Method.ReturnType
						if strings.HasSuffix(rt, "?") {
							return &ast.OptionalType{Inner: &ast.NamedType{Name: strings.TrimSuffix(rt, "?")}}
						}
						return &ast.NamedType{Name: rt}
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
	case *ast.TryExpr:
		if innerT := g.inferExprType(mod, e.Expr, localTypes); innerT != nil {
			if tt, ok := innerT.(*ast.TupleType); ok && len(tt.Elems) == 2 {
				if opt, isOpt := tt.Elems[0].(*ast.OptionalType); isOpt {
					return opt.Inner
				}
				return tt.Elems[0]
			}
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
	case *ast.ByteStringLit:
		return "const char *"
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
