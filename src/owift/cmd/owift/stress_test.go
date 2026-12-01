package main

import (
	"io/ioutil"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStressEndToEndDebugAndRelease(t *testing.T) {
	stressFile := filepath.Join("..", "..", "testdata", "10_stress_test.ow")
	if _, err := os.Stat(stressFile); err != nil {
		t.Fatalf("missing stress test file %q: %v", stressFile, err)
	}

	tmpDir, err := ioutil.TempDir("", "owift_stress_")
	if err != nil {
		t.Fatalf("TempDir failed: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	profiles := []struct {
		name string
		flag string
	}{
		{"debug", "--debug"},
		{"release", "--release"},
	}

	for _, prof := range profiles {
		outBin := filepath.Join(tmpDir, "stress_"+prof.name)
		if err := run([]string{"build", stressFile, prof.flag, "-o", outBin}); err != nil {
			t.Fatalf("[%s] build failed: %v", prof.name, err)
		}

		out, err := exec.Command(outBin).CombinedOutput()
		if err != nil {
			t.Fatalf("[%s] execution failed: %v\noutput:\n%s", prof.name, err, string(out))
		}
		text := string(out)
		if strings.Contains(text, "[FAIL]") {
			t.Errorf("[%s] stress test reported failure:\n%s", prof.name, text)
		}
		if !strings.Contains(text, "STRESS_SUMMARY failures=0") {
			t.Errorf("[%s] missing expected summary line:\n%s", prof.name, text)
		}
	}
}

func TestStressErrorResilienceAndLineMapping(t *testing.T) {
	// 1. Multiple syntax errors collected without panicking
	badSyntax := "let = 1\nvar a 2\nfunc () {}\nlet ok = 3\n"
	_, err := transpile("multi_err.ow", badSyntax)
	if err == nil {
		t.Fatalf("expected parse errors, got nil")
	}
	errMsg := err.Error()
	if !strings.Contains(errMsg, "multi_err.ow:1:") || !strings.Contains(errMsg, "multi_err.ow:2:") {
		t.Errorf("expected errors from multiple lines, got:\n%s", errMsg)
	}

	// 2. Undeclared $symbol in @objc block caught before Clang
	badObjC := "let x = 1\n@objc {\n    NSLog(@\"%ld\", (long)$ghost);\n}\n"
	_, err = transpile("ghost.ow", badObjC)
	if err == nil || !strings.Contains(err.Error(), "$ghost") {
		t.Errorf("expected undeclared $ghost error, got: %v", err)
	}

	// 3. String escapes: quotes, backslash, escaped \$
	escSrc := "let s = \"quote=\\\"ok\\\" dollar=\\$100\"\nprint(s)\n"
	objc, err := transpile("esc.ow", escSrc)
	if err != nil {
		t.Fatalf("transpile failed for escaped string: %v", err)
	}
	if !strings.Contains(objc, `quote=\"ok\" dollar=$100`) {
		t.Errorf("unexpected escaped string output:\n%s", objc)
	}

	// 4. Clang #line reverse mapping on 06_error.ow
	errFile := filepath.Join("..", "..", "testdata", "06_error.ow")
	tmpDir, err := ioutil.TempDir("", "owift_err_map_")
	if err != nil {
		t.Fatalf("TempDir failed: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	err = run([]string{"build", errFile, "-o", filepath.Join(tmpDir, "err_bin")})
	if err == nil {
		t.Fatalf("expected Clang error for 06_error.ow, got nil")
	}
	if !strings.Contains(err.Error(), "06_error.ow:6:") {
		t.Errorf("expected error mapped to 06_error.ow:6:, got:\n%v", err)
	}
}
