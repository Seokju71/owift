package analyzer

import (
	"strings"
	"testing"

	"owift/internal/ast"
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
    func render() -> Void;
}

class Incomplete : NSObject, Renderable {
    override func nonexistent() -> Void { return; }
}

@noarc func bad_dsp() -> Void {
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
func mutate_ok*(var arr: [i64]) -> Void {
    arr[0] = 10;
    arr.append(20);
}

func mutate_bad*(arr: [i64]) -> Void {
    arr[0] = 10;
    arr.append(20);
}

func caller*() -> Void {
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
    mutating func translate*(dx: f64, dy: f64) -> Void {
        self.x += dx;
        self.y += dy;
    }
}

func test*() -> Void {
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

