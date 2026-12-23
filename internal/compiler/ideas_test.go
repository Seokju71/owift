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

func TestImprovementWarningsW2001W2002W2003(t *testing.T) {
	src := `
enum State* : i32 {
    case idle = 0;
    case run = 1;
}

object BigPOD* {
    var a0: i64; var a1: i64; var a2: i64; var a3: i64;
    var a4: i64; var a5: i64; var a6: i64; var a7: i64;
    var a8: i64;
}

fn fallible*() -> (i64?, NSError?) {
    return (1, nil);
}

fn take_big*(b: BigPOD) -> i64 {
    return b.a0;
}

fn check_warnings*(s: State) -> i64 {
    fallible();
    let big = BigPOD();
    let _ = take_big(big);
    switch s {
    case .idle:
        return 0;
    case .run:
        return 1;
    default:
        return -1;
    }
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/warn_test.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	_ = analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("unexpected analyzer errors: %v", bag.Err())
	}
	var gotCodes []string
	for _, d := range bag.Diagnostics() {
		gotCodes = append(gotCodes, d.Code)
	}
	joined := strings.Join(gotCodes, ",")
	for _, want := range []string{"W2001", "W2002", "W2003"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected warning %s in %v (all diagnostics: %v)", want, gotCodes, bag.Diagnostics())
		}
	}
}

func TestNumericLiteralSuffixesEndToEnd(t *testing.T) {
	src := `
fn main() -> void {
    let a = 0.5f32;
    let b = 1.25f64;
    let c = 10u32;
    let d = 1_000_000i64;
    let e = 5u64;
    print("a=${a:.1f}|b=${b:.2f}|c=${c}|d=${d}|e=${e}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/suffix_e2e.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}
	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("suffix_e2e")
	unit := gen.GenerateModule(mod, true)

	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "suffix_e2e_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/suffix_e2e.ow": src},
	}, bag)
	if err != nil {
		t.Fatalf("build failed: %v\ndiags:\n%v\nsource:\n%s", err, bag.Err(), unit.Source)
	}
	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	want := "a=0.5|b=1.25|c=10|d=1000000|e=5"
	if !strings.Contains(string(out), want) {
		t.Fatalf("got output:\n%s\nwant substring:\n%s", string(out), want)
	}
}

func TestRawStringSingleLineDeferAndUnsafeEndToEnd(t *testing.T) {
	src := `
fn main() -> void {
    let raw = r"a\nb\t${not_interp}";
    var log = "";
    unsafe {
        log = raw;
    }
    defer print("deferred:${log}");
    print("first");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/opt_ideas_e2e.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}
	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("opt_ideas_e2e")
	unit := gen.GenerateModule(mod, true)

	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "opt_ideas_e2e_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/opt_ideas_e2e.ow": src},
	}, bag)
	if err != nil {
		t.Fatalf("build failed: %v\ndiags:\n%v\nsource:\n%s", err, bag.Err(), unit.Source)
	}
	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	want := "first\ndeferred:a\\nb\\t${not_interp}"
	if !strings.Contains(string(out), want) {
		t.Fatalf("got output:\n%q\nwant substring:\n%q", string(out), want)
	}
}

func TestDelayedInitLetDefiniteAssignment(t *testing.T) {
	validSrc := `
fn pick*(flag: bool) -> i64 {
    let x: i64;
    if flag {
        x = 10;
    } else {
        x = 20;
    }
    return x;
}

fn main() -> void {
    print("${pick(true)},${pick(false)}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/delayed_ok.ow", validSrc, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("unexpected analyzer errors: %v", bag.Err())
	}
	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("delayed_ok")
	unit := gen.GenerateModule(mod, true)
	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "delayed_ok_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/delayed_ok.ow": validSrc},
	}, bag)
	if err != nil {
		t.Fatalf("build failed: %v", err)
	}
	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if !strings.Contains(string(out), "10,20") {
		t.Fatalf("got %q, want 10,20", string(out))
	}

	// Negative: used before initialization & reassigned after init
	badSrc := `
fn bad*(flag: bool) -> i64 {
    let x: i64;
    if flag {
        x = 10;
    }
    let y: i64 = x;
    return y;
}
`
	bag2 := diagnostic.NewBag()
	f2 := parser.Parse("src/delayed_bad.ow", badSrc, bag2)
	_ = analyzer.NewChecker(bag2, nil).CheckFiles([]*ast.File{f2})
	if !bag2.HasErrors() {
		t.Fatalf("expected error for uninitialized 'let' used after incomplete if")
	}
	if !strings.Contains(bag2.Err().Error(), "before initialization") {
		t.Fatalf("expected 'before initialization' error, got: %v", bag2.Err())
	}
}

func TestLinkExportAndObjCContractEndToEnd(t *testing.T) {
	src := `
@link("m")

@export("owift_custom_add")
fn add*(a: i64, b: i64) -> i64 {
    return a + b;
}

fn main() -> void {
    let a: i64 = 19;
    var out: i64 = 0;
    @objc(brw: a, mut: out) {
        out = owift_custom_add(a, 23);
    }
    print("res=${out}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/ffi_attr_e2e.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	if len(f.Links) != 1 || f.Links[0] != "m" {
		t.Fatalf("expected file link ['m'], got %v", f.Links)
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}
	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("ffi_attr_e2e")
	unit := gen.GenerateModule(mod, true)
	cfg := config.Default()
	cfg.CLibs.Libs = append(cfg.CLibs.Libs, f.Links...)
	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "ffi_attr_e2e_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    cfg,
		SourceMap: sm,
		Sources:   map[string]string{"src/ffi_attr_e2e.ow": src},
	}, bag)
	if err != nil {
		t.Fatalf("build failed: %v\ndiags:\n%v\nsource:\n%s", err, bag.Err(), unit.Source)
	}
	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "res=42") {
		t.Fatalf("got %q, want res=42", string(out))
	}

	// Negative: immutable let variable passed as mut in @objc contract
	badSrc := `
fn main() -> void {
    let x: i64 = 1;
    @objc(mut: x) {
        x = 2;
    }
}
`
	bag2 := diagnostic.NewBag()
	f2 := parser.Parse("src/objc_contract_bad.ow", badSrc, bag2)
	_ = analyzer.NewChecker(bag2, nil).CheckFiles([]*ast.File{f2})
	if !bag2.HasErrors() || !strings.Contains(bag2.Err().Error(), "immutable 'let'") {
		t.Fatalf("expected immutable let error for @objc(mut: x), got: %v", bag2.Err())
	}
}

func TestFlagsDeclarationEndToEnd(t *testing.T) {
	src := `
flags WindowFlag* : usize {
    case titled = 1;
    case closable = 2;
    case resizable = 8;
}

fn main() -> void {
    let mask: usize = (WindowFlag.titled as usize) bitor (WindowFlag.resizable as usize);
    let hasClosable = (mask bitand (WindowFlag.closable as usize)) != 0;
    let hasResizable = (mask bitand (WindowFlag.resizable as usize)) != 0;
    print("mask=${mask}|closable=${hasClosable}|resizable=${hasResizable}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/flags_e2e.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}
	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("flags_e2e")
	unit := gen.GenerateModule(mod, true)
	if !strings.Contains(unit.Header, "NS_OPTIONS(") {
		t.Fatalf("expected NS_OPTIONS in generated header:\n%s", unit.Header)
	}
	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "flags_e2e_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/flags_e2e.ow": src},
	}, bag)
	if err != nil {
		t.Fatalf("build failed: %v\ndiags:\n%v\nsource:\n%s", err, bag.Err(), unit.Source)
	}
	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	want := "mask=9|closable=NO|resizable=YES"
	if !strings.Contains(string(out), want) {
		t.Fatalf("got %q, want %q", string(out), want)
	}
}
