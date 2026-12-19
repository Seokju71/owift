package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaggedEnumEndToEnd(t *testing.T) {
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
name = "tagged_enum_e2e"
entry = "src/main.ow"

[build]
macos_min = "11.0"
`
	typesOw := `enum Result* {
    case ok(i64);
    case err(String);
}

enum Shape* {
    case point;
    case circle(f64);
    case rect(f64, f64);
}

func divide*(a: i64, b: i64) -> Result {
    if b == 0 {
        return Result.err("division by zero");
    }
    return Result.ok(a / b);
}

@noarc func shapeArea*(s: Shape) -> f64 {
    switch s {
    case .point:
        return 0.0;
    case .circle(let r):
        return 3.0 * r * r;
    case .rect(let w, let h):
        return w * h;
    }
}
`
	mainOw := `import types
func main() -> void {
    let r = types.divide(10, 2);
    switch r {
    case .ok(let v):
        print("${v}");
    case .err(let msg):
        print(msg);
    }
}
`
	testOw := `import types

func test_arc_tagged_enum_result() -> void {
    let r1 = types.divide(84, 2);
    var out1: i64 = -1;
    switch r1 {
    case .ok(let v):
        out1 = v;
    case .err(_):
        out1 = -999;
    }
    assertEq(out1, 42);

    let r2 = types.divide(10, 0);
    var errMsg: String = "";
    switch r2 {
    case types.Result.ok(_):
        errMsg = "unexpected ok";
    case types.Result.err(let msg):
        errMsg = msg;
    }
    assertEq(errMsg, "division by zero");
}

func test_pod_tagged_enum_shape_noarc() -> void {
    let p = types.Shape.point;
    let c = types.Shape.circle(2.0);
    let r = types.Shape.rect(3.0, 4.0);

    assert(types.shapeArea(p) == 0.0);
    assert(types.shapeArea(c) == 12.0);
    assert(types.shapeArea(r) == 12.0);
}
`
	for rel, content := range map[string]string{
		"owift.toml":             toml,
		"src/types.ow":           typesOw,
		"src/main.ow":            mainOw,
		"src/tagged_enum_test.ow": testOw,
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
		"[PASS] tagged_enum_test.test_arc_tagged_enum_result",
		"[PASS] tagged_enum_test.test_pod_tagged_enum_shape_noarc",
		"Tests: 2 passed, 0 failed",
	} {
		if !strings.Contains(outStr, want) {
			t.Errorf("expected %q in output, got:\n%s", want, outStr)
		}
	}
}
