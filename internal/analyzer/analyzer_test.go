package analyzer

import (
	"strings"
	"testing"

	"owift/internal/ast"
	"owift/internal/bridge"
	"owift/internal/diagnostic"
	"owift/internal/parser"
)

func TestDeriveModuleNameAndSanitizeTuple(t *testing.T) {
	if got := DeriveModuleName("src/audio/dsp-core.ow"); got != "audio_dsp_core" {
		t.Fatalf("DeriveModuleName = %q, want audio_dsp_core", got)
	}
	if got := DeriveModuleName("2d/vec.ow"); got != "m_2d_vec" {
		t.Fatalf("DeriveModuleName = %q, want m_2d_vec", got)
	}

	// (String?, NSError?) -> _ow_tuple_opt_String_opt_NSError
	tup1 := &ast.TupleType{
		Elems: []ast.TypeExpr{
			&ast.OptionalType{Inner: &ast.NamedType{Name: "String"}},
			&ast.OptionalType{Inner: &ast.NamedType{Name: "NSError"}},
		},
	}
	if got := TupleStructName(tup1, "main"); got != "_ow_tuple_opt_String_opt_NSError" {
		t.Fatalf("TupleStructName = %q, want _ow_tuple_opt_String_opt_NSError", got)
	}

	// (i64, (f64, bool)) -> _ow_tuple_i64_tup_f64_bool
	tup2 := &ast.TupleType{
		Elems: []ast.TypeExpr{
			&ast.NamedType{Name: "i64"},
			&ast.TupleType{Elems: []ast.TypeExpr{
				&ast.NamedType{Name: "f64"},
				&ast.NamedType{Name: "bool"},
			}},
		},
	}
	if got := TupleStructName(tup2, "main"); got != "_ow_tuple_i64_tup_f64_bool" {
		t.Fatalf("TupleStructName nested = %q, want _ow_tuple_i64_tup_f64_bool", got)
	}
}

func TestAnalyzerNegativeRules(t *testing.T) {
	src := `
import audio.dsp as dsp
import video.dsp as dsp

func add*(a: i32) -> i32 { return a; }
func add(a: i32) -> i32 { return a; }

object BadPOD {
    var title: String;
    func speak() -> String {
        let s = "hello";
        print(s);
        return s;
    }
}

protocol Renderable {
    func render() -> void;
}

class Incomplete : NSObject, Renderable {
    override func nonexistent() -> void { return; }
}

@noarc func bad_dsp() -> void {
    let dsp = 1;
    let s: String = "nope";
    defer {
        let x = 1;
    }
    @objc {
        NSLog(@"nope");
    }
    add(1);
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("neg.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", bag.Err())
	}

	NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if !bag.HasErrors() {
		t.Fatalf("expected analyzer errors, got none")
	}

	rendered := bag.Render(map[string]string{"neg.ow": src})
	wants := []string{
		"alias 'dsp' is already declared in this file",
		`duplicate symbol "add"`,
		"object 'BadPOD' field 'title' cannot hold ARC type",
		"object 'BadPOD' method 'speak' cannot return ARC type",
		"String literal is forbidden inside pure POD object method",
		"ARC-based 'print' is forbidden inside pure POD object method",
		"class 'Incomplete' does not conform to protocol 'Renderable': missing required method 'render'",
		"method 'nonexistent' marked 'override' does not override any superclass method",
		"name 'dsp' conflicts with module alias 'dsp'",
		"'defer' statement is forbidden inside @noarc function",
		"'@objc { ... }' block is forbidden inside @noarc function",
		"@noarc function cannot call non-@noarc function 'add'",
	}
	for _, w := range wants {
		if !strings.Contains(rendered, w) {
			t.Errorf("missing expected diagnostic %q in:\n%s", w, rendered)
		}
	}
}

func TestAnalyzerGuardStmt(t *testing.T) {
	okSrc := `
func unwrapInt(x: i64?) -> i64 {
    guard let v = x else {
        return -1;
    }
    guard v > 0 else {
        return 0;
    }
    return v;
}

func unwrapStr(s: String?) -> String {
    guard let text = s else {
        return "empty";
    }
    return text;
}

func loopGuard(items: [i64?]) -> i64 {
    var sum: i64 = 0;
    for item in items {
        guard let n = item else {
            continue;
        }
        guard n >= 0 else {
            break;
        }
        sum = sum + n;
    }
    return sum;
}
`
	okBag := diagnostic.NewBag()
	okFile := parser.Parse("guard_ok.ow", okSrc, okBag)
	if okBag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", okBag.Err())
	}
	NewChecker(okBag, nil).CheckFiles([]*ast.File{okFile})
	if okBag.HasErrors() {
		t.Fatalf("expected valid guard code to pass, got:\n%s", okBag.Render(map[string]string{"guard_ok.ow": okSrc}))
	}

	badSrc := `
func badFallthrough(x: i64?) -> i64 {
    guard let v = x else {
        let _ = 1;
    }
    return v;
}

func badCond(x: i64) -> void {
    guard x else {
        return;
    }
}

func badNonOptional(x: i64) -> i64 {
    guard let v = x else {
        return 0;
    }
    return v;
}

func badUseInElse(x: i64?) -> i64 {
    guard let inner = x else {
        return inner;
    }
    return inner;
}
`
	badBag := diagnostic.NewBag()
	badFile := parser.Parse("guard_bad.ow", badSrc, badBag)
	if badBag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", badBag.Err())
	}
	NewChecker(badBag, nil).CheckFiles([]*ast.File{badFile})
	rendered := badBag.Render(map[string]string{"guard_bad.ow": badSrc})

	wants := []string{
		"'guard' body must not fall through, consider using 'return', 'break', or 'continue'",
		"condition in 'guard' statement must be 'bool', got 'i64'",
		"initializer for conditional binding must have Optional type, not 'i64'",
		"undefined identifier 'inner'",
	}
	for _, w := range wants {
		if !strings.Contains(rendered, w) {
			t.Errorf("missing expected diagnostic %q in:\n%s", w, rendered)
		}
	}
}

func TestAnalyzerModuleVisibilityAndCycle(t *testing.T) {
	bag := diagnostic.NewBag()
	fA := parser.Parse("src/a.ow", `
import b
func use_b*() -> i32 {
    let x = b.secret();
    return x;
}
`, bag)
	fB := parser.Parse("src/b.ow", `
import a
func secret() -> i32 { return 1; }
`, bag)
	if bag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", bag.Err())
	}

	NewChecker(bag, nil).CheckFiles([]*ast.File{fA, fB})
	rendered := bag.Render(nil)
	if !strings.Contains(rendered, "circular import detected") {
		t.Errorf("expected circular import error, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "symbol 'secret' in module 'b' is not exported") {
		t.Errorf("expected non-exported symbol error, got:\n%s", rendered)
	}
}

func TestAnalyzerCollectionImmutabilityAndVarParam(t *testing.T) {
	src := `
func mutate_ok*(var arr: [i64]) -> void {
    arr[0] = 10;
    arr.append(20);
}

func mutate_bad*(arr: [i64]) -> void {
    arr[0] = 10;
    arr.append(20);
}

func caller*() -> void {
    let ro: [i64] = [1, 2, 3];
    ro[0] = 9;
    mutate_ok(ro);
    var rw: [i64] = [1, 2, 3];
    mutate_ok(rw);
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("mut.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", bag.Err())
	}
	NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	rendered := bag.Render(map[string]string{"mut.ow": src})

	wants := []string{
		"cannot mutate immutable collection 'arr'",
		"cannot call 'append' on immutable collection 'arr'",
		"cannot mutate immutable collection 'ro'",
		"cannot pass immutable 'ro' to 'var' parameter 'arr'",
	}
	for _, w := range wants {
		if !strings.Contains(rendered, w) {
			t.Errorf("missing expected diagnostic %q in:\n%s", w, rendered)
		}
	}
	if len(bag.Diagnostics()) != 4 {
		t.Errorf("expected exactly 4 diagnostics (no false positives on var param/rw), got %d:\n%s", len(bag.Diagnostics()), rendered)
	}
}

func TestAnalyzerMutatingObjectMethodOnLet(t *testing.T) {
	src := `
object Vec2* {
    var x: f64;
    var y: f64;
    mutating func translate*(dx: f64, dy: f64) -> void {
        self.x += dx;
        self.y += dy;
    }
}

func test*() -> void {
    let ro: Vec2 = Vec2(x: 1.0, y: 2.0);
    ro.translate(3.0, 4.0);
    var rw: Vec2 = Vec2(x: 1.0, y: 2.0);
    rw.translate(3.0, 4.0);
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("obj_mut.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	rendered := bag.Render(map[string]string{"obj_mut.ow": src})
	if !strings.Contains(rendered, "cannot call mutating method 'translate' on immutable object 'ro'") {
		t.Fatalf("expected mutating-on-let error, got:\n%s", rendered)
	}
	if len(bag.Diagnostics()) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d:\n%s", len(bag.Diagnostics()), rendered)
	}
}

func TestAnalyzerInoutSafetyRules(t *testing.T) {
	// Valid inout usage in @noarc + forwarding
	okSrc := `
object FilterState {
    var z1: f32;
}

@noarc func inner(s: inout FilterState, x: f32) -> f32 {
    s.z1 = x;
    return s.z1;
}

@noarc func outer(s: inout FilterState, x: f32) -> f32 {
    return inner(&s, x);
}

func main() -> void {
    var st = FilterState(z1: 0.0);
    let _ = outer(&st, 1.0);
}
`
	okBag := diagnostic.NewBag()
	okFile := parser.Parse("inout_ok.ow", okSrc, okBag)
	if okBag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", okBag.Err())
	}
	NewChecker(okBag, nil).CheckFiles([]*ast.File{okFile})
	if okBag.HasErrors() {
		t.Fatalf("expected valid inout code to pass, got:\n%s", okBag.Render(map[string]string{"inout_ok.ow": okSrc}))
	}

	// Invalid inout usages: let passed as inout, missing &, unexpected &, closure capture
	badSrc := `
object FilterState {
    var z1: f32;
}

func takeInout(s: inout FilterState) -> void {
    let cb = () -> void {
        s.z1 = 1.0;
    };
}

func takeVal(x: f32) -> void {}

func main() -> void {
    let ro = FilterState(z1: 0.0);
    var rw = FilterState(z1: 0.0);
    var v: f32 = 1.0;
    takeInout(&ro);
    takeInout(rw);
    takeVal(&v);
}
`
	badBag := diagnostic.NewBag()
	badFile := parser.Parse("inout_bad.ow", badSrc, badBag)
	if badBag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", badBag.Err())
	}
	NewChecker(badBag, nil).CheckFiles([]*ast.File{badFile})
	rendered := badBag.Render(map[string]string{"inout_bad.ow": badSrc})
	for _, want := range []string{
		"inout parameter 's' cannot be captured by a closure",
		"cannot pass immutable value 'ro' as inout argument",
		"parameter 's' is inout and requires '&'",
		"unexpected '&' for non-inout parameter 'x'",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("expected diagnostic containing %q, got:\n%s", want, rendered)
		}
	}
}

func TestAnalyzerCSliceSafetyRules(t *testing.T) {
	okSrc := `
object FilterState {
    var z1: f32;
}

@noarc func process_block(state: inout FilterState, var buf: @cSlice<f32>) -> void {
    for i in 0..<buf.count {
        buf[i] = buf[i] * 0.5 + state.z1;
        state.z1 = buf[i];
    }
}

@noarc func wrap(raw: @cPtr, n: i64) -> @cSlice<f32> {
    return @cSlice<f32>(ptr: raw, count: n);
}
`
	okBag := diagnostic.NewBag()
	okFile := parser.Parse("cslice_ok.ow", okSrc, okBag)
	if okBag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", okBag.Err())
	}
	NewChecker(okBag, nil).CheckFiles([]*ast.File{okFile})
	if okBag.HasErrors() {
		t.Fatalf("expected valid @cSlice code to pass, got:\n%s", okBag.Render(map[string]string{"cslice_ok.ow": okSrc}))
	}

	badSrc := `
func badArc(buf: @cSlice<String>) -> void {}

func badCapture(buf: @cSlice<f32>) -> void {
    buf[0] = 1.0;
    let cb = () -> void {
        let _ = buf.count;
    };
}
`
	badBag := diagnostic.NewBag()
	badFile := parser.Parse("cslice_bad.ow", badSrc, badBag)
	if badBag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", badBag.Err())
	}
	NewChecker(badBag, nil).CheckFiles([]*ast.File{badFile})
	rendered := badBag.Render(map[string]string{"cslice_bad.ow": badSrc})
	for _, want := range []string{
		"@cSlice element type cannot contain ARC objects",
		"cannot mutate immutable collection 'buf'",
		"@cSlice view 'buf' cannot be captured by a closure",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("expected diagnostic containing %q, got:\n%s", want, rendered)
		}
	}
}

func TestAnalyzerTypedCPtrSafetyRules(t *testing.T) {
	okSrc := `
extern "C" func c_fill(buf: @cPtr<f32>, n: i64, val: f32) -> void;

@noarc func fill_and_wrap(var p: @cPtr<f32>, n: i64) -> @cSlice<f32> {
    c_fill(p, n, 0.5);
    p[0] = 1.0;
    return @cSlice<f32>(ptr: p, count: n);
}
`
	okBag := diagnostic.NewBag()
	okFile := parser.Parse("cptr_ok.ow", okSrc, okBag)
	if okBag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", okBag.Err())
	}
	NewChecker(okBag, nil).CheckFiles([]*ast.File{okFile})
	if okBag.HasErrors() {
		t.Fatalf("expected valid @cPtr<T> code to pass, got:\n%s", okBag.Render(map[string]string{"cptr_ok.ow": okSrc}))
	}

	badSrc := `
func badArcPtr(p: @cPtr<String>) -> void {}
`
	badBag := diagnostic.NewBag()
	badFile := parser.Parse("cptr_bad.ow", badSrc, badBag)
	if badBag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", badBag.Err())
	}
	NewChecker(badBag, nil).CheckFiles([]*ast.File{badFile})
	rendered := badBag.Render(map[string]string{"cptr_bad.ow": badSrc})
	if !strings.Contains(rendered, "@cPtr element type cannot contain ARC objects") {
		t.Errorf("expected @cPtr ARC error, got:\n%s", rendered)
	}
}

func TestAnalyzerPhase1TypeChecks(t *testing.T) {
	// 1. Valid code must pass with 0 errors (contextual literals, optionals, cPtr nil, subtyping)
	okSrc := `
class Animal {
    var name: String = "a";
}

class Dog : Animal {
    func bark() -> String {
        return "woof";
    }
}

object Point {
    var x: f32;
    var y: f32;
    func sum() -> f32 {
        return self.x + self.y;
    }
}

func add(a: i32, b: i32) -> i32 {
    return a + b;
}

func maybeVal(flag: bool) -> i64? {
    if flag {
        return 42;
    }
    return nil;
}

func main() -> void {
    let f: f32 = 4 / 3;
    let d: f64 = 4 / 3;
    let i: i32 = 10;
    let r: i32 = add(i, 20);
    let p = Point(x: 1.0, y: 2.0);
    let ps: f32 = p.sum();
    let a: Animal = Dog();
    let opt: i64? = maybeVal(true);
    if let unwrapped = opt {
        let copy: i64 = unwrapped;
        let _ = copy;
    }
    let fallback: i64 = opt ?? 0;
    let raw: @cPtr = nil;
    let fptr: @cPtr<f32> = nil;
    let _ = f + ps + (d as f32) + (r as f32) + (fallback as f32);
    let _ = a;
    let _ = raw;
    let _ = fptr;
    return;
}
`
	okBag := diagnostic.NewBag()
	okFile := parser.Parse("p1_ok.ow", okSrc, okBag)
	if okBag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", okBag.Err())
	}
	NewChecker(okBag, nil).CheckFiles([]*ast.File{okFile})
	if okBag.HasErrors() {
		t.Fatalf("expected valid Phase 1 code to pass, got:\n%s", okBag.Render(map[string]string{"p1_ok.ow": okSrc}))
	}

	// 2. Invalid code covering all 5 Phase 1 rules
	badSrc := `
func add(a: i32, b: i32) -> i32 {
    return a + b;
}

func voidFn() -> void {
    return 123;
}

func missingRetVal() -> i64 {
    return;
}

func wrongRetType() -> i64 {
    return "oops";
}

func testAll() -> void {
    // Rule 1: var/let init and assignment type mismatch
    let badInit: i32 = "hello";
    var num: f32 = 1.0;
    num = "nope";
    var a32: i32 = 1;
    let badWide: i64 = a32;

    // Rule 3: non-bool if/while condition
    if 123 {
        let _ = 1;
    }
    while "yes" {
        break;
    }

    // Rule 4: function call arity & arg type mismatch
    let _ = add(1);
    let _ = add("x", 2);

    // Rule 5: non-optional nil & un-unwrapped optional
    let badNilStr: String = nil;
    let badNilInt: i64 = nil;
    let untypedNil = nil;
    let opt: i64? = 10;
    let ununwrapped: i64 = opt;
    let _ = badInit;
    let _ = badWide;
    let _ = badNilStr;
    let _ = badNilInt;
    let _ = untypedNil;
    let _ = ununwrapped;
}
`
	badBag := diagnostic.NewBag()
	badFile := parser.Parse("p1_bad.ow", badSrc, badBag)
	if badBag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", badBag.Err())
	}
	NewChecker(badBag, nil).CheckFiles([]*ast.File{badFile})
	rendered := badBag.Render(map[string]string{"p1_bad.ow": badSrc})

	wants := []string{
		"void function cannot return a value",
		"non-void function must return a value of type 'i64'",
		"type mismatch in return statement: expected 'i64', got 'String'",
		"type mismatch in variable 'badInit': expected 'i32', got 'String'",
		"type mismatch in assignment: expected 'f32', got 'String'",
		"type mismatch in variable 'badWide': expected 'i64', got 'i32'",
		"condition in 'if' statement must be 'bool', got 'i64'",
		"condition in 'while' statement must be 'bool', got 'String'",
		"wrong number of arguments in call to 'add': expected 2, got 1",
		"type mismatch in argument 'a' of 'add': expected 'i32', got 'String'",
		"cannot use 'nil' as non-optional type 'String' in variable 'badNilStr'",
		"cannot use 'nil' as non-optional type 'i64' in variable 'badNilInt'",
		"cannot infer type for 'nil' in declaration of 'untypedNil'",
		"value of optional type 'i64?' must be unwrapped to 'i64' in variable 'ununwrapped'",
	}
	for _, w := range wants {
		if !strings.Contains(rendered, w) {
			t.Errorf("missing expected diagnostic %q in:\n%s", w, rendered)
		}
	}
}

func TestAnalyzerPhase2Checks(t *testing.T) {
	// 1. Valid Phase 2 code (all-branch returns, valid ops, valid identifiers)
	okSrc := `
func branchRet(x: i64) -> i64 {
    if x > 0 {
        return x;
    } else if x < 0 {
        return -x;
    } else {
        return 0;
    }
}

func main() -> void {
    let a: i64 = 10;
    let b: i64 = 3;
    let c = (a bitand b) bitor (a xor b);
    let m = a % b;
    let s: String = "hi" + "!";
    let optS: String? = nil;
    let s2 = s + optS;
    let ok: bool = !(a == b) && (a > b);
    let r = branchRet(c + m);
    let _ = s2;
    let _ = ok;
    let _ = r;
}
`
	okBag := diagnostic.NewBag()
	okFile := parser.Parse("p2_ok.ow", okSrc, okBag)
	if okBag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", okBag.Err())
	}
	NewChecker(okBag, nil).CheckFiles([]*ast.File{okFile})
	if okBag.HasErrors() {
		t.Fatalf("expected valid Phase 2 code to pass, got:\n%s", okBag.Render(map[string]string{"p2_ok.ow": okSrc}))
	}

	// 2. Invalid Phase 2 code covering rules ⑥, ⑦, ⑧
	badSrc := `
func noRet() -> i64 {
    let x = 1;
    let _ = x;
}

func partialRet(flag: bool) -> i64 {
    if flag {
        return 1;
    }
}

func testPhase2() -> void {
    // Rule 6: unary and binary operator type checks
    let f1: f32 = 1.0;
    let f2: f32 = 2.0;
    let i1: i32 = 5;
    let _ = "a" - "b";
    let _ = "a" + 123;
    let _ = f1 bitand f2;
    let _ = f1 % f2;
    let _ = !123;
    let _ = -"abc";
    let _ = bitnot f1;
    let _ = 1 && true;
    let _ = i1 + f1;
    let _ = "a" == 123;
    let _ = i1 == nil;
    let opt: i64? = 10;
    let _ = opt ?? "wrong";

    // Rule 7: undefined identifier and undefined function
    let _ = ghostVar + 1;
    noSuchFunc(1);

    // Rule 8: closure missing return
    let cb = () -> i64 {
        let _ = 1;
    };
    let _ = cb;
}
`
	badBag := diagnostic.NewBag()
	badFile := parser.Parse("p2_bad.ow", badSrc, badBag)
	if badBag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", badBag.Err())
	}
	NewChecker(badBag, nil).CheckFiles([]*ast.File{badFile})
	rendered := badBag.Render(map[string]string{"p2_bad.ow": badSrc})

	wants := []string{
		"missing return in function 'noRet' returning 'i64'",
		"missing return in function 'partialRet' returning 'i64'",
		"operator '-' requires numeric operands, got 'String'",
		"cannot apply '+' to 'String' and 'i64'",
		"operator 'bitand' requires integer operands, got 'f32'",
		"operator '%' requires integer operands, got 'f32'",
		"cannot apply '!' to non-bool type 'i64'",
		"cannot apply unary '-' to non-numeric type 'String'",
		"cannot apply 'bitnot' to non-integer type 'f32'",
		"operator '&&' requires 'bool' operands, got 'i64'",
		"cannot apply '+' to mismatched numeric types 'i32' and 'f32'",
		"cannot compare incompatible types 'String' and 'i64' with '=='",
		"cannot compare non-optional type 'i32' with 'nil'",
		"type mismatch in '??' fallback: expected 'i64?', got 'String'",
		"undefined identifier 'ghostVar'",
		"undefined function 'noSuchFunc'",
		"missing return in closure returning 'i64'",
	}
	for _, w := range wants {
		if !strings.Contains(rendered, w) {
			t.Errorf("missing expected diagnostic %q in:\n%s", w, rendered)
		}
	}
}

func TestAnalyzerSwitchAndEnumExhaustiveness(t *testing.T) {
	okSrc := `
enum Mode {
    case idle;
    case running;
    case paused;
    case stopped;
}

func describe(m: Mode) -> String {
    switch m {
        case .idle:
            return "idle";
        case .running, .paused:
            return "active";
        case .stopped:
            return "stopped";
    }
}

func main() -> void {
    let m: Mode = .idle;
    let s = describe(m);
    let n: i64 = 2;
    switch n {
        case 1, 2:
            let _ = s;
        default:
            let _ = "other";
    }
    switch s {
        case "idle":
            let _ = 1;
        default:
            let _ = 0;
    }
}
`
	okBag := diagnostic.NewBag()
	okFile := parser.Parse("sw_ok.ow", okSrc, okBag)
	if okBag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", okBag.Err())
	}
	NewChecker(okBag, nil).CheckFiles([]*ast.File{okFile})
	if okBag.HasErrors() {
		t.Fatalf("expected valid switch code to pass, got:\n%s", okBag.Render(map[string]string{"sw_ok.ow": okSrc}))
	}

	badSrc := `
enum Mode {
    case idle;
    case running;
    case stopped;
}

func testBad(m: Mode, n: i64) -> void {
    // Missing .stopped without default
    switch m {
        case .idle:
            let _ = 1;
        case .running:
            let _ = 2;
    }

    // Unknown case, duplicate case, duplicate default
    switch m {
        case .idle:
            let _ = 1;
        case .idle:
            let _ = 2;
        case .ghost:
            let _ = 3;
        default:
            let _ = 4;
        default:
            let _ = 5;
    }

    // Enum shorthand on non-enum + mismatched case type
    switch n {
        case .idle:
            let _ = 1;
        case "wrong":
            let _ = 2;
        default:
            let _ = 3;
    }
}
`
	badBag := diagnostic.NewBag()
	badFile := parser.Parse("sw_bad.ow", badSrc, badBag)
	if badBag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", badBag.Err())
	}
	NewChecker(badBag, nil).CheckFiles([]*ast.File{badFile})
	rendered := badBag.Render(map[string]string{"sw_bad.ow": badSrc})

	wants := []string{
		"switch on enum 'Mode' is not exhaustive; missing case(s): .stopped",
		"duplicate case '.idle' in switch statement",
		"enum 'Mode' has no case 'ghost'",
		"duplicate 'default' branch in switch statement",
		"cannot use enum shorthand '.idle' in switch on non-enum type 'i64'",
		"type mismatch in switch case: expected 'i64', got 'String'",
	}
	for _, w := range wants {
		if !strings.Contains(rendered, w) {
			t.Errorf("missing expected diagnostic %q in:\n%s", w, rendered)
		}
	}
}

func TestAnalyzerCollectionMutationTypeCheck(t *testing.T) {
	src := `
class Canvas {
    var dirty: bool = false;
    func clear() -> void {
        self.dirty = true;
    }
    func append(x: i64) -> void {
        self.dirty = x > 0;
    }
}

func main() -> void {
    let c = Canvas();
    c.clear();
    c.append(1);
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("non_coll.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", bag.Err())
	}
	NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("expected non-collection clear()/append() on let class to pass, got:\n%s", bag.Render(map[string]string{"non_coll.ow": src}))
	}

	badSrc := `
func main() -> void {
    let arr = [1, 2, 3];
    arr.append(4);
    let dict = Dict<String, i64>{"a": 1};
    dict.remove("a");
    dict.clear();
}
`
	badBag := diagnostic.NewBag()
	bf := parser.Parse("bad_coll.ow", badSrc, badBag)
	if badBag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", badBag.Err())
	}
	NewChecker(badBag, nil).CheckFiles([]*ast.File{bf})
	rendered := badBag.Render(map[string]string{"bad_coll.ow": badSrc})
	for _, want := range []string{
		"cannot call 'append' on immutable collection 'arr'",
		"cannot call 'remove' on immutable collection 'dict'",
		"cannot call 'clear' on immutable collection 'dict'",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("missing expected diagnostic %q in:\n%s", want, rendered)
		}
	}
}

func TestAnalyzerOverrideInheritedProtocol(t *testing.T) {
	reg := bridge.NewRegistry("12.0", "10.9")
	bridge.ApplyBuiltins(reg)
	reg.Protocols["BaseEditProto"] = &bridge.ProtocolInfo{
		Name: "BaseEditProto",
		Methods: map[string]*bridge.MethodInfo{
			"controlTextDidChange:": {Selector: "controlTextDidChange:", Optional: true},
		},
	}
	reg.Protocols["ChildFieldProto"] = &bridge.ProtocolInfo{
		Name:     "ChildFieldProto",
		Inherits: []string{"BaseEditProto"},
		Methods:  map[string]*bridge.MethodInfo{},
	}

	src := `
class MyDelegate: NSObject, ChildFieldProto {
    override func controlTextDidChange(note: NSObject) -> void {
        let _ = note;
    }
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("proto_override.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", bag.Err())
	}
	NewChecker(bag, reg).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("expected override of inherited protocol method to pass, got:\n%s", bag.Render(map[string]string{"proto_override.ow": src}))
	}
}

func TestAnalyzerSelfPackageImport(t *testing.T) {
	compatSrc := `
func helper*() -> i64 {
    return 42;
}
`
	appSrc := `
import my_pkg.compat as compat

func main() -> i64 {
    return compat.helper();
}
`
	bag := diagnostic.NewBag()
	f1 := parser.Parse("src/compat.ow", compatSrc, bag)
	f2 := parser.Parse("src/app.ow", appSrc, bag)
	if bag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", bag.Err())
	}
	checker := NewChecker(bag, nil)
	checker.SetSelfPackage("my_pkg")
	res := checker.CheckFiles([]*ast.File{f1, f2})
	if bag.HasErrors() {
		t.Fatalf("expected self-package import to resolve, got:\n%s", bag.Render(map[string]string{
			"src/compat.ow": compatSrc,
			"src/app.ow":    appSrc,
		}))
	}
	appMod, ok := res.Modules.Get("app")
	if !ok {
		t.Fatalf("expected 'app' module in result")
	}
	if appMod.Aliases["compat"] != "compat" {
		t.Errorf("expected alias 'compat' to resolve to 'compat', got %q", appMod.Aliases["compat"])
	}
}

func TestAnalyzerTryAndOptionalCPtr(t *testing.T) {
	badSrc := `
func plain() -> i64 {
    return 1;
}

func badTryContext(path: String) -> void {
    let _ = try readFile(path);
}

func badTryOperand(path: String) -> (String?, NSError?) {
    let _ = try plain();
    return (nil, nil);
}

@noarc func badOptDeref(opt: @cPtr<f32>?) -> f32 {
    return *opt;
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("p2_bad.ow", badSrc, bag)
	if bag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", bag.Err())
	}
	NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	rendered := bag.Render(map[string]string{"p2_bad.ow": badSrc})
	for _, want := range []string{
		"'try' can only be used inside a function returning a '(_, NSError?)' tuple",
		"'try' requires an expression returning a '(T?, NSError?)' or '(T, NSError?)' tuple",
		"cannot dereference non-typed-pointer type '@cPtr<f32>?'",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("missing expected diagnostic %q in:\n%s", want, rendered)
		}
	}
}

func TestAnalyzerSetReturnTryAndNarrowing(t *testing.T) {
	src := `
func inner(x: i64) -> (i64?, NSError?) {
    return (x, nil);
}

func forward(x: i64) -> (i64?, NSError?) {
    return try inner(x);
}

func main() -> void {
    var s: Set<String> = Set<String>();
    s.insert("a");
    let _ = s.contains("a");
    let _ = s.count;

    let opt: String? = "hi";
    if opt != nil {
        let _ = opt.length();
    }
    guard opt != nil else {
        return;
    }
    let _ = opt.length();

    let d = Dict<String, i64>{"a": 1};
    let _ = d.mapValues((v: i64) -> i64 { return v + 1; });
    let _ = d.filter((k: String, v: i64) -> bool { return v > 0; });
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("p4_ok.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", bag.Err())
	}
	NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("expected valid P4 code to pass, got:\n%s", bag.Render(map[string]string{"p4_ok.ow": src}))
	}
}

func TestPortedErrorTaintAndExternEffect(t *testing.T) {
	src := `
@effect(none)
extern "C" func tanhf(x: f32) -> f32;

@effect(alloc)
extern "C" func malloc(n: usize) -> @cPtr;

@effect(io)
extern "C" func puts(s: @cStr) -> i32;

@noarc func bad_dsp*(x: f32) -> f32 {
    let _p = malloc(16);
    let _r = puts(b"hi");
    return tanhf(x);
}

func bad_unwrap*() -> String {
    let (text, err) = readFile("a.txt");
    return text!;
}

func good_guard*() -> String {
    let (text, err) = readFile("a.txt");
    if err != nil {
        return "";
    }
    return text!;
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("ported.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	rendered := bag.Render(map[string]string{"ported.ow": src})
	for _, want := range []string{
		"error[E5001]: @noarc function cannot call extern 'malloc' with @effect(alloc)",
		"error[E5001]: @noarc function cannot call extern 'puts' with @effect(io)",
		"error[E4001]: force-unwrapping 'text' before checking error 'err'",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("missing %q in diagnostics:\n%s", want, rendered)
		}
	}
	if len(bag.Diagnostics()) != 3 {
		t.Fatalf("expected 3 diagnostics, got %d:\n%s", len(bag.Diagnostics()), rendered)
	}
}
