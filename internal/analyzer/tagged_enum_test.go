package analyzer

import (
	"strings"
	"testing"

	"owift/internal/ast"
	"owift/internal/diagnostic"
	"owift/internal/parser"
)

func TestAnalyzerTaggedEnumValidAndNegative(t *testing.T) {
	okSrc := `
enum Result {
    case ok(i64);
    case err(String);
}

enum Shape {
    case point;
    case circle(f64);
    case rect(f64, f64);
}

@noarc func area(s: Shape) -> f64 {
    switch s {
    case .point:
        return 0.0;
    case .circle(let r):
        return 3.14 * r * r;
    case .rect(let w, let h):
        return w * h;
    }
}

func describe(r: Result) -> String {
    switch r {
    case .ok(let v):
        return "ok:${v}";
    case .err(let msg):
        return "err:${msg}";
    }
}
`
	okBag := diagnostic.NewBag()
	okFile := parser.Parse("tagged_ok.ow", okSrc, okBag)
	if okBag.HasErrors() {
		t.Fatalf("unexpected parse errors:\n%s", okBag.Render(map[string]string{"tagged_ok.ow": okSrc}))
	}
	NewChecker(okBag, nil).CheckFiles([]*ast.File{okFile})
	if okBag.HasErrors() {
		t.Fatalf("expected valid tagged enum code to pass, got:\n%s", okBag.Render(map[string]string{"tagged_ok.ow": okSrc}))
	}

	badSrc := `
enum BadRaw : i64 {
    case ok(i64);
}

enum Result {
    case ok(i64);
    case err(String);
}

object PodHolder {
    var r: Result;
}

func badUses() -> void {
    let r1 = Result.ok("wrong");
    let r2 = Result.ok(1, 2);
    switch r1 {
    case .ok(let a, let b):
        let _ = a;
        let _ = b;
    }
    let _ = r2;
}
`
	badBag := diagnostic.NewBag()
	badFile := parser.Parse("tagged_bad.ow", badSrc, badBag)
	NewChecker(badBag, nil).CheckFiles([]*ast.File{badFile})
	rendered := badBag.Render(map[string]string{"tagged_bad.ow": badSrc})

	wants := []string{
		"enum 'BadRaw' with associated values cannot have a raw type",
		"object 'PodHolder' field 'r' cannot hold ARC type",
		"type mismatch in associated value 1 of 'Result.ok': expected 'i64', got 'String'",
		"wrong number of associated values for enum case 'Result.ok': expected 1, got 2",
		"case '.ok' expects 1 associated value binding(s), got 2",
		"switch on enum 'Result' is not exhaustive; missing case(s): .err",
	}
	for _, w := range wants {
		if !strings.Contains(rendered, w) {
			t.Errorf("missing expected diagnostic %q in:\n%s", w, rendered)
		}
	}
}
