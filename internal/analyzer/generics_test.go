package analyzer

import (
	"strings"
	"testing"

	"owift/internal/ast"
	"owift/internal/diagnostic"
	"owift/internal/parser"
)

func TestAnalyzerGenericsValidAndNegative(t *testing.T) {
	okSrc := `
object Box*<T> {
    var value*: T;

    func get*() -> T {
        return self.value;
    }

    mutating func set*(v: T) -> void {
        self.value = v;
    }
}

object Pair*<T, U> {
    var first*: T;
    var second*: U;
}

@noarc func swap*<T>(a: inout T, b: inout T) -> void {
    let tmp: T = a;
    a = b;
    b = tmp;
}

@noarc func clampVal*<T>(x: T, lo: T, hi: T) -> T {
    if x < lo {
        return lo;
    }
    if x > hi {
        return hi;
    }
    return x;
}

func demo() -> i64 {
    var a: i64 = 10;
    var b: i64 = 20;
    swap<i64>(&a, &b);
    swap(&a, &b);

    var bx: Box<i64> = Box<i64>(value: a);
    bx.set(clampVal<i64>(b, 0, 15));

    let p: Pair<i64, f32> = Pair<i64, f32>(first: bx.get(), second: 1.5);
    let nested: Box<Pair<i64, f32>> = Box<Pair<i64, f32>>(value: p);
    let check: bool = a < b && b > 0;
    if check {
        return nested.get().first;
    }
    return 0;
}
`
	okBag := diagnostic.NewBag()
	okFile := parser.Parse("gen_ok.ow", okSrc, okBag)
	if okBag.HasErrors() {
		t.Fatalf("unexpected parse errors:\n%s", okBag.Render(map[string]string{"gen_ok.ow": okSrc}))
	}
	res := NewChecker(okBag, nil).CheckFiles([]*ast.File{okFile})
	if okBag.HasErrors() {
		t.Fatalf("expected valid generics to pass, got:\n%s", okBag.Render(map[string]string{"gen_ok.ow": okSrc}))
	}
	if len(res.GenericObjects) < 3 {
		t.Errorf("expected at least 3 monomorphized objects (Box<i64>, Pair<i64,f32>, Box<Pair<i64,f32>>), got %d", len(res.GenericObjects))
	}
	if len(res.GenericFuncs) < 2 {
		t.Errorf("expected at least 2 monomorphized funcs (swap<i64>, clampVal<i64>), got %d", len(res.GenericFuncs))
	}

	badSrc := `
class BadClass<T> : NSObject {
    var x: i64 = 0;
}

object Box<T> {
    var value: T;
}

@noarc func noarcId<T>(v: T) -> T {
    return v;
}

func testErrors() -> void {
    var s: Box<String> = Box<String>(value: "hi");
    var wrongArity: Box<i64, f32> = Box<i64>(value: 1);
    let badNoarc: String = noarcId<String>("hi");
    var b: Box<i64> = Box<i64>(value: 1);
    let badAssign: String = b.value;
    let _ = s;
    let _ = wrongArity;
    let _ = badNoarc;
    let _ = badAssign;
}
`
	badBag := diagnostic.NewBag()
	badFile := parser.Parse("gen_bad.ow", badSrc, badBag)
	NewChecker(badBag, nil).CheckFiles([]*ast.File{badFile})
	rendered := badBag.Render(map[string]string{"gen_bad.ow": badSrc})

	wants := []string{
		"generic 'class' is not supported",
		"ARC type 'String' cannot be used as type argument for pure POD generic object 'Box'",
		"generic object 'Box' requires 1 type argument(s), got 2",
		"ARC type 'String' cannot be used as type argument for @noarc generic function 'noarcId'",
		"type mismatch in variable 'badAssign': expected 'String', got 'i64'",
	}
	for _, w := range wants {
		if !strings.Contains(rendered, w) {
			t.Errorf("missing expected diagnostic %q in:\n%s", w, rendered)
		}
	}
}
