package compiler

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"owift/internal/bridge"
	"owift/internal/codegen"
	"owift/internal/config"
	"owift/internal/diagnostic"
	"owift/internal/token"
)

const CodegenVersion = "0.3.0"

// Options controls a Clang build invocation.
type Options struct {
	BuildDir  string
	OutputBin string
	Release   bool
	Verbose   bool
	ClangPath string
	Config    *config.Config
	ConfigRaw string
	SourceMap *diagnostic.SourceMap
	Sources   map[string]string // original .ow file -> source text for caret rendering
}

type buildCache struct {
	Objects map[string]string `json:"objects"` // object path -> sha256 key
}

// BuildResult reports build outcome and incremental stats.
type BuildResult struct {
	OutputBin    string
	CompiledObjs int
	CachedObjs   int
	RawStderr    string
}

// ResolveClangPath selects Apple Clang (/usr/bin/clang) by default on macOS.
func ResolveClangPath(explicit string) string {
	if explicit != "" {
		return explicit
	}
	if env := os.Getenv("OWIFT_CLANG"); env != "" {
		return env
	}
	if _, err := os.Stat("/usr/bin/clang"); err == nil {
		return "/usr/bin/clang"
	}
	return "clang"
}

// Build writes generated .h/.m units into BuildDir, incrementally compiles .o files,
// links the output binary (with lipo for universal builds), and reverse-maps Clang errors.
func Build(units []*codegen.GeneratedUnit, opts Options, diags *diagnostic.Bag) (*BuildResult, error) {
	if opts.Config == nil {
		opts.Config = config.Default()
	}
	if opts.BuildDir == "" {
		opts.BuildDir = ".owift-build"
	}
	if err := os.MkdirAll(opts.BuildDir, 0o755); err != nil {
		return nil, err
	}

	// Write all generated headers and sources
	for _, u := range units {
		if err := os.WriteFile(filepath.Join(opts.BuildDir, u.HeaderName), []byte(u.Header), 0o644); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(opts.BuildDir, u.SourceName), []byte(u.Source), 0o644); err != nil {
			return nil, err
		}
	}

	cachePath := filepath.Join(opts.BuildDir, "cache.json")
	cache := loadBuildCache(cachePath)

	clangBin := ResolveClangPath(opts.ClangPath)
	arch := opts.Config.Build.Arch
	if arch == "" {
		arch = config.DefaultArch()
	}
	slices := []string{arch}
	if arch == "universal" {
		slices = []string{"x86_64", "arm64"}
	}

	res := &BuildResult{OutputBin: opts.OutputBin}
	var sliceBins []string

	for _, sliceArch := range slices {
		minVer := effectiveMinVersion(opts.Config.SliceMinVersion(sliceArch))
		var objFiles []string

		for _, u := range units {
			srcPath := filepath.Join(opts.BuildDir, u.SourceName)
			objPath := filepath.Join(opts.BuildDir, fmt.Sprintf("%s_%s.o", u.ModuleName, sliceArch))

			key := computeUnitCacheKey(u, opts.ConfigRaw, sliceArch, minVer, opts.Release)
			if cache.Objects[objPath] == key && fileExists(objPath) {
				res.CachedObjs++
				objFiles = append(objFiles, objPath)
				continue
			}

			args := compileArgs(opts, sliceArch, minVer, srcPath, objPath)
			stderr, err := runTool(clangBin, args)
			if stderr != "" {
				res.RawStderr += stderr
				ParseClangStderr(stderr, opts.SourceMap, diags)
			}
			if err != nil {
				return res, fmt.Errorf("clang compile failed for %s: %w", u.SourceName, err)
			}
			cache.Objects[objPath] = key
			res.CompiledObjs++
			objFiles = append(objFiles, objPath)
		}

		sliceOut := opts.OutputBin
		if len(slices) > 1 {
			sliceOut = filepath.Join(opts.BuildDir, fmt.Sprintf("%s_%s", opts.Config.Package.Name, sliceArch))
		}
		linkArgs := buildLinkArgs(opts, sliceArch, minVer, objFiles, sliceOut)
		stderr, err := runTool(clangBin, linkArgs)
		if stderr != "" {
			res.RawStderr += stderr
			ParseClangStderr(stderr, opts.SourceMap, diags)
		}
		if err != nil {
			return res, fmt.Errorf("clang link failed: %w", err)
		}
		sliceBins = append(sliceBins, sliceOut)
	}

	if len(sliceBins) > 1 {
		lipoArgs := append([]string{"-create", "-output", opts.OutputBin}, sliceBins...)
		if stderr, err := runTool("lipo", lipoArgs); err != nil {
			res.RawStderr += stderr
			return res, fmt.Errorf("lipo universal merge failed: %w", err)
		}
	}

	saveBuildCache(cachePath, cache)
	return res, nil
}

func hasLibARCLite() bool {
	out, err := exec.Command("xcode-select", "-p").Output()
	if err == nil {
		devDir := strings.TrimSpace(string(out))
		if devDir != "" {
			if fileExists(filepath.Join(devDir, "Toolchains", "XcodeDefault.xctoolchain", "usr", "lib", "arc", "libarclite_macosx.a")) {
				return true
			}
			if fileExists(filepath.Join(devDir, "usr", "lib", "arc", "libarclite_macosx.a")) {
				return true
			}
			return false
		}
	}
	return fileExists("/Applications/Xcode.app/Contents/Developer/Toolchains/XcodeDefault.xctoolchain/usr/lib/arc/libarclite_macosx.a")
}

func effectiveMinVersion(minVer string) string {
	if bridge.CompareVersions(minVer, "10.11") < 0 && !hasLibARCLite() {
		return "10.11"
	}
	return minVer
}

func compileArgs(opts Options, sliceArch, minVer, srcPath, objPath string) []string {
	args := []string{
		"-fobjc-arc",
		"-arch", sliceArch,
		"-mmacosx-version-min=" + minVer,
		"-Werror=implicit-function-declaration",
		"-Werror=incompatible-pointer-types",
		"-Werror=return-type",
		"-Wunguarded-availability",
		"-fno-caret-diagnostics",
		"-ferror-limit=5",
		"-iquote", opts.BuildDir,
	}
	if opts.Release {
		args = append(args, "-O2")
	} else {
		args = append(args, "-O0", "-g", "-DOWIFT_RT_GUARD")
	}
	args = append(args, opts.Config.Build.CFlags...)
	for _, inc := range opts.Config.CLibs.IncludeDirs {
		args = append(args, "-I"+inc)
	}
	args = append(args, "-c", srcPath, "-o", objPath)
	return args
}

func buildLinkArgs(opts Options, sliceArch, minVer string, objFiles []string, outBin string) []string {
	args := []string{
		"-fobjc-arc",
		"-arch", sliceArch,
		"-mmacosx-version-min=" + minVer,
	}
	args = append(args, objFiles...)
	for _, fw := range opts.Config.Build.Frameworks {
		args = append(args, "-framework", fw)
	}
	for _, dir := range opts.Config.CLibs.LibDirs {
		args = append(args, "-L"+dir)
	}
	for _, lib := range opts.Config.CLibs.Libs {
		args = append(args, "-l"+lib)
	}
	args = append(args, "-o", outBin)
	return args
}

func runTool(bin string, args []string) (string, error) {
	cmd := exec.Command(bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stderr.String(), err
}

func computeUnitCacheKey(u *codegen.GeneratedUnit, cfgRaw, arch, minVer string, release bool) string {
	h := sha256.New()
	h.Write([]byte(CodegenVersion))
	h.Write([]byte(bridge.CacheFormatVersion))
	h.Write([]byte(arch))
	h.Write([]byte(minVer))
	if release {
		h.Write([]byte("release"))
	} else {
		h.Write([]byte("debug"))
	}
	h.Write([]byte(cfgRaw))
	h.Write([]byte(u.Header))
	h.Write([]byte(u.Source))
	return hex.EncodeToString(h.Sum(nil))
}

func loadBuildCache(path string) *buildCache {
	c := &buildCache{Objects: make(map[string]string)}
	data, err := os.ReadFile(path)
	if err != nil {
		return c
	}
	_ = json.Unmarshal(data, c)
	if c.Objects == nil {
		c.Objects = make(map[string]string)
	}
	return c
}

func saveBuildCache(path string, c *buildCache) {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0o644)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// ParseClangStderr parses Clang and linker stderr lines and reverse-maps them via SourceMap (SPEC §5.2).
func ParseClangStderr(stderr string, sm *diagnostic.SourceMap, diags *diagnostic.Bag) {
	if diags == nil {
		return
	}
	for _, rawLine := range strings.Split(stderr, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}

		// Linker undefined symbols detection -> [owift:objc-linker]
		if strings.Contains(line, "Undefined symbols") || strings.Contains(line, "symbol(s) not found") {
			diags.Add(&diagnostic.Diagnostic{
				Severity: diagnostic.SeverityError,
				Origin:   diagnostic.OriginObjCLinker,
				Message:  line,
				Hint:     "check 'frameworks' or 'c_libs.libs' in owift.toml",
			})
			continue
		}

		// Standard Clang diagnostic: <file>:<line>:<col>: <severity>: <message>
		filePart, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		linePart, rest, ok := strings.Cut(rest, ":")
		if !ok {
			continue
		}
		colPart, rest, ok := strings.Cut(rest, ":")
		if !ok {
			continue
		}
		genLine, errL := strconv.Atoi(strings.TrimSpace(linePart))
		genCol, errC := strconv.Atoi(strings.TrimSpace(colPart))
		if errL != nil || errC != nil {
			continue
		}

		sevPart, msgPart, ok := strings.Cut(strings.TrimSpace(rest), ":")
		if !ok {
			continue
		}
		sevStr := strings.TrimSpace(sevPart)
		if sevStr != "error" && sevStr != "fatal error" && sevStr != "warning" {
			continue
		}
		sev := diagnostic.SeverityError
		if sevStr == "warning" {
			sev = diagnostic.SeverityWarning
		}
		msg := strings.TrimSpace(msgPart)

		diag := &diagnostic.Diagnostic{
			Pos:      token.Pos{File: filePart, Line: genLine, Col: genCol, Length: 1},
			Severity: sev,
			Origin:   diagnostic.OriginInternalBug,
			Message:  msg,
			GenFile:  filePart,
			GenLine:  genLine,
		}

		if sm != nil {
			m, found := sm.Lookup(filepath.Base(filePart), genLine, genCol)
			if !found {
				m, found = sm.Lookup(filePart, genLine, genCol)
			}
			if found {
				diag.Pos = token.Pos{
					File:   m.SrcFile,
					Line:   m.SrcLine,
					Col:    m.SrcCol,
					Length: m.SrcLen,
				}
				if m.Origin != "" {
					diag.Origin = m.Origin
				}
			}
		}

		diags.Add(diag)
	}
}
