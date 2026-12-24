package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"owift/internal/analyzer"
	"owift/internal/ast"
	"owift/internal/bridge"
	"owift/internal/codegen"
	"owift/internal/compiler"
	"owift/internal/config"
	"owift/internal/diagnostic"
	"owift/internal/parser"
)

func cmdTest(root string, args []string) error {
	verbose := false
	var targetPath string
	for _, a := range args {
		switch a {
		case "--verbose":
			verbose = true
		default:
			if !strings.HasPrefix(a, "-") && targetPath == "" {
				targetPath = a
			}
		}
	}

	type sourceEntry struct {
		logicalPath string
		diskPath    string
		isTest      bool
	}
	var entries []sourceEntry
	seenDisk := make(map[string]bool)
	addEntry := func(logical, disk string, isTest bool) {
		abs, err := filepath.Abs(disk)
		if err != nil {
			abs = disk
		}
		if seenDisk[abs] {
			return
		}
		seenDisk[abs] = true
		entries = append(entries, sourceEntry{
			logicalPath: filepath.ToSlash(logical),
			diskPath:    abs,
			isTest:      isTest,
		})
	}

	projectRoot := root
	isSingleFile := false
	if targetPath != "" {
		st, err := os.Stat(targetPath)
		if err != nil {
			return fmt.Errorf("test target not found: %w", err)
		}
		if !st.IsDir() {
			if !strings.HasSuffix(targetPath, ".ow") {
				return fmt.Errorf("test target must be a .ow file or directory: %s", targetPath)
			}
			isSingleFile = true
		} else {
			projectRoot = targetPath
		}
	}

	// Check for owift.toml in projectRoot
	tomlPath := filepath.Join(projectRoot, "owift.toml")
	cfg := config.Default()
	var cfgRaw string
	hasToml := false
	if rawBytes, err := os.ReadFile(tomlPath); err == nil {
		parsedCfg, pErr := config.Parse(string(rawBytes))
		if pErr != nil {
			return pErr
		}
		cfg = parsedCfg
		cfgRaw = string(rawBytes)
		hasToml = true
	}

	if hasToml {
		resolveCLibsDirs(cfg, projectRoot)
		// Load dependencies
		for depName, depRel := range cfg.Dependencies {
			depRoot := resolveDependencyRoot(projectRoot, depName, depRel)
			mergeDepCLibs(cfg, depRoot)
			depSrc := filepath.Join(depRoot, "src")
			if _, err := os.Stat(depSrc); err != nil {
				return fmt.Errorf("dependency %q src directory not found at %s", depName, depSrc)
			}
			err := filepath.WalkDir(depSrc, func(p string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if !d.IsDir() && strings.HasSuffix(p, ".ow") && !strings.HasSuffix(p, "_test.ow") {
					relInside, _ := filepath.Rel(depSrc, p)
					logical := filepath.Join(depName, relInside)
					addEntry(logical, p, false)
				}
				return nil
			})
			if err != nil {
				return err
			}
		}

		// Load project non-test source files from src/
		srcRoot := filepath.Join(projectRoot, "src")
		if st, err := os.Stat(srcRoot); err == nil && st.IsDir() {
			err = filepath.WalkDir(srcRoot, func(p string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if !d.IsDir() && strings.HasSuffix(p, ".ow") && !strings.HasSuffix(p, "_test.ow") {
					rel, rErr := filepath.Rel(projectRoot, p)
					if rErr != nil {
						rel = p
					}
					addEntry(rel, p, false)
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
	}

	if isSingleFile {
		rel := targetPath
		if r, err := filepath.Rel(projectRoot, targetPath); err == nil && !strings.HasPrefix(r, "..") {
			rel = r
		} else {
			rel = filepath.Base(targetPath)
		}
		addEntry(rel, targetPath, true)
		if !hasToml {
			cfg.Package.Name = strings.TrimSuffix(filepath.Base(targetPath), ".ow")
		}
	} else {
		// Collect all *_test.ow files under projectRoot (skipping .owift-build and hidden dirs)
		err := filepath.WalkDir(projectRoot, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				name := d.Name()
				if name != "." && (strings.HasPrefix(name, ".") || name == "vendor") {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(p, "_test.ow") {
				rel, rErr := filepath.Rel(projectRoot, p)
				if rErr != nil {
					rel = p
				}
				addEntry(rel, p, true)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	// Verify at least one test file exists
	testModNames := make(map[string]bool)
	testFileCount := 0
	for _, ent := range entries {
		if ent.isTest {
			testFileCount++
			testModNames[analyzer.DeriveModuleName(ent.logicalPath)] = true
		}
	}
	if testFileCount == 0 {
		fmt.Println("No test files found (create *_test.ow or pass a .ow file path)")
		return nil
	}

	bag := diagnostic.NewBag()
	sources := make(map[string]string, len(entries))
	parsedFiles := make([]*ast.File, 0, len(entries))
	for _, ent := range entries {
		data, err := os.ReadFile(ent.diskPath)
		if err != nil {
			return err
		}
		srcText := string(data)
		sources[ent.logicalPath] = srcText
		parsedFiles = append(parsedFiles, parser.Parse(ent.logicalPath, srcText, bag))
	}
	if bag.HasErrors() {
		return fmt.Errorf("%s", bag.Render(sources))
	}

	var err error
	parsedFiles, err = resolveStdImports(projectRoot, parsedFiles, sources, bag)
	if err != nil {
		return err
	}
	if bag.HasErrors() {
		return fmt.Errorf("%s", bag.Render(sources))
	}

	reg := bridge.NewRegistry("12.0", cfg.Build.MacOSMin)
	bridge.ApplyBuiltins(reg)
	checker := analyzer.NewChecker(bag, reg)
	checker.SetSelfPackage(cfg.Package.Name)
	analysis := checker.CheckFiles(parsedFiles)
	if bag.HasErrors() {
		return fmt.Errorf("%s", bag.Render(sources))
	}

	// Discover test functions inside test modules
	var tests []codegen.TestEntry
	analysis.Modules.Range(func(modName string, mod *analyzer.ModuleInfo) bool {
		if !testModNames[modName] {
			return true
		}
		for _, d := range mod.File.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && codegen.IsTestFunc(fn) {
				tests = append(tests, codegen.TestEntry{
					ModuleName: modName,
					FuncName:   fn.Name,
					CSymbol:    codegen.MangleSymbol(modName, fn.Name),
				})
			}
		}
		return true
	})

	if len(tests) == 0 {
		fmt.Println("No test functions found (define zero-arg void functions named test...)")
		return nil
	}

	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, analysis)
	gen.Bridge = reg
	gen.Frameworks = cfg.Build.Frameworks
	gen.TestMode = true

	var units []*codegen.GeneratedUnit
	analysis.Modules.Range(func(_ string, mod *analyzer.ModuleInfo) bool {
		units = append(units, gen.GenerateModule(mod, false))
		return true
	})
	units = append(units, codegen.GenerateTestRunner(tests))

	buildDir := filepath.Join(projectRoot, ".owift-build", "test")
	outBin := filepath.Join(buildDir, cfg.Package.Name+"_test")
	res, err := compiler.Build(units, compiler.Options{
		BuildDir:  buildDir,
		OutputBin: outBin,
		Release:   false,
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
			return fmt.Errorf("%s\n%w", bag.Render(sources), err)
		}
		return err
	}

	cmd := exec.Command(outBin)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
