package compiler

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"owift/internal/analyzer"
	"owift/internal/ast"
	"owift/internal/codegen"
	"owift/internal/config"
	"owift/internal/diagnostic"
	"owift/internal/parser"
)

func TestP51TrySubExprValueNarrowingAndGenericConstraint(t *testing.T) {
	src := `
protocol Describable* : NSObject {
    fn describe*() -> String;
}

class Badge* : NSObject, Describable {
    var label: String;

    fn describe*() -> String {
        return self.label;
    }
}

fn format_item*<T: Describable>(item: T) -> String {
    return "item:${item.describe()}";
}

fn fallible*(ok: bool, v: i64) -> (i64?, NSError?) {
    if ok {
        return (v, nil);
    }
    return (nil, nil);
}

fn add_two*(a: i64, b: i64) -> i64 {
    return a + b;
}

fn calc_try*(ok: bool) -> (i64, NSError?) {
    let x: i64 = add_two(try fallible(ok, 10), try fallible(ok, 32));
    let y: i64 = (try fallible(ok, 5)) + (try fallible(ok, 3));
    return (x + y, nil);
}

fn narrow_if*(opt: i64?) -> i64 {
    if opt != nil {
        return opt + 1;
    }
    return -1;
}

fn narrow_guard*(opt: i64?) -> i64 {
    guard opt != nil else {
        return -1;
    }
    return opt * 2;
}

fn main() -> void {
    let (sum, _) = calc_try(true);
    let b = Badge();
    b.label = "ok";
    let desc = format_item(b);
    let a = narrow_if(41);
    let c = narrow_if(nil);
    let d = narrow_guard(21);
    let e = narrow_guard(nil);
    print("sum=${sum}|desc=${desc}|if=${a},${c}|g=${d},${e}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/p51_e2e.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}

	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("p51_e2e")
	unit := gen.GenerateModule(mod, true)

	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "p51_e2e_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/p51_e2e.ow": src},
	}, bag)
	if err != nil {
		t.Fatalf("clang build failed: %v\ndiags:\n%v\n--- generated .m ---\n%s", err, bag.Err(), unit.Source)
	}
	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	want := "sum=50|desc=item:ok|if=42,-1|g=42,-1"
	if !strings.Contains(string(out), want) {
		t.Fatalf("got output:\n%s\nwant substring:\n%s", string(out), want)
	}
}

func TestP51GenericProtocolConstraintRejectsNonConforming(t *testing.T) {
	src := `
protocol Drawable* : NSObject {
    fn draw*() -> void;
}

class Plain* : NSObject {
    var x: i64;
    init(x: i64) { self.x = x; }
}

fn render*<T: Drawable>(item: T) -> void {
    return;
}

fn main() -> void {
    let p = Plain(x: 1);
    render(p);
    render(42);
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/p51_neg.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	_ = analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if !bag.HasErrors() {
		t.Fatalf("expected protocol constraint errors for non-conforming types")
	}
	errStr := bag.Err().Error()
	if !strings.Contains(errStr, "does not conform to protocol 'Drawable'") {
		t.Fatalf("expected conformance error message, got:\n%s", errStr)
	}
}
