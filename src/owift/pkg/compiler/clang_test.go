//go:build darwin
// +build darwin

package compiler

import (
	"io/ioutil"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildArgsDebug(t *testing.T) {
	opts := Options{
		InputFiles: []string{"owift_out.m"},
		OutputPath: "/tmp/out",
		Release:    false,
	}
	args := BuildArgs(opts)
	joined := strings.Join(args, " ")

	expectedTokens := []string{
		"-fobjc-arc",
		"-g",
		"-O0",
		"-mmacosx-version-min=10.14",
		"-fdiagnostics-format=clang",
		"-fno-color-diagnostics",
		"-framework Cocoa",
		"owift_out.m",
		"-o /tmp/out",
	}
	for _, tok := range expectedTokens {
		if !strings.Contains(joined, tok) {
			t.Errorf("expected debug args %q to contain %q", joined, tok)
		}
	}
}

func TestBuildArgsRelease(t *testing.T) {
	opts := Options{
		InputFiles: []string{"owift_out.m"},
		OutputPath: "/tmp/out",
		Release:    true,
	}
	args := BuildArgs(opts)
	joined := strings.Join(args, " ")

	if !strings.Contains(joined, "-O2") {
		t.Errorf("expected release args %q to contain -O2", joined)
	}
	if strings.Contains(joined, "-O0") {
		t.Errorf("did not expect release args %q to contain -O0", joined)
	}
}

func TestCompileSourceAndRun(t *testing.T) {
	tmpDir, err := ioutil.TempDir("", "owift_test_")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	outBin := filepath.Join(tmpDir, "hello_bin")
	src := `#import <Cocoa/Cocoa.h>
int main(int argc, const char *argv[]) {
    @autoreleasepool {
        printf("owift_clang_ok\n");
    }
    return 0;
}
`
	if _, err := CompileSource(src, Options{OutputPath: outBin}); err != nil {
		t.Fatalf("CompileSource failed: %v", err)
	}

	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("running compiled binary failed: %v (output: %s)", err, string(out))
	}
	if strings.TrimSpace(string(out)) != "owift_clang_ok" {
		t.Errorf("unexpected binary output: got %q, want %q", strings.TrimSpace(string(out)), "owift_clang_ok")
	}
}

func TestParseDiagnosticsAndLineReverseMapping(t *testing.T) {
	tmpDir, err := ioutil.TempDir("", "owift_diag_")
	if err != nil {
		t.Fatalf("TempDir failed: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	outBin := filepath.Join(tmpDir, "err_bin")
	src := `#import <Cocoa/Cocoa.h>
int main(int argc, const char *argv[]) {
    @autoreleasepool {
#line 6 "06_error.ow"
        NSWindow *win = [[NSWindow alloc] init];
#line 7 "06_error.ow"
        [win setTitl:@"Hello"];
    }
    return 0;
}
`
	raw, err := CompileSource(src, Options{OutputPath: outBin})
	if err == nil {
		t.Fatalf("expected clang error for invalid selector setTitl:, got nil")
	}
	diags := ParseDiagnostics(raw)
	if len(diags) == 0 {
		t.Fatalf("expected parsed diagnostics, got none (raw: %s)", raw)
	}
	found := false
	for _, d := range diags {
		if d.File == "06_error.ow" && d.Line == 7 && strings.Contains(d.Message, "setTitl:") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected diagnostic mapped to 06_error.ow:7 mentioning setTitl:, got: %+v", diags)
	}
}
