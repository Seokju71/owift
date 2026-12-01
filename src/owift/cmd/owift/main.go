package main

import (
	"bytes"
	"fmt"
	"io/ioutil"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"owift/pkg/ast"
	"owift/pkg/bridge"
	"owift/pkg/codegen"
	"owift/pkg/compiler"
	"owift/pkg/lexer"
	"owift/pkg/parser"
)

const (
	owiftVersion = "0.1.0"
	owiftAuthor  = "forMojave by olancer"
)

type cliConfig struct {
	command     string // "build" (default), "run", or "version"
	inputFile   string
	outputFile  string
	emitMFile   string
	bridgeCache string
	linkLibs    []string
	release     bool
	appBundle   bool
}

const cliUsage = "usage: owift [build|run] <input.ow> [-o <output>] [--app] [--debug|--release] [-l <lib>] [--emit-m <file.m>] [--bridge-cache <cache.gob>] | owift version"

func formatVersion() string {
	return fmt.Sprintf("owift %s (by %s)", owiftVersion, owiftAuthor)
}

func parseArgs(args []string) (cliConfig, error) {
	cfg := cliConfig{command: "build"}
	if len(args) > 0 && (args[0] == "version" || args[0] == "-v" || args[0] == "--version") {
		cfg.command = "version"
		return cfg, nil
	}

	idx := 0
	if len(args) > 0 && (args[0] == "build" || args[0] == "run") {
		cfg.command = args[0]
		idx = 1
	}

	for i := idx; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "-v", "--version":
			cfg.command = "version"
			return cfg, nil
		case "-o", "--output":
			if i+1 >= len(args) {
				return cfg, fmt.Errorf("missing argument for %s", arg)
			}
			i++
			cfg.outputFile = args[i]
		case "--emit-m":
			if i+1 >= len(args) {
				return cfg, fmt.Errorf("missing argument for %s", arg)
			}
			i++
			cfg.emitMFile = args[i]
		case "--bridge-cache":
			if i+1 >= len(args) {
				return cfg, fmt.Errorf("missing argument for %s", arg)
			}
			i++
			cfg.bridgeCache = args[i]
		case "-l", "--link":
			if i+1 >= len(args) {
				return cfg, fmt.Errorf("missing argument for %s", arg)
			}
			i++
			cfg.linkLibs = append(cfg.linkLibs, args[i])
		case "--app":
			cfg.appBundle = true
		case "--release":
			cfg.release = true
		case "--debug":
			cfg.release = false
		case "-h", "--help":
			return cfg, fmt.Errorf("%s", cliUsage)
		default:
			if strings.HasPrefix(arg, "-l") && len(arg) > 2 {
				cfg.linkLibs = append(cfg.linkLibs, arg[2:])
				continue
			}
			if strings.HasPrefix(arg, "-") {
				return cfg, fmt.Errorf("unknown flag: %s", arg)
			}
			if cfg.inputFile != "" {
				return cfg, fmt.Errorf("unexpected extra input file: %s", arg)
			}
			cfg.inputFile = arg
		}
	}

	if cfg.inputFile == "" {
		return cfg, fmt.Errorf("%s", cliUsage)
	}
	if strings.HasSuffix(cfg.outputFile, ".app") {
		cfg.appBundle = true
	}
	if cfg.outputFile == "" {
		base := filepath.Base(cfg.inputFile)
		ext := filepath.Ext(base)
		stem := strings.TrimSuffix(base, ext)
		if stem == "" {
			stem = "a.out"
		}
		if cfg.appBundle {
			cfg.outputFile = stem + ".app"
		} else {
			cfg.outputFile = stem
		}
	}
	return cfg, nil
}

func parseAndValidate(filename, src string, dict *bridge.Dictionary) (*ast.Program, error) {
	l := lexer.New(filename, src)
	p := parser.New(l)
	prog := p.ParseProgram()
	if errs := p.Errors(); len(errs) > 0 {
		var buf bytes.Buffer
		for i, e := range errs {
			if i > 0 {
				buf.WriteByte('\n')
			}
			buf.WriteString(e.Error())
		}
		return nil, fmt.Errorf("%s", buf.String())
	}

	if dict != nil {
		if valErrs := dict.ValidateProgram(prog); len(valErrs) > 0 {
			var buf bytes.Buffer
			for i, e := range valErrs {
				if i > 0 {
					buf.WriteByte('\n')
				}
				buf.WriteString(e.Error())
			}
			return nil, fmt.Errorf("%s", buf.String())
		}
	}
	return prog, nil
}

func transpile(filename, src string) (string, error) {
	prog, err := parseAndValidate(filename, src, nil)
	if err != nil {
		return "", err
	}
	gen := codegen.New()
	return gen.Generate(prog)
}

type loadedUnit struct {
	absPath    string
	origPath   string
	headerName string
	implName   string
	isEntry    bool
	prog       *ast.Program
	importMap  map[string]string
}

func sanitizeUnitName(idx int, path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	var buf bytes.Buffer
	for i := 0; i < len(base); i++ {
		ch := base[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' {
			buf.WriteByte(ch)
		} else {
			buf.WriteByte('_')
		}
	}
	return fmt.Sprintf("owift_unit_%d_%s", idx, buf.String())
}

// loadUnits recursively collects the entry .ow file and all imported "*.ow" units.
// It tracks visited canonical paths to prevent circular import infinite loops.
func loadUnits(entryFile string, dict *bridge.Dictionary) ([]*loadedUnit, error) {
	visited := make(map[string]*loadedUnit)
	var order []*loadedUnit
	nextID := 0

	var visit func(path string, isEntry bool) (*loadedUnit, error)
	visit = func(path string, isEntry bool) (*loadedUnit, error) {
		absPath, err := filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve path %q: %v", path, err)
		}
		if existing, ok := visited[absPath]; ok {
			return existing, nil
		}

		rawBytes, err := ioutil.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("failed to read input file %q: %v", path, err)
		}

		prog, err := parseAndValidate(path, string(rawBytes), dict)
		if err != nil {
			return nil, err
		}

		unitStem := sanitizeUnitName(nextID, path)
		nextID++
		unit := &loadedUnit{
			absPath:    absPath,
			origPath:   path,
			headerName: unitStem + ".h",
			implName:   unitStem + ".m",
			isEntry:    isEntry,
			prog:       prog,
			importMap:  make(map[string]string),
		}
		// Mark visited before recursing to safely handle circular imports.
		visited[absPath] = unit

		for _, stmt := range prog.Statements {
			imp, ok := stmt.(*ast.ImportStmt)
			if !ok {
				continue
			}
			if imp.IsHeader {
				// Resolve local C/Obj-C header relative to the importing .ow file so Clang
				// finds it reliably even when compiling generated .m files in tmpDir.
				unit.importMap[imp.Name] = filepath.Join(filepath.Dir(absPath), imp.Name)
				continue
			}
			if !imp.IsFile {
				continue
			}
			depPath := filepath.Join(filepath.Dir(absPath), imp.Name)
			depUnit, err := visit(depPath, false)
			if err != nil {
				return nil, err
			}
			unit.importMap[imp.Name] = depUnit.headerName
		}

		order = append(order, unit)
		return unit, nil
	}

	if _, err := visit(entryFile, true); err != nil {
		return nil, err
	}
	return order, nil
}

func sanitizeBundleID(name string) string {
	var buf bytes.Buffer
	for i := 0; i < len(name); i++ {
		ch := name[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' {
			buf.WriteByte(ch)
		}
	}
	if buf.Len() == 0 {
		return "app"
	}
	return strings.ToLower(buf.String())
}

func prepareAppBundle(bundlePath string) (string, error) {
	appName := strings.TrimSuffix(filepath.Base(bundlePath), ".app")
	if appName == "" {
		appName = "OwiftApp"
	}
	contentsDir := filepath.Join(bundlePath, "Contents")
	macOSDir := filepath.Join(contentsDir, "MacOS")
	if err := os.MkdirAll(macOSDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create app bundle directory %q: %v", macOSDir, err)
	}

	minTarget := os.Getenv("OWIFT_MACOS_TARGET")
	if minTarget == "" {
		minTarget = compiler.DefaultMacOSTarget
	}

	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleName</key>
    <string>%s</string>
    <key>CFBundleDisplayName</key>
    <string>%s</string>
    <key>CFBundleIdentifier</key>
    <string>com.owift.%s</string>
    <key>CFBundleVersion</key>
    <string>1.0</string>
    <key>CFBundleShortVersionString</key>
    <string>1.0</string>
    <key>CFBundlePackageType</key>
    <string>APPL</string>
    <key>CFBundleExecutable</key>
    <string>%s</string>
    <key>LSMinimumSystemVersion</key>
    <string>%s</string>
    <key>NSHighResolutionCapable</key>
    <true/>
</dict>
</plist>
`, appName, appName, sanitizeBundleID(appName), appName, minTarget)

	plistPath := filepath.Join(contentsDir, "Info.plist")
	if err := ioutil.WriteFile(plistPath, []byte(plist), 0644); err != nil {
		return "", fmt.Errorf("failed to write Info.plist %q: %v", plistPath, err)
	}

	return filepath.Join(macOSDir, appName), nil
}

func run(args []string) error {
	cfg, err := parseArgs(args)
	if err != nil {
		return err
	}
	if cfg.command == "version" {
		fmt.Println(formatVersion())
		return nil
	}

	var dict *bridge.Dictionary
	if cfg.bridgeCache != "" {
		loaded, err := bridge.LoadGob(cfg.bridgeCache)
		if err != nil {
			return err
		}
		dict = loaded
	}

	units, err := loadUnits(cfg.inputFile, dict)
	if err != nil {
		return err
	}

	tmpDir, err := ioutil.TempDir("", "owift_build_")
	if err != nil {
		return fmt.Errorf("failed to create temp build directory: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	var mFiles []string
	for _, unit := range units {
		gen := codegen.New()
		gen.SetImportHeaderMap(unit.importMap)
		for _, other := range units {
			if other != unit {
				gen.RegisterExternalProgram(other.prog)
			}
		}

		out, err := gen.GenerateUnit(unit.prog, unit.headerName, unit.isEntry)
		if err != nil {
			return err
		}

		if !unit.isEntry {
			hdrPath := filepath.Join(tmpDir, unit.headerName)
			if err := ioutil.WriteFile(hdrPath, []byte(out.Header), 0644); err != nil {
				return fmt.Errorf("failed to write unit header %q: %v", hdrPath, err)
			}
		}

		implPath := filepath.Join(tmpDir, unit.implName)
		if err := ioutil.WriteFile(implPath, []byte(out.Impl), 0644); err != nil {
			return fmt.Errorf("failed to write unit impl %q: %v", implPath, err)
		}
		mFiles = append(mFiles, implPath)

		if unit.isEntry && cfg.emitMFile != "" {
			if err := ioutil.WriteFile(cfg.emitMFile, []byte(out.Impl), 0644); err != nil {
				return fmt.Errorf("failed to write %q: %v", cfg.emitMFile, err)
			}
		}
	}

	outputTarget := cfg.outputFile
	if cfg.command == "run" && !cfg.appBundle {
		outputTarget = filepath.Join(tmpDir, "owift_run_bin")
	}

	binaryPath := outputTarget
	if cfg.appBundle {
		bundleExec, err := prepareAppBundle(outputTarget)
		if err != nil {
			return err
		}
		binaryPath = bundleExec
	}

	opts := compiler.Options{
		InputFiles: mFiles,
		OutputPath: binaryPath,
		Release:    cfg.release,
		LinkLibs:   cfg.linkLibs,
	}
	if _, err := compiler.Compile(opts); err != nil {
		return err
	}

	if cfg.command == "run" {
		var cmd *exec.Cmd
		if cfg.appBundle {
			cmd = exec.Command("open", "-W", outputTarget)
		} else {
			cmd = exec.Command(binaryPath)
		}
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Stdin = os.Stdin
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("execution failed: %v", err)
		}
	}

	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "owift: %v\n", err)
		os.Exit(1)
	}
}
