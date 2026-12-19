package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenericsMonomorphizationEndToEnd(t *testing.T) {
	tmpBinDir := t.TempDir()
	owiftBin := filepath.Join(tmpBinDir, "owift")
	buildCmd := exec.Command("go", "build", "-o", owiftBin, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build owift binary: %v\n%s", err, string(out))
	}

	projDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projDir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}

	toml := `[package]
name = "generics_e2e"
entry = "src/main.ow"

[build]
macos_min = "11.0"
`
	utilOw := `object Box*<T> {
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

    func getFirst*() -> T {
        return self.first;
    }

    mutating func setSecond*(v: U) -> void {
        self.second = v;
    }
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

func identity*<T>(v: T) -> T {
    return v;
}
`
	mainOw := `import util
func main() -> void {
    var a: i64 = 1;
    var b: i64 = 2;
    util.swap(&a, &b);
    print("${a},${b}");
}
`
	testOw := `import util

object Point {
    var x: i64;
    var y: i64;
}

func test_generic_swap_and_clamp() -> void {
    var a: i64 = 10;
    var b: i64 = 42;
    util.swap<i64>(&a, &b);
    assertEq(a, 42);
    assertEq(b, 10);

    // Type argument inference
    util.swap(&a, &b);
    assertEq(a, 10);
    assertEq(b, 42);

    var f1: f32 = 1.5;
    var f2: f32 = 3.25;
    util.swap(&f1, &f2);
    assert(f1 > 3.0 && f2 < 2.0);

    assertEq(util.clampVal<i64>(100, 0, 50), 50);
    assertEq(util.clampVal(-5, 0, 50), 0);
    let cf: f32 = util.clampVal<f32>(2.5, 0.0, 1.0);
    assert(cf > 0.99 && cf < 1.01);
}

func test_generic_object_and_nested() -> void {
    var p: util.Pair<i64, f32> = util.Pair<i64, f32>(first: 7, second: 2.5);
    assertEq(p.getFirst(), 7);
    p.setSecond(9.5);
    assert(p.second > 9.0 && p.second < 10.0);

    var bx: util.Box<util.Pair<i64, f32>> = util.Box<util.Pair<i64, f32>>(value: p);
    assertEq(bx.get().first, 7);

    // Caller-local POD object as type argument to cross-module generic object
    let pt = Point(x: 3, y: 4);
    var ptBox: util.Box<Point> = util.Box<Point>(value: pt);
    assertEq(ptBox.get().x + ptBox.get().y, 7);
    ptBox.set(Point(x: 10, y: 20));
    assertEq(ptBox.get().x, 10);
}

func test_generic_arc_func() -> void {
    let s: String = util.identity<String>("owift-generics");
    assertEq(s, "owift-generics");
    let s2: String = util.identity("inferred");
    assertEq(s2, "inferred");
}
`
	for rel, content := range map[string]string{
		"owift.toml":          toml,
		"src/util.ow":         utilOw,
		"src/main.ow":         mainOw,
		"src/generics_test.ow": testOw,
	} {
		if err := os.WriteFile(filepath.Join(projDir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	testCmd := exec.Command(owiftBin, "test")
	testCmd.Dir = projDir
	out, err := testCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("owift test failed: %v\n%s", err, string(out))
	}
	outStr := string(out)
	for _, want := range []string{
		"[PASS] generics_test.test_generic_swap_and_clamp",
		"[PASS] generics_test.test_generic_object_and_nested",
		"[PASS] generics_test.test_generic_arc_func",
		"Tests: 3 passed, 0 failed",
	} {
		if !strings.Contains(outStr, want) {
			t.Errorf("expected %q in output, got:\n%s", want, outStr)
		}
	}
}
