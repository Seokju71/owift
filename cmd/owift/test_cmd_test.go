package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestOwiftTestRunnerPassAndFail(t *testing.T) {
	// Build owift binary once into temp dir for real CLI E2E execution
	tmpBinDir := t.TempDir()
	owiftBin := filepath.Join(tmpBinDir, "owift")
	buildCmd := exec.Command("go", "build", "-o", owiftBin, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build owift binary: %v\n%s", err, string(out))
	}

	// 1. Project mode: owift.toml + src/math.ow + src/main.ow + src/math_test.ow
	projDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projDir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	toml := `[package]
name = "demo_test_proj"
entry = "src/main.ow"

[build]
macos_min = "11.0"
`
	mathOw := `func add*(a: i64, b: i64) -> i64 {
    return a + b;
}

func greet*(name: String) -> String {
    return "Hello, " + name;
}
`
	mainOw := `import math
func main() -> Void {
    print(math.greet("World"));
}
`
	mathTestOw := `import math

func test_add() -> Void {
    assert(math.add(2, 3) == 5);
    assertEq(math.add(-1, 1), 0, "sum should be zero");
}

func test_greet() -> Void {
    assertEq(math.greet("Owift"), "Hello, Owift");
}
`
	for rel, content := range map[string]string{
		"owift.toml":        toml,
		"src/math.ow":       mathOw,
		"src/main.ow":       mainOw,
		"src/math_test.ow":  mathTestOw,
	} {
		if err := os.WriteFile(filepath.Join(projDir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	testCmd := exec.Command(owiftBin, "test")
	testCmd.Dir = projDir
	out, err := testCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("owift test failed unexpectedly: %v\n%s", err, string(out))
	}
	outStr := string(out)
	for _, want := range []string{
		"[PASS] math_test.test_add",
		"[PASS] math_test.test_greet",
		"Tests: 2 passed, 0 failed",
	} {
		if !strings.Contains(outStr, want) {
			t.Errorf("expected %q in owift test output, got:\n%s", want, outStr)
		}
	}

	// Ensure normal `owift check` ignores *_test.ow cleanly
	chkCmd := exec.Command(owiftBin, "check")
	chkCmd.Dir = projDir
	if chkOut, err := chkCmd.CombinedOutput(); err != nil {
		t.Fatalf("owift check failed on project with *_test.ow: %v\n%s", err, string(chkOut))
	}

	// 2. Single-file failing test must report failure location and exit non-zero
	failFile := filepath.Join(t.TempDir(), "fail_test.ow")
	failSrc := `
func test_ok() -> Void {
    assert(true);
}

func test_broken() -> Void {
    assertEq(1 + 1, 3, "math broke");
}
`
	if err := os.WriteFile(failFile, []byte(failSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	failCmd := exec.Command(owiftBin, "test", failFile)
	failOut, failErr := failCmd.CombinedOutput()
	if failErr == nil {
		t.Fatalf("expected owift test to exit non-zero on failing test, output:\n%s", string(failOut))
	}
	failStr := string(failOut)
	for _, want := range []string{
		"[PASS] fail_test.test_ok",
		"FAIL fail_test.ow:7: math broke",
		"[FAIL] fail_test.test_broken",
		"Tests: 1 passed, 1 failed",
	} {
		if !strings.Contains(failStr, want) {
			t.Errorf("expected %q in failing test output, got:\n%s", want, failStr)
		}
	}
}
