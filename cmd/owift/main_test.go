package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIInitBuildRunClean(t *testing.T) {
	dir := t.TempDir()

	if err := cmdInit(dir); err != nil {
		t.Fatalf("cmdInit failed: %v", err)
	}

	// `owift init` creates run.sh and derives package/bundle name from directory
	runShInfo, err := os.Stat(filepath.Join(dir, "run.sh"))
	if err != nil {
		t.Fatalf("missing run.sh from init: %v", err)
	}
	if runShInfo.Mode()&0o111 == 0 {
		t.Fatalf("run.sh is not executable: mode=%v", runShInfo.Mode())
	}

	// `owift build` outputs binary in `./dist/<pkg>`
	binPath, err := cmdBuild(dir, false, false, false, false, "")
	if err != nil {
		t.Fatalf("cmdBuild failed: %v", err)
	}
	wantDistDir := filepath.Join(dir, "dist")
	if filepath.Dir(binPath) != wantDistDir {
		t.Fatalf("build output should be in %s, got %s", wantDistDir, binPath)
	}

	out, err := exec.Command(binPath).CombinedOutput()
	if err != nil {
		t.Fatalf("running built binary failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "Hello from Owift, macOS!") {
		t.Fatalf("unexpected program output: %q", string(out))
	}

	// `owift build --app` outputs `<Name>.app` bundle at project root
	appDir, err := cmdBuild(dir, false, false, false, true, "")
	if err != nil {
		t.Fatalf("cmdBuild --app failed: %v", err)
	}
	if !strings.HasSuffix(appDir, ".app") {
		t.Fatalf("expected .app bundle path, got %s", appDir)
	}
	if _, err := os.Stat(filepath.Join(appDir, "Contents", "Info.plist")); err != nil {
		t.Fatalf("missing Info.plist in .app bundle: %v", err)
	}

	// `owift run` also emits binary inside `./dist/`
	runBin, err := cmdBuild(dir, false, false, true, false, "")
	if err != nil {
		t.Fatalf("cmdBuild run mode failed: %v", err)
	}
	if filepath.Dir(runBin) != wantDistDir {
		t.Fatalf("run binary should be in %s, got %s", wantDistDir, runBin)
	}

	if err := cmdClean(dir); err != nil {
		t.Fatalf("cmdClean failed: %v", err)
	}
	if _, err := os.Stat(binPath); !os.IsNotExist(err) {
		t.Fatalf("expected root binary %s to be cleaned", binPath)
	}
	if _, err := os.Stat(appDir); !os.IsNotExist(err) {
		t.Fatalf("expected .app bundle %s to be cleaned", appDir)
	}
}

func TestCLISingleFileMode(t *testing.T) {
	dir := t.TempDir()
	if err := cmdInit(dir); err != nil {
		t.Fatalf("init: %v", err)
	}

	binPath, err := cmdBuild(dir, true, false, true, false, filepath.Join(dir, "src", "main.ow"))
	if err != nil {
		t.Fatalf("single-file release build failed: %v", err)
	}
	out, err := exec.Command(binPath).CombinedOutput()
	if err != nil {
		t.Fatalf("single-file run failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "Hello from Owift, macOS!") {
		t.Fatalf("unexpected single-file output: %q", string(out))
	}
}

func TestCLINewCheckAndVersion(t *testing.T) {
	dir := t.TempDir()

	// 1. `owift new hello` -> auto-appends .ow
	if err := cmdNew(dir, []string{"hello"}); err != nil {
		t.Fatalf("cmdNew hello failed: %v", err)
	}
	helloPath := filepath.Join(dir, "hello.ow")
	data, err := os.ReadFile(helloPath)
	if err != nil || !strings.Contains(string(data), "Hello from Owift") {
		t.Fatalf("unexpected hello.ow content: %v", err)
	}

	// 2. Do not overwrite existing file
	if err := cmdNew(dir, []string{"hello.ow"}); err == nil {
		t.Fatalf("expected error when file already exists")
	}

	// 3. Reject non-.ow extension
	if err := cmdNew(dir, []string{"bad.txt"}); err == nil {
		t.Fatalf("expected error for .txt extension")
	}

	// 4. `owift new sub/util --lib`
	if err := cmdNew(dir, []string{"sub/util", "--lib"}); err != nil {
		t.Fatalf("cmdNew --lib failed: %v", err)
	}
	libData, err := os.ReadFile(filepath.Join(dir, "sub", "util.ow"))
	if err != nil || !strings.Contains(string(libData), "fn add*") {
		t.Fatalf("unexpected lib content: %v", err)
	}

	// 5. `owift check` passes on valid hello.ow and fails on invalid file
	if err := cmdCheck(dir, helloPath); err != nil {
		t.Fatalf("cmdCheck hello.ow failed: %v", err)
	}
	badPath := filepath.Join(dir, "bad.ow")
	_ = os.WriteFile(badPath, []byte("fn bad() -> void { let x = 1 }\n"), 0o644)
	if err := cmdCheck(dir, badPath); err == nil {
		t.Fatalf("expected cmdCheck to fail on missing semicolon")
	}

	// 6. `owift version`
	if err := cmdVersion(); err != nil {
		t.Fatalf("cmdVersion failed: %v", err)
	}
}

func TestCLIInstallToCustomDir(t *testing.T) {
	// Create a fake workspace containing libs/core/cocoa_ui/src/app.ow
	work := t.TempDir()
	libFile := filepath.Join(work, "libs", "core", "cocoa_ui", "src", "app.ow")
	if err := os.MkdirAll(filepath.Dir(libFile), 0o755); err != nil {
		t.Fatalf("mkdir libs failed: %v", err)
	}
	if err := os.WriteFile(libFile, []byte("fn ping*() -> i64 { return 1; }\n"), 0o644); err != nil {
		t.Fatalf("write lib file failed: %v", err)
	}

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd failed: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()
	if err := os.Chdir(work); err != nil {
		t.Fatalf("chdir failed: %v", err)
	}

	target := filepath.Join(t.TempDir(), "owift-home")
	if err := cmdInstall([]string{"--dir", target}); err != nil {
		t.Fatalf("cmdInstall failed: %v", err)
	}

	binInfo, err := os.Stat(filepath.Join(target, "bin", "owift"))
	if err != nil {
		t.Fatalf("installed binary missing: %v", err)
	}
	if binInfo.Mode().Perm()&0o111 == 0 {
		t.Fatalf("installed binary is not executable: mode=%v", binInfo.Mode())
	}
	for _, tier := range []string{"core", "vendor", "user"} {
		if st, err := os.Stat(filepath.Join(target, "libs", tier)); err != nil || !st.IsDir() {
			t.Fatalf("expected installed libs/%s directory: %v", tier, err)
		}
	}
	installedLib := filepath.Join(target, "libs", "core", "cocoa_ui", "src", "app.ow")
	if _, err := os.Stat(installedLib); err != nil {
		t.Fatalf("installed lib file missing: %v", err)
	}

	// Verify 5-tier resolution order: local ./vendor > global user > global vendor > global core
	t.Setenv("OWIFT_HOME", target)
	proj := t.TempDir()

	// 1. Bare name resolves to global core
	if got, want := resolveDependencyRoot(proj, "cocoa_ui", "cocoa_ui"), filepath.Join(target, "libs", "core", "cocoa_ui"); got != want {
		t.Fatalf("core fallback = %q, want %q", got, want)
	}
	// 2. Explicit tier path "core/cocoa_ui"
	if got, want := resolveDependencyRoot(proj, "cocoa_ui", "core/cocoa_ui"), filepath.Join(target, "libs", "core", "cocoa_ui"); got != want {
		t.Fatalf("explicit core/cocoa_ui = %q, want %q", got, want)
	}
	// 3. Global vendor overrides core
	vendorPkg := filepath.Join(target, "libs", "vendor", "cocoa_ui", "src")
	_ = os.MkdirAll(vendorPkg, 0o755)
	if got, want := resolveDependencyRoot(proj, "cocoa_ui", "cocoa_ui"), filepath.Join(target, "libs", "vendor", "cocoa_ui"); got != want {
		t.Fatalf("global vendor priority = %q, want %q", got, want)
	}
	// 4. Global user overrides global vendor
	userPkg := filepath.Join(target, "libs", "user", "cocoa_ui", "src")
	_ = os.MkdirAll(userPkg, 0o755)
	if got, want := resolveDependencyRoot(proj, "cocoa_ui", "cocoa_ui"), filepath.Join(target, "libs", "user", "cocoa_ui"); got != want {
		t.Fatalf("global user priority = %q, want %q", got, want)
	}
	// 5. Project-local ./vendor overrides global user
	localVendorPkg := filepath.Join(proj, "vendor", "cocoa_ui", "src")
	_ = os.MkdirAll(localVendorPkg, 0o755)
	if got, want := resolveDependencyRoot(proj, "cocoa_ui", "cocoa_ui"), filepath.Join(proj, "vendor", "cocoa_ui"); got != want {
		t.Fatalf("project-local vendor priority = %q, want %q", got, want)
	}
}
