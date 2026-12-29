package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirectFrameworkImportSingleFile(t *testing.T) {
	tmp := t.TempDir()
	srcPath := filepath.Join(tmp, "fw_demo.ow")
	src := `import Cocoa
import Accelerate

fn main() -> void {
    print("fw-ok");
}
`
	if err := os.WriteFile(srcPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	outBin, err := cmdBuild(tmp, false, false, false, false, srcPath)
	if err != nil {
		t.Fatalf("cmdBuild failed: %v", err)
	}
	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "fw-ok") {
		t.Fatalf("expected 'fw-ok', got: %s", string(out))
	}
}

func TestRecursiveDependenciesAndFrameworkMerge(t *testing.T) {
	tmp := t.TempDir()

	// pkg_leaf declares Accelerate framework via `import Accelerate` and exports leaf_val
	leafDir := filepath.Join(tmp, "pkg_leaf")
	if err := os.MkdirAll(filepath.Join(leafDir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	leafToml := `[package]
name = "pkg_leaf"
entry = "src/leaf.ow"

[build]
macos_min = "11.0"
arch = "x86_64"
frameworks = ["Foundation"]
`
	leafSrc := `import Accelerate

@noarc fn leaf_val*() -> i64 {
    return 42;
}
`
	if err := os.WriteFile(filepath.Join(leafDir, "owift.toml"), []byte(leafToml), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(leafDir, "src", "leaf.ow"), []byte(leafSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	// pkg_mid depends on pkg_leaf
	midDir := filepath.Join(tmp, "pkg_mid")
	if err := os.MkdirAll(filepath.Join(midDir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	midToml := `[package]
name = "pkg_mid"
entry = "src/mid.ow"

[build]
macos_min = "11.0"
arch = "x86_64"
frameworks = ["Foundation"]

[dependencies]
pkg_leaf = "../pkg_leaf"
`
	midSrc := `import pkg_leaf.leaf as leaf

fn mid_val*() -> i64 {
    return leaf.leaf_val() + 1;
}
`
	if err := os.WriteFile(filepath.Join(midDir, "owift.toml"), []byte(midToml), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(midDir, "src", "mid.ow"), []byte(midSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	// app depends ONLY on pkg_mid (should transitively load pkg_leaf and merge Accelerate)
	appDir := filepath.Join(tmp, "app")
	if err := os.MkdirAll(filepath.Join(appDir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	appToml := `[package]
name = "app"
entry = "src/main.ow"

[build]
macos_min = "11.0"
arch = "x86_64"
frameworks = ["Foundation"]

[dependencies]
pkg_mid = "../pkg_mid"
`
	appSrc := `import pkg_mid.mid as mid

fn main() -> void {
    print("rec=${mid.mid_val()}");
}
`
	if err := os.WriteFile(filepath.Join(appDir, "owift.toml"), []byte(appToml), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "src", "main.ow"), []byte(appSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	outBin, err := cmdBuild(appDir, false, false, false, false, "")
	if err != nil {
		t.Fatalf("cmdBuild failed: %v", err)
	}
	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "rec=43") {
		t.Fatalf("expected 'rec=43', got: %s", string(out))
	}
}

func TestAutoResolveVendorPackageWithoutTomlDependencies(t *testing.T) {
	tmp := t.TempDir()

	// Place a vendor package at ./vendor/myvec/ (not listed in owift.toml)
	vendorDir := filepath.Join(tmp, "vendor", "myvec")
	if err := os.MkdirAll(filepath.Join(vendorDir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	vendorToml := `[package]
name = "myvec"
entry = "src/vec.ow"

[build]
macos_min = "11.0"
arch = "x86_64"
frameworks = ["Foundation", "Accelerate"]
`
	vendorSrc := `@noarc fn add_one*(x: i64) -> i64 {
    return x + 1;
}
`
	if err := os.WriteFile(filepath.Join(vendorDir, "owift.toml"), []byte(vendorToml), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vendorDir, "src", "vec.ow"), []byte(vendorSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	// Single-file or project with NO [dependencies] section
	appSrc := `import myvec.vec as mv

fn main() -> void {
    print("auto=${mv.add_one(9)}");
}
`
	appToml := `[package]
name = "auto_app"
entry = "src/main.ow"

[build]
macos_min = "11.0"
arch = "x86_64"
`
	if err := os.MkdirAll(filepath.Join(tmp, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "owift.toml"), []byte(appToml), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "src", "main.ow"), []byte(appSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	outBin, err := cmdBuild(tmp, false, false, false, false, "")
	if err != nil {
		t.Fatalf("cmdBuild failed: %v", err)
	}
	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "auto=10") {
		t.Fatalf("expected 'auto=10', got: %s", string(out))
	}
}
