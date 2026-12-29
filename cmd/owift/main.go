package main

import (
	_ "embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"owift/internal/analyzer"
	"owift/internal/ast"
	"owift/internal/bridge"
	"owift/internal/codegen"
	"owift/internal/compiler"
	"owift/internal/config"
	"owift/internal/diagnostic"
	"owift/internal/lsp"
	"owift/internal/parser"
	"owift/internal/stdlib"
)

const owiftVersion = "v0.4.0"

//go:embed templates/owift.toml
var tmplOwiftToml string

//go:embed templates/main.ow
var tmplMainOw string

const tmplNewLibOw = `// Library module template
fn add*(a: i64, b: i64) -> i64 {
    return a + b;
}
`

const tmplRunSh = `#!/usr/bin/env bash
set -euo pipefail

APP_BUNDLE="%s.app"
BIN_NAME="%s"

find_owift() {
    if [[ -n "${OWIFT_BIN:-}" && -x "$OWIFT_BIN" ]]; then
        echo "$OWIFT_BIN"
        return 0
    fi
    if command -v owift >/dev/null 2>&1; then
        command -v owift
        return 0
    fi
    local dir="$PWD"
    while [[ "$dir" != "/" ]]; do
        if [[ -x "$dir/bin/owift" ]]; then
            echo "$dir/bin/owift"
            return 0
        fi
        dir="$(dirname "$dir")"
    done
    return 1
}

OWIFT="$(find_owift || true)"

if [[ "${1:-}" == "--app" ]]; then
    if [[ -z "$OWIFT" ]]; then
        echo "owift binary not found (set OWIFT_BIN or add owift to PATH)" >&2
        exit 1
    fi
    "$OWIFT" build --app
    exec open "$APP_BUNDLE"
fi

if [[ -x "./$BIN_NAME" && "${1:-}" == "--bin" ]]; then
    exec "./$BIN_NAME"
fi

if [[ -n "$OWIFT" ]]; then
    exec "$OWIFT" run "$@"
fi

if [[ -x "./$BIN_NAME" ]]; then
    exec "./$BIN_NAME"
fi

echo "owift binary not found and ./$BIN_NAME not built yet." >&2
exit 1
`

func main() {
	if err := runCLI(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runCLI(args []string) error {
	if len(args) == 0 {
		printUsage()
		return nil
	}

	switch args[0] {
	case "init":
		return cmdInit(".")
	case "new":
		return cmdNew(".", args[1:])
	case "check":
		_, _, _, singleFile := parseBuildFlags(args[1:])
		return cmdCheck(".", singleFile)
	case "version":
		return cmdVersion()
	case "build":
		release, verbose, appBundle, singleFile := parseBuildFlags(args[1:])
		outPath, err := cmdBuild(".", release, verbose, false, appBundle, singleFile)
		if err != nil {
			return err
		}
		fmt.Printf("Built: %s\n", outPath)
		return nil
	case "run":
		buildArgs, progArgs := splitPassThroughArgs(args[1:])
		release, verbose, _, singleFile := parseBuildFlags(buildArgs)
		binPath, err := cmdBuild(".", release, verbose, true, false, singleFile)
		if err != nil {
			return err
		}
		cmd := exec.Command(binPath, progArgs...)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Stdin = os.Stdin
		return cmd.Run()
	case "test":
		return cmdTest(".", args[1:])
	case "fmt":
		return cmdFmt(".", args[1:])
	case "watch":
		return cmdWatch(".", args[1:])
	case "lsp":
		return lsp.NewServer(os.Stdin, os.Stdout, resolveDependencyRoot).Serve()
	case "wrap":
		return cmdWrap(args[1:])
	case "clean":
		return cmdClean(".")
	case "install":
		return cmdInstall(args[1:])
	case "--rebuild-cache":
		return cmdRebuildCache("10.9")
	case "-h", "--help", "help":
		printUsage()
		return nil
	default:
		return fmt.Errorf("unknown command %q (try: init, new, check, build, run, test, fmt, watch, lsp, wrap, clean, install, version, --rebuild-cache)", args[0])
	}
}

func printUsage() {
	fmt.Printf("owift %s — Swift-style to Objective-C/C transpiler\n\n", owiftVersion)
	fmt.Println("Usage:")
	fmt.Println("  owift init")
	fmt.Println("  owift new   <name> [--lib]")
	fmt.Println("  owift check [file.ow]")
	fmt.Println("  owift build [--debug | --release] [--app] [--verbose] [file.ow]")
	fmt.Println("  owift run   [--debug | --release] [--verbose] [file.ow]")
	fmt.Println("  owift test  [--verbose] [path]")
	fmt.Println("  owift fmt   [--check | --stdout] [paths...]")
	fmt.Println("  owift watch [file.ow]")
	fmt.Println("  owift lsp")
	fmt.Println("  owift wrap  <header.h> [--name <pkg>] [--out <dir>] [--prefix p1,p2] [--lib l1,l2] [--framework f1,f2]")
	fmt.Println("  owift clean")
	fmt.Println("  owift install [--dir <path>]")
	fmt.Println("  owift version")
	fmt.Println("  owift --rebuild-cache")
}

func splitPassThroughArgs(args []string) (buildArgs, progArgs []string) {
	for i, a := range args {
		if a == "--" {
			return args[:i], args[i+1:]
		}
	}
	return args, nil
}

func parseBuildFlags(args []string) (release, verbose, appBundle bool, singleFile string) {
	for _, a := range args {
		switch a {
		case "--release":
			release = true
		case "--debug":
			release = false
		case "--verbose":
			verbose = true
		case "--app":
			appBundle = true
		default:
			if strings.HasSuffix(a, ".ow") {
				singleFile = a
			}
		}
	}
	return release, verbose, appBundle, singleFile
}

func cmdInit(root string) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		absRoot = root
	}
	dirName := filepath.Base(absRoot)
	pkgName := sanitizePkgName(dirName)

	tomlPath := filepath.Join(root, "owift.toml")
	srcDir := filepath.Join(root, "src")
	mainPath := filepath.Join(srcDir, "main.ow")
	runShPath := filepath.Join(root, "run.sh")

	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(tomlPath); os.IsNotExist(err) {
		tomlContent := strings.Replace(tmplOwiftToml, `name = "hello_owift"`, fmt.Sprintf(`name = %q`, pkgName), 1)
		if config.DefaultArch() == "arm64" {
			tomlContent = strings.Replace(tomlContent, `macos_min = "10.9"`, `macos_min = "11.0"`, 1)
			tomlContent = strings.Replace(tomlContent, `arch = "x86_64"`, `arch = "arm64"`, 1)
		}
		tomlContent += fmt.Sprintf("\n[bundle]\nname = %q\nidentifier = %q\n", dirName, "com.owift."+strings.ReplaceAll(pkgName, "_", "-"))
		if err := os.WriteFile(tomlPath, []byte(tomlContent), 0o644); err != nil {
			return err
		}
	}
	if _, err := os.Stat(mainPath); os.IsNotExist(err) {
		if err := os.WriteFile(mainPath, []byte(tmplMainOw), 0o644); err != nil {
			return err
		}
	}
	if _, err := os.Stat(runShPath); os.IsNotExist(err) {
		sh := fmt.Sprintf(tmplRunSh, dirName, pkgName)
		if err := os.WriteFile(runShPath, []byte(sh), 0o755); err != nil {
			return err
		}
	}
	fmt.Printf("Initialized owift project (owift.toml, src/main.ow, run.sh)\n")
	return nil
}

func sanitizePkgName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else if r == '-' || r == ' ' {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "hello_owift"
	}
	if out[0] >= '0' && out[0] <= '9' {
		return "app_" + out
	}
	return out
}

func cmdNew(root string, args []string) error {
	var target string
	isLib := false
	for _, a := range args {
		if a == "--lib" {
			isLib = true
		} else if !strings.HasPrefix(a, "-") && target == "" {
			target = a
		}
	}
	if target == "" {
		return fmt.Errorf("usage: owift new <name> [--lib]")
	}

	ext := filepath.Ext(target)
	if ext == "" {
		target += ".ow"
	} else if ext != ".ow" {
		return fmt.Errorf("unsupported file extension %q (use .ow or omit extension)", ext)
	}

	fullPath := target
	if !filepath.IsAbs(fullPath) {
		fullPath = filepath.Join(root, target)
	}
	if _, err := os.Stat(fullPath); err == nil {
		return fmt.Errorf("file %s already exists", target)
	}
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		return err
	}

	content := tmplMainOw
	if isLib {
		content = tmplNewLibOw
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		return err
	}
	fmt.Printf("Created %s\n", target)
	return nil
}

func cmdVersion() error {
	clangPath := compiler.ResolveClangPath("")
	sdkOut, err := exec.Command("xcrun", "--show-sdk-path").Output()
	sdk := strings.TrimSpace(string(sdkOut))
	if err != nil || sdk == "" {
		sdk = "(unknown)"
	}
	fmt.Printf("owift %s (%s/%s)\nclang: %s\nsdk:   %s\n", owiftVersion, runtime.GOOS, runtime.GOARCH, clangPath, sdk)
	return nil
}

func cmdCheck(root, singleFile string) error {
	analysis, _, _, _, _, _, _, err := analyzeProject(root, singleFile)
	if err != nil {
		return err
	}
	fmt.Printf("OK: checked %d module(s) with 0 errors\n", analysis.Modules.Len())
	return nil
}

func cmdClean(root string) error {
	buildDir := filepath.Join(root, ".owift-build")
	if err := os.RemoveAll(buildDir); err != nil {
		return err
	}
	if cfg, err := config.LoadFile(filepath.Join(root, "owift.toml")); err == nil {
		_ = os.Remove(filepath.Join(root, cfg.Package.Name))
		_ = os.Remove(filepath.Join(root, "dist", cfg.Package.Name))
		appName := cfg.Bundle.Name
		if appName == "" {
			appName = cfg.Package.Name
		}
		_ = os.RemoveAll(filepath.Join(root, appName+".app"))
		_ = os.RemoveAll(filepath.Join(root, "dist", appName+".app"))
	}
	fmt.Println("Cleaned .owift-build/ and build outputs")
	return nil
}

func cmdRebuildCache(macOSMin string) error {
	dir, err := bridge.DefaultCacheDir()
	if err != nil {
		return err
	}
	reg := bridge.NewRegistry("12.0", macOSMin)
	bridge.ApplyBuiltins(reg)
	path, err := bridge.SaveCache(dir, reg)
	if err != nil {
		return err
	}
	fmt.Printf("Rebuilt Cocoa bridge cache: %s\n", path)
	return nil
}

func defaultOwiftHome() (string, error) {
	if env := strings.TrimSpace(os.Getenv("OWIFT_HOME")); env != "" {
		return env, nil
	}
	return "/usr/local/owift", nil
}

func cmdInstall(args []string) error {
	targetHome, err := defaultOwiftHome()
	if err != nil {
		return err
	}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--dir", "--prefix":
			if i+1 >= len(args) {
				return fmt.Errorf("flag %s requires a directory path", args[i])
			}
			i++
			targetHome = args[i]
		default:
			if strings.HasPrefix(args[i], "--dir=") {
				targetHome = strings.TrimPrefix(args[i], "--dir=")
			} else if strings.HasPrefix(args[i], "--prefix=") {
				targetHome = strings.TrimPrefix(args[i], "--prefix=")
			} else {
				return fmt.Errorf("unknown install option %q (usage: owift install [--dir <path>])", args[i])
			}
		}
	}

	absTarget, err := filepath.Abs(targetHome)
	if err != nil {
		return err
	}
	binDir := filepath.Join(absTarget, "bin")
	dstBin := filepath.Join(binDir, "owift")

	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to locate running owift binary: %w", err)
	}
	if resolved, rErr := filepath.EvalSymlinks(exePath); rErr == nil {
		exePath = resolved
	}

	if err := os.MkdirAll(binDir, 0o755); err != nil {
		if os.IsPermission(err) {
			return fmt.Errorf("failed to create %s: %w (try 'sudo owift install' or 'owift install --dir ~/.owift')", binDir, err)
		}
		return fmt.Errorf("failed to create %s: %w", binDir, err)
	}
	if !sameFilePath(exePath, dstBin) {
		if err := copyFileAtomic(exePath, dstBin, 0o755); err != nil {
			return fmt.Errorf("failed to install binary to %s: %w", dstBin, err)
		}
	}
	fmt.Printf("Installed owift binary: %s\n", dstBin)

	// Locate libs/ from current directory or executable's parent (e.g. bin/owift -> ../libs)
	var srcLibs string
	candidates := []string{
		filepath.Join(".", "libs"),
		filepath.Join(filepath.Dir(exePath), "..", "libs"),
	}
	for _, cand := range candidates {
		if absCand, aErr := filepath.Abs(cand); aErr == nil {
			if st, sErr := os.Stat(absCand); sErr == nil && st.IsDir() {
				srcLibs = absCand
				break
			}
		}
	}
	dstLibs := filepath.Join(absTarget, "libs")
	for _, tier := range []string{"core", "vendor", "user"} {
		if err := os.MkdirAll(filepath.Join(dstLibs, tier), 0o755); err != nil {
			return fmt.Errorf("failed to create %s/%s: %w", dstLibs, tier, err)
		}
	}
	if srcLibs != "" {
		if !sameFilePath(srcLibs, dstLibs) {
			if err := copyDir(srcLibs, dstLibs); err != nil {
				return fmt.Errorf("failed to install libs to %s: %w", dstLibs, err)
			}
		}
		fmt.Printf("Installed libs:         %s (core, vendor, user)\n", dstLibs)
	} else {
		fmt.Printf("Initialized libs:       %s (core, vendor, user)\n", dstLibs)
	}

	if !pathContainsDir(os.Getenv("PATH"), binDir) {
		fmt.Printf("\nAdd owift to your PATH (e.g. in ~/.zshrc):\n  export PATH=\"%s:$PATH\"\n", binDir)
	}
	return nil
}

func sameFilePath(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	return aa == bb
}

func pathContainsDir(pathEnv, dir string) bool {
	cleanDir := filepath.Clean(dir)
	for _, entry := range filepath.SplitList(pathEnv) {
		if filepath.Clean(entry) == cleanDir {
			return true
		}
	}
	return false
}

func copyFileAtomic(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dst), ".owift-install-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return copyFileAtomic(p, target, info.Mode().Perm())
	})
}

func resolveDependencyRoot(projectRoot, depName, depRel string) string {
	// 1. Explicit relative or absolute path
	depRoot := depRel
	if !filepath.IsAbs(depRoot) {
		depRoot = filepath.Join(projectRoot, depRel)
	}
	if st, err := os.Stat(filepath.Join(depRoot, "src")); err == nil && st.IsDir() {
		return depRoot
	}

	lookupName := strings.TrimPrefix(depRel, "@std/")
	if depRel == "@std" {
		lookupName = depName
	}

	// 2. Project-local ./vendor/<name> override
	localVendor := filepath.Join(projectRoot, "vendor", lookupName)
	if st, err := os.Stat(filepath.Join(localVendor, "src")); err == nil && st.IsDir() {
		return localVendor
	}

	// 3-5. Global installed libs ($OWIFT_HOME/libs, <exe>/../libs, /usr/local/owift/libs, ~/.owift/libs)
	// Search order: explicit tier path (e.g. core/cocoa_ui, vendor/sdl2) -> user -> vendor -> core
	var libDirs []string
	if env := strings.TrimSpace(os.Getenv("OWIFT_HOME")); env != "" {
		libDirs = append(libDirs, filepath.Join(env, "libs"))
	}
	if exe, err := os.Executable(); err == nil {
		if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil {
			exe = resolved
		}
		libDirs = append(libDirs, filepath.Join(filepath.Dir(exe), "..", "libs"))
	}
	libDirs = append(libDirs, "/usr/local/owift/libs")
	if home, err := os.UserHomeDir(); err == nil {
		libDirs = append(libDirs, filepath.Join(home, ".owift", "libs"))
	}
	if cwd, err := os.Getwd(); err == nil {
		libDirs = append(libDirs, filepath.Join(cwd, "libs"))
	}

	for _, ld := range libDirs {
		// Explicit path under libs/ (e.g. "core/cocoa_ui", "vendor/sdl2", "user/myutil")
		direct := filepath.Join(ld, lookupName)
		if st, err := os.Stat(filepath.Join(direct, "src")); err == nil && st.IsDir() {
			return direct
		}
		// Tiered fallback: user > vendor > core
		for _, tier := range []string{"user", "vendor", "core"} {
			cand := filepath.Join(ld, tier, lookupName)
			if st, err := os.Stat(filepath.Join(cand, "src")); err == nil && st.IsDir() {
				return cand
			}
		}
	}
	return depRoot
}

// resolveStdImports automatically discovers and loads `std.*` modules imported
// by any parsed file (and transitively by std modules themselves), allowing
// single-file scripts and projects without explicit owift.toml dependencies
// to use `import std.json`, `import std.fs`, `import std.process`, etc.
func resolveStdImports(
	projectRoot string,
	parsedFiles []*ast.File,
	sources map[string]string,
	bag *diagnostic.Bag,
) ([]*ast.File, error) {
	loaded := make(map[string]bool, len(parsedFiles))
	for _, f := range parsedFiles {
		loaded[analyzer.DeriveModuleName(f.Path)] = true
	}

	var stdSrcDir string
	stdResolved := false

	queue := append([]*ast.File(nil), parsedFiles...)
	for len(queue) > 0 {
		f := queue[0]
		queue = queue[1:]

		for _, d := range f.Decls {
			imp, ok := d.(*ast.ImportDecl)
			if !ok || len(imp.Path) < 2 || imp.Path[0] != "std" {
				continue
			}
			modName := analyzer.ImportPathToModule(imp.Path)
			if loaded[modName] {
				continue
			}

			if !stdResolved {
				stdRoot := resolveDependencyRoot(projectRoot, "std", "@std")
				cand := filepath.Join(stdRoot, "src")
				if st, err := os.Stat(cand); err == nil && st.IsDir() {
					stdSrcDir = cand
				}
				stdResolved = true
			}
			relParts := append([]string(nil), imp.Path[1:]...)
			relPath := filepath.Join(relParts...) + ".ow"
			var data []byte
			var err error
			if stdSrcDir != "" {
				diskPath := filepath.Join(stdSrcDir, relPath)
				data, err = os.ReadFile(diskPath)
				if err != nil && !os.IsNotExist(err) {
					return nil, fmt.Errorf("failed to read std module %s: %w", strings.Join(imp.Path, "."), err)
				}
			}
			if data == nil {
				if emb, ok := stdlib.Read(relPath); ok {
					data = emb
				} else {
					// Let analyzer report missing module with source position
					continue
				}
			}

			logicalPath := filepath.ToSlash(filepath.Join("std", relPath))
			srcText := string(data)
			sources[logicalPath] = srcText
			stdFile := parser.Parse(logicalPath, srcText, bag)
			loaded[modName] = true
			parsedFiles = append(parsedFiles, stdFile)
			queue = append(queue, stdFile)
		}
	}

	return parsedFiles, nil
}

type sourceEntry struct {
	logicalPath string
	diskPath    string
}

// collectDependencyEntries recursively loads [dependencies] (BFS) across
// transitive owift.toml manifests, preventing cycles and diamond duplicates,
// and merges each dependency's [build].frameworks and [c_libs] into cfg.
func collectDependencyEntries(projectRoot string, cfg *config.Config) ([]sourceEntry, error) {
	type depItem struct {
		baseDir string
		name    string
		rel     string
	}
	var queue []depItem
	for depName, depRel := range cfg.Dependencies {
		queue = append(queue, depItem{baseDir: projectRoot, name: depName, rel: depRel})
	}

	visitedRoots := make(map[string]bool)
	visitedNames := make(map[string]bool)
	if absProj, err := filepath.Abs(projectRoot); err == nil {
		visitedRoots[absProj] = true
	}

	var entries []sourceEntry
	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]

		depRoot := resolveDependencyRoot(item.baseDir, item.name, item.rel)
		absRoot, err := filepath.Abs(depRoot)
		if err != nil {
			absRoot = depRoot
		}
		if visitedRoots[absRoot] {
			continue
		}
		visitedRoots[absRoot] = true

		mergeDepCLibs(cfg, depRoot)
		depSrc := filepath.Join(depRoot, "src")
		if _, err := os.Stat(depSrc); err != nil {
			return nil, fmt.Errorf("dependency %q src directory not found at %s", item.name, depSrc)
		}
		if !visitedNames[item.name] {
			visitedNames[item.name] = true
			err = filepath.WalkDir(depSrc, func(p string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if !d.IsDir() && strings.HasSuffix(p, ".ow") && !strings.HasSuffix(p, "_test.ow") {
					relInside, _ := filepath.Rel(depSrc, p)
					logical := filepath.ToSlash(filepath.Join(item.name, relInside))
					entries = append(entries, sourceEntry{logicalPath: logical, diskPath: p})
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
		}

		if depCfg, err := config.LoadFile(filepath.Join(depRoot, "owift.toml")); err == nil {
			for subName, subRel := range depCfg.Dependencies {
				queue = append(queue, depItem{baseDir: depRoot, name: subName, rel: subRel})
			}
		}
	}
	return entries, nil
}

func macOSFrameworkRoots() []string {
	var roots []string
	if out, err := exec.Command("xcrun", "--show-sdk-path").Output(); err == nil {
		sdk := strings.TrimSpace(string(out))
		if sdk != "" {
			roots = append(roots, filepath.Join(sdk, "System", "Library", "Frameworks"))
		}
	}
	roots = append(roots,
		"/Applications/Xcode.app/Contents/Developer/Platforms/MacOSX.platform/Developer/SDKs/MacOSX.sdk/System/Library/Frameworks",
		"/System/Library/Frameworks",
	)
	return roots
}

// resolveFrameworkImports scans parsed files for single-segment unaliased
// imports (e.g. `import Cocoa`, `import OpenGL`, `import AudioToolbox`) that
// match a macOS SDK .framework and are not already local Owift modules, then
// appends them to cfg.Build.Frameworks automatically.
func resolveFrameworkImports(cfg *config.Config, parsedFiles []*ast.File) {
	if cfg == nil || len(parsedFiles) == 0 {
		return
	}
	knownMods := make(map[string]bool, len(parsedFiles))
	for _, f := range parsedFiles {
		knownMods[analyzer.DeriveModuleName(f.Path)] = true
	}

	var roots []string
	rootsLoaded := false

	for _, f := range parsedFiles {
		for _, d := range f.Decls {
			imp, ok := d.(*ast.ImportDecl)
			if !ok || len(imp.Path) != 1 || imp.Alias != "" {
				continue
			}
			name := imp.Path[0]
			if knownMods[name] {
				continue
			}
			if !rootsLoaded {
				roots = macOSFrameworkRoots()
				rootsLoaded = true
			}
			for _, r := range roots {
				cand := filepath.Join(r, name+".framework")
				if st, err := os.Stat(cand); err == nil && st.IsDir() {
					appendUniqueStr(&cfg.Build.Frameworks, name)
					break
				}
			}
		}
	}
}

// resolvePackageImports automatically discovers and loads external packages
// from `./vendor/<pkg>` or global `libs/{user,vendor,core}/<pkg>` when source
// files import `<pkg>.<mod>` without listing `<pkg>` in owift.toml
// `[dependencies]`. It also recursively loads transitive `[dependencies]` and
// merges `[build].frameworks` and `[c_libs]`.
func resolvePackageImports(
	projectRoot string,
	cfg *config.Config,
	parsedFiles []*ast.File,
	sources map[string]string,
	bag *diagnostic.Bag,
) ([]*ast.File, error) {
	if cfg == nil {
		return parsedFiles, nil
	}
	loadedMods := make(map[string]bool, len(parsedFiles))
	for _, f := range parsedFiles {
		loadedMods[analyzer.DeriveModuleName(f.Path)] = true
	}

	triedPkgs := make(map[string]bool)
	triedPkgs["std"] = true
	if cfg.Package.Name != "" {
		triedPkgs[cfg.Package.Name] = true
	}
	for depName := range cfg.Dependencies {
		triedPkgs[depName] = true
	}

	visitedRoots := make(map[string]bool)
	if absProj, err := filepath.Abs(projectRoot); err == nil {
		visitedRoots[absProj] = true
	}

	queue := append([]*ast.File(nil), parsedFiles...)
	loadPkg := func(pkgName, pkgRoot string) error {
		absRoot, err := filepath.Abs(pkgRoot)
		if err != nil {
			absRoot = pkgRoot
		}
		if visitedRoots[absRoot] {
			return nil
		}
		visitedRoots[absRoot] = true
		mergeDepCLibs(cfg, pkgRoot)

		depSrc := filepath.Join(pkgRoot, "src")
		err = filepath.WalkDir(depSrc, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if !d.IsDir() && strings.HasSuffix(p, ".ow") && !strings.HasSuffix(p, "_test.ow") {
				relInside, _ := filepath.Rel(depSrc, p)
				logical := filepath.ToSlash(filepath.Join(pkgName, relInside))
				modName := analyzer.DeriveModuleName(logical)
				if loadedMods[modName] {
					return nil
				}
				data, rErr := os.ReadFile(p)
				if rErr != nil {
					return rErr
				}
				srcText := string(data)
				sources[logical] = srcText
				pf := parser.Parse(logical, srcText, bag)
				loadedMods[modName] = true
				parsedFiles = append(parsedFiles, pf)
				queue = append(queue, pf)
			}
			return nil
		})
		if err != nil {
			return err
		}

		// Recursively load any [dependencies] declared by this package's owift.toml
		if depCfg, err := config.LoadFile(filepath.Join(pkgRoot, "owift.toml")); err == nil {
			subEntries, subErr := collectDependencyEntries(pkgRoot, depCfg)
			if subErr != nil {
				return subErr
			}
			for _, fw := range depCfg.Build.Frameworks {
				appendUniqueStr(&cfg.Build.Frameworks, fw)
			}
			for _, inc := range depCfg.CLibs.IncludeDirs {
				appendUniqueStr(&cfg.CLibs.IncludeDirs, inc)
			}
			for _, dir := range depCfg.CLibs.LibDirs {
				appendUniqueStr(&cfg.CLibs.LibDirs, dir)
			}
			for _, lib := range depCfg.CLibs.Libs {
				appendUniqueStr(&cfg.CLibs.Libs, lib)
			}
			for _, se := range subEntries {
				modName := analyzer.DeriveModuleName(se.logicalPath)
				if loadedMods[modName] {
					continue
				}
				data, rErr := os.ReadFile(se.diskPath)
				if rErr != nil {
					return rErr
				}
				srcText := string(data)
				sources[se.logicalPath] = srcText
				pf := parser.Parse(se.logicalPath, srcText, bag)
				loadedMods[modName] = true
				parsedFiles = append(parsedFiles, pf)
				queue = append(queue, pf)
			}
		}
		return nil
	}

	for len(queue) > 0 {
		f := queue[0]
		queue = queue[1:]

		for _, d := range f.Decls {
			imp, ok := d.(*ast.ImportDecl)
			if !ok || len(imp.Path) < 2 {
				continue
			}
			pkgName := imp.Path[0]
			if triedPkgs[pkgName] || loadedMods[analyzer.ImportPathToModule(imp.Path)] {
				continue
			}
			triedPkgs[pkgName] = true

			pkgRoot := resolveDependencyRoot(projectRoot, pkgName, pkgName)
			if st, err := os.Stat(filepath.Join(pkgRoot, "src")); err != nil || !st.IsDir() {
				continue
			}
			// Require owift.toml so arbitrary local subdirectories aren't mistaken for packages
			if _, err := os.Stat(filepath.Join(pkgRoot, "owift.toml")); err != nil {
				continue
			}
			if err := loadPkg(pkgName, pkgRoot); err != nil {
				return nil, err
			}
		}
	}

	return parsedFiles, nil
}

func analyzeProject(root, singleFile string) (*analyzer.Result, *config.Config, string, *bridge.Registry, *diagnostic.Bag, map[string]string, string, error) {
	var cfg *config.Config
	var cfgRaw string
	var entries []sourceEntry
	var entryModName string

	if singleFile != "" {
		cfg = config.Default()
		base := strings.TrimSuffix(filepath.Base(singleFile), ".ow")
		cfg.Package.Name = base
		cfg.Package.Entry = singleFile
		entries = append(entries, sourceEntry{logicalPath: singleFile, diskPath: singleFile})
		entryModName = analyzer.DeriveModuleName(singleFile)
	} else {
		tomlPath := filepath.Join(root, "owift.toml")
		rawBytes, err := os.ReadFile(tomlPath)
		if err != nil {
			return nil, nil, "", nil, nil, nil, "", fmt.Errorf("failed to read owift.toml: %w", err)
		}
		cfgRaw = string(rawBytes)
		cfg, err = config.Parse(cfgRaw)
		if err != nil {
			return nil, nil, "", nil, nil, nil, "", err
		}
		entryModName = analyzer.DeriveModuleName(cfg.Package.Entry)
		resolveCLibsDirs(cfg, root)

		// Collect shared dependency modules recursively from [dependencies]
		depEntries, err := collectDependencyEntries(root, cfg)
		if err != nil {
			return nil, nil, "", nil, nil, nil, "", err
		}
		entries = append(entries, depEntries...)

		srcRoot := filepath.Join(root, "src")
		if _, err := os.Stat(srcRoot); err == nil {
			err = filepath.WalkDir(srcRoot, func(p string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if !d.IsDir() && strings.HasSuffix(p, ".ow") && !strings.HasSuffix(p, "_test.ow") {
					rel, rErr := filepath.Rel(root, p)
					if rErr != nil {
						rel = p
					}
					entries = append(entries, sourceEntry{logicalPath: rel, diskPath: p})
				}
				return nil
			})
			if err != nil {
				return nil, nil, "", nil, nil, nil, "", err
			}
		} else {
			entries = append(entries, sourceEntry{logicalPath: cfg.Package.Entry, diskPath: filepath.Join(root, cfg.Package.Entry)})
		}
	}

	bag := diagnostic.NewBag()
	sources := make(map[string]string, len(entries))
	parsedFiles := make([]*ast.File, 0, len(entries))

	for _, ent := range entries {
		full := ent.diskPath
		if !filepath.IsAbs(full) {
			full = filepath.Join(root, full)
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return nil, nil, "", nil, nil, nil, "", err
		}
		srcText := string(data)
		sources[ent.logicalPath] = srcText
		parsedFiles = append(parsedFiles, parser.Parse(ent.logicalPath, srcText, bag))
	}

	if bag.HasErrors() {
		return nil, nil, "", nil, bag, sources, "", fmt.Errorf("%s", bag.Render(sources))
	}

	var err error
	parsedFiles, err = resolvePackageImports(root, cfg, parsedFiles, sources, bag)
	if err != nil {
		return nil, nil, "", nil, bag, sources, "", err
	}
	if bag.HasErrors() {
		return nil, nil, "", nil, bag, sources, "", fmt.Errorf("%s", bag.Render(sources))
	}

	parsedFiles, err = resolveStdImports(root, parsedFiles, sources, bag)
	if err != nil {
		return nil, nil, "", nil, bag, sources, "", err
	}
	if bag.HasErrors() {
		return nil, nil, "", nil, bag, sources, "", fmt.Errorf("%s", bag.Render(sources))
	}

	resolveFrameworkImports(cfg, parsedFiles)

	reg := bridge.NewRegistry("12.0", cfg.Build.MacOSMin)
	bridge.ApplyBuiltins(reg)
	checker := analyzer.NewChecker(bag, reg)
	checker.SetSelfPackage(cfg.Package.Name)
	checker.SetFrameworks(cfg.Build.Frameworks)
	analysis := checker.CheckFiles(parsedFiles)
	if bag.HasErrors() {
		return nil, nil, "", nil, bag, sources, "", fmt.Errorf("%s", bag.Render(sources))
	}
	return analysis, cfg, cfgRaw, reg, bag, sources, entryModName, nil
}

func cmdBuild(root string, release, verbose, isRun, appBundle bool, singleFile string) (string, error) {
	analysis, cfg, cfgRaw, reg, bag, sources, entryModName, err := analyzeProject(root, singleFile)
	if err != nil {
		return "", err
	}

	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, analysis)
	gen.Bridge = reg
	gen.Frameworks = cfg.Build.Frameworks
	seenLib := make(map[string]bool, len(cfg.CLibs.Libs))
	for _, l := range cfg.CLibs.Libs {
		seenLib[l] = true
	}
	var units []*codegen.GeneratedUnit
	analysis.Modules.Range(func(name string, mod *analyzer.ModuleInfo) bool {
		if mod.File != nil {
			for _, l := range mod.File.Links {
				if !seenLib[l] {
					seenLib[l] = true
					cfg.CLibs.Libs = append(cfg.CLibs.Libs, l)
				}
			}
		}
		isEntry := name == entryModName
		units = append(units, gen.GenerateModule(mod, isEntry))
		return true
	})

	buildDir := filepath.Join(root, ".owift-build")
	outBin := filepath.Join(buildDir, cfg.Package.Name)
	if singleFile != "" && !appBundle {
		srcDir := filepath.Dir(singleFile)
		outBin = filepath.Join(srcDir, cfg.Package.Name)
		if abs, aErr := filepath.Abs(outBin); aErr == nil {
			outBin = abs
		}
	} else if !appBundle {
		distDir := filepath.Join(root, "dist")
		if mkErr := os.MkdirAll(distDir, 0o755); mkErr != nil {
			return "", mkErr
		}
		outBin = filepath.Join(distDir, cfg.Package.Name)
	}
	res, err := compiler.Build(units, compiler.Options{
		BuildDir:  buildDir,
		OutputBin: outBin,
		Release:   release,
		Verbose:   verbose,
		Config:    cfg,
		ConfigRaw: cfgRaw,
		SourceMap: sm,
		Sources:   sources,
	}, bag)
	if verbose && res != nil && res.RawStderr != "" {
		fmt.Fprintln(os.Stderr, "--- clang raw stderr ---")
		fmt.Fprintln(os.Stderr, res.RawStderr)
	}
	if err != nil {
		if bag.HasErrors() {
			return "", fmt.Errorf("%s\n%w", bag.Render(sources), err)
		}
		return "", err
	}
	if appBundle {
		return compiler.CreateAppBundle(root, outBin, cfg)
	}
	return outBin, nil
}

func appendUniqueStr(dst *[]string, val string) {
	for _, cur := range *dst {
		if cur == val {
			return
		}
	}
	*dst = append(*dst, val)
}

func resolveCLibsDirs(cfg *config.Config, baseDir string) {
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		absBase = baseDir
	}
	for i, inc := range cfg.CLibs.IncludeDirs {
		if !filepath.IsAbs(inc) {
			cfg.CLibs.IncludeDirs[i] = filepath.Join(absBase, inc)
		}
	}
	for i, dir := range cfg.CLibs.LibDirs {
		if !filepath.IsAbs(dir) {
			cfg.CLibs.LibDirs[i] = filepath.Join(absBase, dir)
		}
	}
}

func mergeDepCLibs(dst *config.Config, depRoot string) {
	depCfg, err := config.LoadFile(filepath.Join(depRoot, "owift.toml"))
	if err != nil {
		return
	}
	resolveCLibsDirs(depCfg, depRoot)
	for _, fw := range depCfg.Build.Frameworks {
		appendUniqueStr(&dst.Build.Frameworks, fw)
	}
	for _, inc := range depCfg.CLibs.IncludeDirs {
		appendUniqueStr(&dst.CLibs.IncludeDirs, inc)
	}
	for _, dir := range depCfg.CLibs.LibDirs {
		appendUniqueStr(&dst.CLibs.LibDirs, dir)
	}
	for _, lib := range depCfg.CLibs.Libs {
		appendUniqueStr(&dst.CLibs.Libs, lib)
	}
}
