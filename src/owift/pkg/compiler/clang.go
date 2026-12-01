//go:build darwin
// +build darwin

package compiler

import (
	"bytes"
	"fmt"
	"io/ioutil"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Diagnostic represents a structured compiler error or warning parsed from Clang output.
// Because generated .m files include #line directives, File and Line map back to the
// original .ow source file.
type Diagnostic struct {
	File     string
	Line     int
	Column   int
	Severity string
	Message  string
}

func (d Diagnostic) String() string {
	return fmt.Sprintf("%s:%d:%d: %s: %s", d.File, d.Line, d.Column, d.Severity, d.Message)
}

var clangDiagRe = regexp.MustCompile(`^(.+):(\d+):(\d+):\s+(fatal error|error|warning|note):\s+(.+)$`)

// ParseDiagnostics extracts structured diagnostics from Clang's
// `-fdiagnostics-format=clang -fno-color-diagnostics` output.
func ParseDiagnostics(rawOutput string) []Diagnostic {
	var diags []Diagnostic
	lines := strings.Split(rawOutput, "\n")
	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		m := clangDiagRe.FindStringSubmatch(line)
		if len(m) != 6 {
			continue
		}
		lineNum, err1 := strconv.Atoi(m[2])
		colNum, err2 := strconv.Atoi(m[3])
		if err1 != nil || err2 != nil {
			continue
		}
		diags = append(diags, Diagnostic{
			File:     m[1],
			Line:     lineNum,
			Column:   colNum,
			Severity: m[4],
			Message:  m[5],
		})
	}
	return diags
}

// FormatDiagnostics formats parsed diagnostics into clean user-facing lines.
func FormatDiagnostics(diags []Diagnostic) string {
	var buf bytes.Buffer
	for i, d := range diags {
		if i > 0 {
			buf.WriteByte('\n')
		}
		buf.WriteString(d.String())
	}
	return buf.String()
}

// DefaultMacOSTarget is the baseline deployment target specified by owift.
const DefaultMacOSTarget = "10.14"

// Options configures how Clang compiles generated Objective-C files.
type Options struct {
	InputFiles       []string
	OutputPath       string
	Release          bool
	TargetMinVersion string
	ClangPath        string
	LinkLibs         []string
}

// ResolveClang locates the Clang compiler binary.
// It prefers Apple's system /usr/bin/clang over Homebrew LLVM in PATH so that
// macOS SDK headers and libarclite work reliably on both Mavericks and Monterey.
func ResolveClang() string {
	if envCC := os.Getenv("OWIFT_CC"); envCC != "" {
		return envCC
	}
	if _, err := os.Stat("/usr/bin/clang"); err == nil {
		return "/usr/bin/clang"
	}
	return "clang"
}

func resolveStrip() string {
	if _, err := os.Stat("/usr/bin/strip"); err == nil {
		return "/usr/bin/strip"
	}
	return "strip"
}

func resolveTargetVersion(opts Options) string {
	if opts.TargetMinVersion != "" {
		return opts.TargetMinVersion
	}
	if envTarget := os.Getenv("OWIFT_MACOS_TARGET"); envTarget != "" {
		return envTarget
	}
	return DefaultMacOSTarget
}

// BuildArgs constructs the Clang command-line arguments for the given options.
func BuildArgs(opts Options) []string {
	target := resolveTargetVersion(opts)
	args := []string{"-fobjc-arc"}
	if opts.Release {
		args = append(args, "-O2")
	} else {
		args = append(args, "-g", "-O0")
	}
	args = append(args,
		"-mmacosx-version-min="+target,
		"-fdiagnostics-format=clang",
		"-fno-color-diagnostics",
		"-framework", "Cocoa",
	)
	args = append(args, opts.InputFiles...)
	for _, lib := range opts.LinkLibs {
		args = append(args, "-l"+lib)
	}
	args = append(args, "-o", opts.OutputPath)
	return args
}

// Compile invokes Clang to compile and link Objective-C source files into a native binary.
func Compile(opts Options) (string, error) {
	if len(opts.InputFiles) == 0 {
		return "", fmt.Errorf("no input Objective-C files provided")
	}
	if opts.OutputPath == "" {
		return "", fmt.Errorf("output binary path is required")
	}

	clangBin := opts.ClangPath
	if clangBin == "" {
		clangBin = ResolveClang()
	}

	args := BuildArgs(opts)
	cmd := exec.Command(clangBin, args...)
	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &outBuf

	if err := cmd.Run(); err != nil {
		raw := outBuf.String()
		diags := ParseDiagnostics(raw)
		if len(diags) > 0 {
			return raw, fmt.Errorf("%s", FormatDiagnostics(diags))
		}
		return raw, fmt.Errorf("clang compilation failed: %v\n%s", err, raw)
	}

	if opts.Release {
		stripCmd := exec.Command(resolveStrip(), opts.OutputPath)
		var stripBuf bytes.Buffer
		stripCmd.Stdout = &stripBuf
		stripCmd.Stderr = &stripBuf
		if err := stripCmd.Run(); err != nil {
			return outBuf.String(), fmt.Errorf("strip failed: %v\n%s", err, stripBuf.String())
		}
	}

	return outBuf.String(), nil
}

// CompileSource writes a single Objective-C source string to a temporary .m file and compiles it.
func CompileSource(source string, opts Options) (string, error) {
	tmpDir, err := ioutil.TempDir("", "owift_build_")
	if err != nil {
		return "", fmt.Errorf("failed to create temp directory: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	mFile := filepath.Join(tmpDir, "owift_out.m")
	if err := ioutil.WriteFile(mFile, []byte(source), 0644); err != nil {
		return "", fmt.Errorf("failed to write temp Objective-C file: %v", err)
	}

	opts.InputFiles = []string{mFile}
	return Compile(opts)
}
