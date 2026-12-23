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
    fn render*(frames: i32) -> void;
}

fn load_pair*(a: i64, b: ui64) -> (String?, NSError?) {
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

	// Verify tuple C struct with _OW_ARC_FIELD (Clang __has_feature(objc_arc_fields) guard)
	if !strings.Contains(unit.Header, "__has_feature(objc_arc_fields)") ||
		!strings.Contains(unit.Header, "} _ow_tuple_opt_String_opt_NSError;") ||
		!strings.Contains(unit.Header, "NSString * _OW_ARC_FIELD _0;") {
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

fn apply*(cb: (i64) -> i64, x: i64) -> i64 {
    return cb(x);
}

fn sort_mut*(var arr: [i64]) -> void {
    arr[0] = 99;
}

fn demo*() -> void {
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
		"int64_t (^cb)(int64_t)",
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

func TestCodegenFloat32ContextualLiteralInference(t *testing.T) {
	src := `
object FilterState {
    var a0: f32;
    var b1: f32;
    fn step(x: f32) -> f32 {
        return self.a0 * x + 0.125;
    }
}

fn calc(c: f32) -> f32 {
    return 1.0 - c;
}

fn pair() -> (f32, f64) {
    return (0.25, 0.25);
}

fn main() -> void {
    let b1: f32 = calc(0.1);
    let a0: f32 = 1.0 - b1;
    var z: f32 = -0.5;
    z += 0.25;
    let d: f64 = 2.5;
    var st = FilterState(a0: 0.75, b1: 0.25);
    let out: f32 = st.step(1.0);
    if out < 0.5 {
        z = 0.0;
    }
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/dsp.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}
	gen := NewGenerator(diagnostic.NewSourceMap(), res)
	mod, _ := res.Modules.Get("dsp")
	unit := gen.GenerateModule(mod, false)

	checks := []string{
		"((self.a0 * x) + 0.125f)",
		"return (1.0f - c);",
		"._0 = 0.25f",
		"._1 = 0.25",
		"_ow_dsp_calc(0.1f)",
		"float a0 = (1.0f - b1);",
		"float z = (-(0.5f));",
		"z += 0.25f;",
		"double d = 2.5;",
		".a0 = 0.75f, .b1 = 0.25f",
		"_ow_dsp_FilterState_step(st, 1.0f)",
		"(out < 0.5f)",
		"z = 0.0f;",
	}
	for _, want := range checks {
		if !strings.Contains(unit.Source, want) {
			t.Errorf("missing %q in generated source:\n%s", want, unit.Source)
		}
	}
}

func TestCodegenInoutPointerAndForwarding(t *testing.T) {
	src := `
object FilterState {
    var a0: f32;
    var z1: f32;
    mutating fn reset() -> void {
        self.z1 = 0.0;
    }
}

@noarc fn bump(acc: inout f32, delta: f32) -> void {
    acc += delta;
}

@noarc fn step(state: inout FilterState, x: f32) -> f32 {
    state.z1 = state.a0 * x;
    return state.z1;
}

@noarc fn process(state: inout FilterState, x: f32) -> f32 {
    state.reset();
    return step(&state, x);
}

fn main() -> void {
    var st = FilterState(a0: 0.5, z1: 0.0);
    var acc: f32 = 1.0;
    bump(&acc, 0.25);
    let _ = process(&st, acc);
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/inout_dsp.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}
	gen := NewGenerator(diagnostic.NewSourceMap(), res)
	mod, _ := res.Modules.Get("inout_dsp")
	unit := gen.GenerateModule(mod, false)

	checks := []string{
		"static void _ow_inout_dsp_bump(float * acc, float delta)",
		"(*acc) += delta;",
		"static float _ow_inout_dsp_step(_ow_inout_dsp_FilterState * state, float x)",
		"state->z1 = (state->a0 * x);",
		"return state->z1;",
		"_ow_inout_dsp_FilterState_reset(state);",
		"return _ow_inout_dsp_step(state, x);",
		"_ow_inout_dsp_bump((&(acc)), 0.25f);",
		"(void)(_ow_inout_dsp_process((&(st)), acc));",
	}
	for _, want := range checks {
		if !strings.Contains(unit.Source, want) {
			t.Errorf("missing %q in generated source:\n%s", want, unit.Source)
		}
	}
}

func TestCodegenCSliceViewAndDSPBlock(t *testing.T) {
	src := `
object FilterState* {
    var a0: f32;
    var z1: f32;
}

@noarc fn process_block*(state: inout FilterState, var buf: @cSlice<f32>) -> void {
    for i in 0..<buf.count {
        let x: f32 = buf[i];
        buf[i] = x * state.a0 + 0.25;
        state.z1 = buf[i];
    }
}

@noarc fn make_view*(raw: @cPtr, n: i64) -> @cSlice<f32> {
    return @cSlice<f32>(ptr: raw, count: n);
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/dsp_buf.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}
	gen := NewGenerator(diagnostic.NewSourceMap(), res)
	mod, _ := res.Modules.Get("dsp_buf")
	unit := gen.GenerateModule(mod, false)

	if !strings.Contains(unit.Header, "typedef struct { float *ptr; int64_t len; } _ow_cslice_f32;") {
		t.Errorf("missing _ow_cslice_f32 typedef in header:\n%s", unit.Header)
	}
	checks := []string{
		"void _ow_dsp_buf_process_block(_ow_dsp_buf_FilterState * state, _ow_cslice_f32 buf)",
		"((buf).len)",
		"float x = ((buf).ptr[(i)]);",
		"(buf).ptr[(i)] = ((x * state->a0) + 0.25f);",
		"state->z1 = ((buf).ptr[(i)]);",
		"return (_ow_cslice_f32){ .ptr = (float *)(raw), .len = (int64_t)(n) };",
	}
	for _, want := range checks {
		if !strings.Contains(unit.Source, want) {
			t.Errorf("missing %q in generated source:\n%s", want, unit.Source)
		}
	}
}

func TestCodegenTypedCPtrExternAndIndexing(t *testing.T) {
	src := `
extern "C" fn vdsp_scale(buf: @cPtr<f32>, n: i64, gain: f32) -> void;

@noarc fn scale_raw*(var p: @cPtr<f32>, n: i64) -> @cSlice<f32> {
    vdsp_scale(p, n, 0.5);
    let first: f32 = p[0];
    p[0] = first + 0.25;
    return @cSlice<f32>(ptr: p, count: n);
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/cptr_dsp.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}
	gen := NewGenerator(diagnostic.NewSourceMap(), res)
	mod, _ := res.Modules.Get("cptr_dsp")
	unit := gen.GenerateModule(mod, false)

	if !strings.Contains(unit.Header, "extern void vdsp_scale(float * buf, int64_t n, float gain);") {
		t.Errorf("missing extern vdsp_scale in generated header:\n%s", unit.Header)
	}
	checks := []string{
		"_ow_cslice_f32 _ow_cptr_dsp_scale_raw(float * p, int64_t n)",
		"vdsp_scale(p, n, 0.5f);",
		"float first = ((p)[(0)]);",
		"(p)[(0)] = (first + 0.25f);",
		"return (_ow_cslice_f32){ .ptr = (float *)(p), .len = (int64_t)(n) };",
	}
	for _, want := range checks {
		if !strings.Contains(unit.Source, want) {
			t.Errorf("missing %q in generated source:\n%s", want, unit.Source)
		}
	}
}

func TestCodegenSwiftStyleIntLiteralInFloatContext(t *testing.T) {
	src := `
fn half(x: f64) -> f64 {
    return x / 2;
}

fn main() -> void {
    let b: f64 = 4 / 3;
    let c: f32 = 4 / 3;
    let i = 4 / 3;
    let h: f64 = half(3);
    let m: f64 = (7 % 4) + 1;
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/float_div.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}
	gen := NewGenerator(diagnostic.NewSourceMap(), res)
	mod, _ := res.Modules.Get("float_div")
	unit := gen.GenerateModule(mod, false)

	checks := []string{
		"return (x / 2.0);",
		"double b = (4.0 / 3.0);",
		"float c = (4.0f / 3.0f);",
		"int64_t i = (4 / 3);",
		"double h = _ow_float_div_half(3.0);",
		"double m = ((7 % 4) + 1.0);",
	}
	for _, want := range checks {
		if !strings.Contains(unit.Source, want) {
			t.Errorf("missing %q in generated source:\n%s", want, unit.Source)
		}
	}
}

func TestCodegenMultipleDiscardBindings(t *testing.T) {
	src := `
fn sideEffect(x: i64) -> i64 {
    return x + 1;
}

fn main() -> void {
    let _ = sideEffect(1);
    let _ = sideEffect(2);
    let _ = "ignored";
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/discard.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}
	gen := NewGenerator(diagnostic.NewSourceMap(), res)
	mod, _ := res.Modules.Get("discard")
	unit := gen.GenerateModule(mod, false)

	if strings.Contains(unit.Source, "__auto_type _ =") || strings.Contains(unit.Source, " _ = ") {
		t.Errorf("should not emit a '_' variable binding:\n%s", unit.Source)
	}
	for _, want := range []string{
		"(void)(_ow_discard_sideEffect(1));",
		"(void)(_ow_discard_sideEffect(2));",
		`(void)(@"ignored");`,
	} {
		if !strings.Contains(unit.Source, want) {
			t.Errorf("missing %q in generated source:\n%s", want, unit.Source)
		}
	}
}

func TestCodegenTryErrorPropagation(t *testing.T) {
	src := `
fn loadText(path: String) -> (String?, NSError?) {
    return readFile(path);
}

fn loadDouble(path: String) -> (String?, NSError?) {
    let a = try loadText(path);
    let b = try readFile(path);
    let _ = try writeFile(path, a);
    return (a + b, nil);
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/try_demo.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}
	gen := NewGenerator(diagnostic.NewSourceMap(), res)
	mod, _ := res.Modules.Get("try_demo")
	unit := gen.GenerateModule(mod, false)

	for _, want := range []string{
		"__auto_type _ow_try_0 = _ow_try_demo_loadText(path);",
		"if (_ow_try_0._1 != nil) { return (_ow_tuple_opt_String_opt_NSError){ ._0 = nil, ._1 = _ow_try_0._1 }; }",
		"NSString * a = _ow_try_0._0;",
		"__auto_type _ow_try_1 = _ow_io_read_file(path);",
		"__auto_type _ow_try_2 = _ow_io_write_file(path, a);",
		"(void)(_ow_try_2._0);",
	} {
		if !strings.Contains(unit.Source, want) {
			t.Errorf("missing %q in generated source:\n%s", want, unit.Source)
		}
	}
}

func TestCodegenOptionalCPtr(t *testing.T) {
	src := `
@noarc fn readFirst(opt: @cPtr<f32>?) -> f32 {
    if let p = opt {
        let a = p[0];
        let b = *p;
        return a + b;
    }
    return 0.0;
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/opt_ptr.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}
	gen := NewGenerator(diagnostic.NewSourceMap(), res)
	mod, _ := res.Modules.Get("opt_ptr")
	unit := gen.GenerateModule(mod, false)

	if strings.Contains(unit.Source, "_ow_opt_cPtr") {
		t.Errorf("optional @cPtr<T>? should lower to nullable pointer, not tagged struct:\n%s", unit.Source)
	}
	for _, want := range []string{
		"static float _ow_opt_ptr_readFirst(float * opt)",
		"if (p != nil)",
		"float a = ((p)[(0)]);",
		"float b = (*(p));",
	} {
		if !strings.Contains(unit.Source, want) {
			t.Errorf("missing %q in generated source:\n%s", want, unit.Source)
		}
	}
}

func TestCodegenArrayHigherOrder(t *testing.T) {
	src := `
fn main() -> i64 {
    let nums = [1, 2, 3, 4];
    let doubled = nums.map((x: i64) -> i64 { return x * 2; });
    let evens = doubled.filter((x: i64) -> bool { return x > 4; });
    let total = evens.reduce(0, (acc: i64, x: i64) -> i64 { return acc + x; });
    return total;
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/hof.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}
	gen := NewGenerator(diagnostic.NewSourceMap(), res)
	mod, _ := res.Modules.Get("hof")
	unit := gen.GenerateModule(mod, false)

	for _, want := range []string{
		"NSMutableArray *_ow_out_",
		"[_ow_out_",
		"int64_t _ow_acc_",
	} {
		if !strings.Contains(unit.Source, want) {
			t.Errorf("missing %q in generated source:\n%s", want, unit.Source)
		}
	}
}

