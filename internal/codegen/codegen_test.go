package codegen

import (
	"strings"
	"testing"

	"owift/internal/analyzer"
	"owift/internal/ast"
	"owift/internal/diagnostic"
	"owift/internal/parser"
)

func TestCodegenManglingTupleInterpDeferBitwiseAndSourceMap(t *testing.T) {
	src := `
import audio.dsp as dsp

protocol Renderable* {
    func render*(frames: i32) -> Void;
}

func load_pair*(a: i64, b: ui64) -> (String?, NSError?) {
    let masked = (a shl 2) bitand 0xFF;
    let msg = "a=${a}, b=${b}";
    defer {
        print(msg);
        nslog(msg);
    }
    @objc {
        NSLog(@"raw=%lld", (long long)${a});
    }
    dsp.process();
    return (msg, nil);
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/demo.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}

	sm := diagnostic.NewSourceMap()
	gen := NewGenerator(sm, res)
	mod, _ := res.Modules.Get("demo")
	unit := gen.GenerateModule(mod, false)

	// Verify no #line directives
	if strings.Contains(unit.Source, "#line") || strings.Contains(unit.Header, "#line") {
		t.Fatalf("generated code must not contain #line directives")
	}

	// Verify explicit protocol (no implicit <NSObject>)
	if !strings.Contains(unit.Header, "@protocol _ow_demo_Renderable\n") {
		t.Errorf("expected explicit @protocol without implicit <NSObject> in header:\n%s", unit.Header)
	}

	// Verify tuple C struct with __strong fields
	if !strings.Contains(unit.Header, "} _ow_tuple_opt_String_opt_NSError;") ||
		!strings.Contains(unit.Header, "NSString * __strong _0;") {
		t.Errorf("missing expected ARC tuple struct in header:\n%s", unit.Header)
	}

	// Verify 64-bit non-truncating interpolation
	if !strings.Contains(unit.Source, `%lld`) || !strings.Contains(unit.Source, `(long long)(a)`) ||
		!strings.Contains(unit.Source, `%llu`) || !strings.Contains(unit.Source, `(unsigned long long)(b)`) {
		t.Errorf("missing 64-bit interpolation casts in source:\n%s", unit.Source)
	}

	// Verify forced parentheses on bitwise ops
	if !strings.Contains(unit.Source, `((a) << (2))`) || !strings.Contains(unit.Source, `& (0xFF)`) {
		t.Errorf("missing parenthesized bitwise ops in source:\n%s", unit.Source)
	}

	// Verify C99 compound literal on tuple return
	if !strings.Contains(unit.Source, `return (_ow_tuple_opt_String_opt_NSError){ ._0 = msg, ._1 = nil };`) {
		t.Errorf("missing compound literal tuple return in source:\n%s", unit.Source)
	}

	// Verify defer cleanup block with stdout print and NSLog nslog
	if !strings.Contains(unit.Source, `__attribute__((cleanup(_ow_defer_run)))`) ||
		!strings.Contains(unit.Source, `printf("%s\n", [(msg) UTF8String]);`) ||
		!strings.Contains(unit.Source, `NSLog(@"%@", msg);`) {
		t.Errorf("missing defer/print/nslog in source:\n%s", unit.Source)
	}

	// Verify module alias resolved to mangled module symbol (no alias left in codegen)
	if !strings.Contains(unit.Source, `_ow_audio_dsp_process()`) {
		t.Errorf("expected module alias dsp.process() -> _ow_audio_dsp_process() in source:\n%s", unit.Source)
	}

	// Verify @objc ${a} substitution and SourceMap OriginObjCRaw entry
	if !strings.Contains(unit.Source, `NSLog(@"raw=%lld", (long long)a);`) {
		t.Errorf("missing @objc interpolation substitution in source:\n%s", unit.Source)
	}

	foundRawMapping := false
	for lineNo, line := range strings.Split(unit.Source, "\n") {
		if strings.Contains(line, `NSLog(@"raw=%lld"`) {
			if m, ok := sm.Lookup(unit.SourceName, lineNo+1, 1); ok && m.Origin == diagnostic.OriginObjCRaw {
				foundRawMapping = true
			}
		}
	}
	if !foundRawMapping {
		t.Errorf("expected SourceMap OriginObjCRaw mapping for @objc block line")
	}
}

func TestCodegenCollectionsClosuresAndClassCtor(t *testing.T) {
	src := `
class Node* : NSObject {
    var val: i64;
}

func apply*(fn: (i64) -> i64, x: i64) -> i64 {
    return fn(x);
}

func sort_mut*(var arr: [i64]) -> Void {
    arr[0] = 99;
}

func demo*() -> Void {
    var nums: [i64] = [3, 1, 2];
    nums.append(4);
    nums[0] = nums[1] + 5;
    var freq = Dict<String, i64>{};
    let prev: i64 = freq["k"] ?? 0;
    freq["k"] = prev + 1;
    let inc = (v: i64) -> i64 {
        let r: i64 = v + 1;
        return r;
    };
    let n = Node();
    let out = apply(inc, n.val);
    let pi: f64 = 3.1315;
    let hexv: ui64 = 255;
    print("${out} ${pi:.2f} ${hexv:04X}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/col.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}
	gen := NewGenerator(diagnostic.NewSourceMap(), res)
	mod, _ := res.Modules.Get("col")
	unit := gen.GenerateModule(mod, false)

	checks := []string{
		"int64_t (^fn)(int64_t)",
		"void _ow_col_sort_mut(NSMutableArray * arr)",
		"NSMutableArray * nums = [(@[@(3), @(1), @(2)]) mutableCopy];",
		"[nums addObject:_ow_v];",
		"_ow_arr_set(nums, (NSInteger)(0), @(([(_ow_arr_get(nums, (NSInteger)(1))) longLongValue] + 5)));",
		"NSMutableDictionary * freq = [NSMutableDictionary dictionary];",
		"({ id _ow_co_",
		"[[_ow_col_Node alloc] init]",
		"int64_t (^inc)(int64_t) = ^int64_t(int64_t v) {",
		"(long long)(out)",
		`%.2f`,
		`%04llX`,
	}
	for _, want := range checks {
		if !strings.Contains(unit.Source, want) {
			t.Errorf("missing %q in generated source:\n%s", want, unit.Source)
		}
	}
	// Ensure no Objective-C lightweight generics leaked into generated code
	if strings.Contains(unit.Source, "NSArray<") || strings.Contains(unit.Source, "NSDictionary<") {
		t.Errorf("lightweight generics must not be emitted:\n%s", unit.Source)
	}
}

