package main

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseArgsFlagAfterInput(t *testing.T) {
	cfg, err := parseArgs([]string{"02_vars.ow", "-o", "/tmp/out_bin", "--release", "--bridge-cache", "cocoa.gob"})
	if err != nil {
		t.Fatalf("parseArgs returned error: %v", err)
	}
	if cfg.inputFile != "02_vars.ow" {
		t.Errorf("inputFile = %q, want %q", cfg.inputFile, "02_vars.ow")
	}
	if cfg.outputFile != "/tmp/out_bin" {
		t.Errorf("outputFile = %q, want %q", cfg.outputFile, "/tmp/out_bin")
	}
	if !cfg.release {
		t.Errorf("release = false, want true")
	}
	if cfg.bridgeCache != "cocoa.gob" {
		t.Errorf("bridgeCache = %q, want %q", cfg.bridgeCache, "cocoa.gob")
	}
}

func TestParseArgsDefaultOutput(t *testing.T) {
	cfg, err := parseArgs([]string{"/path/to/hello.ow"})
	if err != nil {
		t.Fatalf("parseArgs returned error: %v", err)
	}
	if cfg.outputFile != "hello" {
		t.Errorf("outputFile = %q, want %q", cfg.outputFile, "hello")
	}
}

func TestTranspileEmptyCommentFile(t *testing.T) {
	src, err := transpile("01_pipeline.ow", "// comment only\n")
	if err != nil {
		t.Fatalf("transpile failed: %v", err)
	}
	if !strings.Contains(src, "@autoreleasepool") {
		t.Errorf("expected @autoreleasepool in output:\n%s", src)
	}
}

func TestTranspileVarsAndPrint(t *testing.T) {
	src, err := transpile("02_vars.ow", "let x = 1 + 2 * 3\nprint(x)\n")
	if err != nil {
		t.Fatalf("transpile failed: %v", err)
	}
	required := []string{
		"#import <Cocoa/Cocoa.h>",
		`#line 1 "02_vars.ow"`,
		"NSInteger x = (1 + (2 * 3));",
		`owift_print([NSString stringWithFormat:@"%ld", (long)(x)]);`,
	}
	for _, want := range required {
		if !strings.Contains(src, want) {
			t.Errorf("transpiled Obj-C missing %q:\n%s", want, src)
		}
	}
}

func TestLoadUnitsHandlesCircularImport(t *testing.T) {
	tmpDir, err := ioutil.TempDir("", "owift_cycle_")
	if err != nil {
		t.Fatalf("TempDir failed: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	aPath := filepath.Join(tmpDir, "a.ow")
	bPath := filepath.Join(tmpDir, "b.ow")
	if err := ioutil.WriteFile(aPath, []byte("import \"b.ow\"\nfunc fa() -> Int { return 1 }\n"), 0644); err != nil {
		t.Fatalf("write a.ow: %v", err)
	}
	if err := ioutil.WriteFile(bPath, []byte("import \"a.ow\"\nfunc fb() -> Int { return 2 }\n"), 0644); err != nil {
		t.Fatalf("write b.ow: %v", err)
	}

	units, err := loadUnits(aPath, nil)
	if err != nil {
		t.Fatalf("loadUnits failed on circular import: %v", err)
	}
	if len(units) != 2 {
		t.Fatalf("expected 2 deduplicated units, got %d", len(units))
	}
}

func TestParseArgsAppBundleAndSubcommands(t *testing.T) {
	cfg, err := parseArgs([]string{"run", "app.ow", "--app", "--debug"})
	if err != nil {
		t.Fatalf("parseArgs returned error: %v", err)
	}
	if cfg.command != "run" || !cfg.appBundle || cfg.release || cfg.outputFile != "app.app" {
		t.Errorf("unexpected cfg for run --app --debug: %+v", cfg)
	}

	cfg2, err := parseArgs([]string{"build", "win.ow", "-o", "MyWin.app", "--release"})
	if err != nil {
		t.Fatalf("parseArgs returned error: %v", err)
	}
	if cfg2.command != "build" || !cfg2.appBundle || !cfg2.release || cfg2.outputFile != "MyWin.app" {
		t.Errorf("unexpected cfg for build -o MyWin.app: %+v", cfg2)
	}
}

func TestPrepareAppBundleCreatesInfoPlist(t *testing.T) {
	tmpDir, err := ioutil.TempDir("", "owift_bundle_")
	if err != nil {
		t.Fatalf("TempDir failed: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	bundlePath := filepath.Join(tmpDir, "DemoApp.app")
	execPath, err := prepareAppBundle(bundlePath)
	if err != nil {
		t.Fatalf("prepareAppBundle failed: %v", err)
	}
	wantExec := filepath.Join(bundlePath, "Contents", "MacOS", "DemoApp")
	if execPath != wantExec {
		t.Errorf("execPath = %q, want %q", execPath, wantExec)
	}
	plistBytes, err := ioutil.ReadFile(filepath.Join(bundlePath, "Contents", "Info.plist"))
	if err != nil {
		t.Fatalf("failed to read generated Info.plist: %v", err)
	}
	if !strings.Contains(string(plistBytes), "<string>DemoApp</string>") {
		t.Errorf("Info.plist missing CFBundleExecutable DemoApp:\n%s", string(plistBytes))
	}
}

func TestVersionFlagAndCommand(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"-v"}, {"--version"}} {
		cfg, err := parseArgs(args)
		if err != nil {
			t.Fatalf("parseArgs(%v) returned error: %v", args, err)
		}
		if cfg.command != "version" {
			t.Errorf("parseArgs(%v).command = %q, want %q", args, cfg.command, "version")
		}
	}
	ver := formatVersion()
	if !strings.Contains(ver, "0.1.0") || !strings.Contains(ver, "olancer") {
		t.Errorf("unexpected version string: %q", ver)
	}
}
