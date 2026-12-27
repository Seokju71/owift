package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"owift/internal/compiler"
	"owift/internal/config"
)

type clangASTNode struct {
	Kind       string         `json:"kind"`
	Name       string         `json:"name"`
	Loc        clangASTLoc    `json:"loc"`
	Type       clangASTType   `json:"type"`
	Value      string         `json:"value"`
	Variadic   bool           `json:"variadic"`
	Inner      []clangASTNode `json:"inner"`
}

type clangASTLoc struct {
	File         string           `json:"file"`
	IncludedFrom *clangASTIncFrom `json:"includedFrom"`
}

type clangASTIncFrom struct {
	File string `json:"file"`
}

type clangASTType struct {
	QualType          string `json:"qualType"`
	DesugaredQualType string `json:"desugaredQualType"`
}

type wrapOptions struct {
	headerPath string
	pkgName    string
	outDir     string
	includes   []string
	prefixes   []string
	libs       []string
	frameworks []string
}

func cmdWrap(args []string) error {
	opts, err := parseWrapArgs(args)
	if err != nil {
		return err
	}
	absHeader, err := filepath.Abs(opts.headerPath)
	if err != nil {
		return err
	}
	opts.headerPath = absHeader
	if _, err := os.Stat(absHeader); err != nil {
		return fmt.Errorf("header not found: %s", absHeader)
	}
	if opts.pkgName == "" {
		base := filepath.Base(absHeader)
		opts.pkgName = sanitizeWrapIdent(strings.TrimSuffix(base, filepath.Ext(base)))
	}
	if opts.outDir == "" {
		opts.outDir = filepath.Join(".", opts.pkgName)
	}

	clangPath := compiler.ResolveClangPath("")
	clangArgs := []string{"-Xclang", "-ast-dump=json", "-fsyntax-only"}
	clangArgs = append(clangArgs, "-I"+filepath.Dir(absHeader))
	for _, inc := range opts.includes {
		clangArgs = append(clangArgs, "-I"+inc)
	}
	clangArgs = append(clangArgs, absHeader)

	cmd := exec.Command(clangPath, clangArgs...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil && stdout.Len() == 0 {
		return fmt.Errorf("clang AST dump failed: %w\n%s", err, stderr.String())
	}

	var root clangASTNode
	if err := json.Unmarshal(stdout.Bytes(), &root); err != nil {
		return fmt.Errorf("failed to parse clang AST JSON: %w", err)
	}

	owCode, stats := generateWrapSource(root, opts)

	srcDir := filepath.Join(opts.outDir, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		return err
	}
	outOw := filepath.Join(srcDir, opts.pkgName+"_raw.ow")
	if err := os.WriteFile(outOw, []byte(owCode), 0o644); err != nil {
		return err
	}

	// Write owift.toml scaffolding only if absent
	tomlPath := filepath.Join(opts.outDir, "owift.toml")
	if _, err := os.Stat(tomlPath); os.IsNotExist(err) {
		tomlContent := generateWrapToml(opts)
		if err := os.WriteFile(tomlPath, []byte(tomlContent), 0o644); err != nil {
			return err
		}
	}

	fmt.Printf("Generated: %s\n", outOw)
	fmt.Printf("  enums/constants: %d, auto functions: %d, manual TODOs: %d\n",
		stats.consts, stats.autoFns, stats.manualFns)
	return nil
}

func parseWrapArgs(args []string) (wrapOptions, error) {
	var opts wrapOptions
	splitCSV := func(s string) []string {
		var out []string
		for _, p := range strings.Split(s, ",") {
			p = strings.TrimSpace(p)
			if p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "--name":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("--name requires a value")
			}
			i++
			opts.pkgName = args[i]
		case "--out":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("--out requires a value")
			}
			i++
			opts.outDir = args[i]
		case "--include", "-I":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("%s requires a directory", a)
			}
			i++
			opts.includes = append(opts.includes, args[i])
		case "--prefix":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("--prefix requires comma-separated prefixes")
			}
			i++
			opts.prefixes = append(opts.prefixes, splitCSV(args[i])...)
		case "--lib":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("--lib requires comma-separated library names")
			}
			i++
			opts.libs = append(opts.libs, splitCSV(args[i])...)
		case "--framework":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("--framework requires comma-separated framework names")
			}
			i++
			opts.frameworks = append(opts.frameworks, splitCSV(args[i])...)
		default:
			if strings.HasPrefix(a, "-") {
				return opts, fmt.Errorf("unknown wrap flag %q", a)
			}
			if opts.headerPath != "" {
				return opts, fmt.Errorf("unexpected extra argument %q (usage: owift wrap <header.h> [flags])", a)
			}
			opts.headerPath = a
		}
	}
	if opts.headerPath == "" {
		return opts, fmt.Errorf("usage: owift wrap <header.h> [--name <pkg>] [--out <dir>] [--include <dir>] [--prefix p1,p2] [--lib l1,l2] [--framework f1,f2]")
	}
	return opts, nil
}

type wrapStats struct {
	consts    int
	autoFns   int
	manualFns int
}

func generateWrapSource(root clangASTNode, opts wrapOptions) (string, wrapStats) {
	headerBase := filepath.Base(opts.headerPath)
	curFile := opts.headerPath
	var stats wrapStats
	seenConst := make(map[string]bool)
	seenFn := make(map[string]bool)

	var constLines []string
	var fnLines []string
	var todoLines []string

	matchesPrefix := func(name string) bool {
		if len(opts.prefixes) == 0 {
			return true
		}
		for _, p := range opts.prefixes {
			if strings.HasPrefix(name, p) {
				return true
			}
		}
		return false
	}

	inTargetHeader := func(n clangASTNode) bool {
		if n.Loc.File != "" {
			curFile = n.Loc.File
		}
		if curFile == opts.headerPath || filepath.Base(curFile) == headerBase {
			return true
		}
		return false
	}

	for _, decl := range root.Inner {
		if decl.Loc.File != "" {
			curFile = decl.Loc.File
		}
		if !inTargetHeader(decl) {
			continue
		}
		switch decl.Kind {
		case "EnumDecl":
			var nextVal int64 = 0
			for _, item := range decl.Inner {
				if item.Kind != "EnumConstantDecl" || item.Name == "" || seenConst[item.Name] {
					continue
				}
				seenConst[item.Name] = true
				val := nextVal
				if v, ok := extractEnumInt(item); ok {
					val = v
				}
				nextVal = val + 1
				constLines = append(constLines, fmt.Sprintf("let %s*: i32 = %d;", item.Name, val))
				stats.consts++
			}

		case "FunctionDecl":
			if decl.Name == "" || seenFn[decl.Name] || !matchesPrefix(decl.Name) {
				continue
			}
			seenFn[decl.Name] = true
			if decl.Variadic {
				todoLines = append(todoLines, fmt.Sprintf("// TODO: manual wrapper (variadic) — %s %s", decl.Name, decl.Type.QualType))
				stats.manualFns++
				continue
			}
			retCType := extractReturnType(decl.Type.QualType)
			owRet, retOK := mapCTypeToOwift(retCType, true)
			if !retOK {
				todoLines = append(todoLines, fmt.Sprintf("// TODO: manual wrapper (return %q) — %s", retCType, decl.Name))
				stats.manualFns++
				continue
			}

			var params []string
			paramsOK := true
			var badReason string
			paramIdx := 0
			for _, ch := range decl.Inner {
				if ch.Kind != "ParmVarDecl" {
					continue
				}
				paramIdx++
				pName := sanitizeWrapParam(ch.Name, paramIdx)
				pCType := ch.Type.QualType
				owType, ok := mapCTypeToOwift(pCType, false)
				if !ok {
					paramsOK = false
					badReason = fmt.Sprintf("param %s: %q", pName, pCType)
					break
				}
				params = append(params, fmt.Sprintf("%s: %s", pName, owType))
			}
			if !paramsOK {
				todoLines = append(todoLines, fmt.Sprintf("// TODO: manual wrapper (%s) — %s", badReason, decl.Name))
				stats.manualFns++
				continue
			}
			fnLines = append(fnLines, fmt.Sprintf(`extern "C" fn %s(%s) -> %s;`, decl.Name, strings.Join(params, ", "), owRet))
			stats.autoFns++
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "// Auto-generated by `owift wrap %s`\n", headerBase)
	b.WriteString("// Review TODO items (by-value C structs, C99 bool, callbacks, variadics) and add RAII wrappers where needed.\n")
	b.WriteString("// Note: header is intentionally omitted here to avoid void*/typed-pointer redeclaration conflicts with extern \"C\".\n\n")

	if len(constLines) > 0 {
		b.WriteString("// ---- Enum constants ----\n")
		for _, line := range constLines {
			b.WriteString(line)
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}

	if len(fnLines) > 0 {
		b.WriteString("// ---- Auto-wrapped C functions ----\n")
		for _, line := range fnLines {
			b.WriteString(line)
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}

	if len(todoLines) > 0 {
		b.WriteString("// ---- Needs manual wrapper ----\n")
		for _, line := range todoLines {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}

	return b.String(), stats
}

func extractEnumInt(node clangASTNode) (int64, bool) {
	if node.Value != "" {
		if v, err := strconv.ParseInt(node.Value, 0, 64); err == nil {
			return v, true
		}
	}
	for _, ch := range node.Inner {
		if ch.Kind == "ConstantExpr" && ch.Value != "" {
			if v, err := strconv.ParseInt(ch.Value, 0, 64); err == nil {
				return v, true
			}
		}
		if ch.Kind == "IntegerLiteral" && ch.Value != "" {
			if v, err := strconv.ParseInt(ch.Value, 0, 64); err == nil {
				return v, true
			}
		}
		if v, ok := extractEnumInt(ch); ok {
			return v, true
		}
	}
	return 0, false
}

func extractReturnType(fnQualType string) string {
	idx := strings.IndexByte(fnQualType, '(')
	if idx < 0 {
		return strings.TrimSpace(fnQualType)
	}
	return strings.TrimSpace(fnQualType[:idx])
}

func mapCTypeToOwift(cType string, isReturn bool) (string, bool) {
	t := strings.TrimSpace(cType)
	if t == "" {
		return "", false
	}
	// Reject function pointers and arrays
	if strings.Contains(t, "(*)") || strings.Contains(t, "[") {
		return "", false
	}
	// Pointers
	if strings.HasSuffix(t, "*") {
		base := strings.TrimSpace(strings.TrimSuffix(t, "*"))
		if base == "const char" || base == "char const" {
			return "@cStr", true
		}
		return "@cPtr", true
	}
	// Strip leading const for scalar values
	t = strings.TrimSpace(strings.TrimPrefix(t, "const "))
	switch t {
	case "void":
		if isReturn {
			return "void", true
		}
		return "", false
	case "bool", "_Bool":
		// C99 bool (_Bool) differs from ObjC BOOL (signed char) on x86_64 macOS;
		// mark for a thin BOOL shim wrapper instead of emitting a conflicting extern.
		return "", false
	case "char", "signed char", "int8_t":
		return "i8", true
	case "unsigned char", "uint8_t":
		return "ui8", true
	case "short", "signed short", "int16_t":
		return "i16", true
	case "unsigned short", "uint16_t":
		return "ui16", true
	case "int", "signed int", "int32_t":
		return "i32", true
	case "unsigned int", "unsigned", "uint32_t":
		return "ui32", true
	case "long", "long long", "int64_t", "ssize_t", "ptrdiff_t", "intptr_t":
		return "i64", true
	case "unsigned long", "unsigned long long", "uint64_t", "size_t", "uintptr_t":
		return "ui64", true
	case "float":
		return "f32", true
	case "double":
		return "f64", true
	default:
		// By-value struct / typedef / unknown type requires manual adapter
		return "", false
	}
}

func sanitizeWrapIdent(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "wrapped"
	}
	return strings.ToLower(b.String())
}

func sanitizeWrapParam(name string, idx int) string {
	if name == "" {
		return fmt.Sprintf("arg%d", idx)
	}
	switch name {
	case "fn", "let", "var", "class", "object", "enum", "struct", "protocol",
		"override", "self", "super", "in", "is", "as", "nil", "true", "false",
		"return", "if", "else", "while", "for", "switch", "case", "default",
		"break", "continue", "guard", "defer", "try", "import", "extern", "unsafe",
		"inout", "mutating", "flags", "type", "id":
		return name + "_"
	default:
		return name
	}
}

func generateWrapToml(opts wrapOptions) string {
	quoteList := func(items []string) string {
		if len(items) == 0 {
			return "[]"
		}
		quoted := make([]string, len(items))
		for i, s := range items {
			quoted[i] = fmt.Sprintf("%q", s)
		}
		return "[" + strings.Join(quoted, ", ") + "]"
	}
	fws := opts.frameworks
	if len(fws) == 0 {
		fws = []string{"Foundation"}
	}
	incDirs := opts.includes
	if len(incDirs) == 0 {
		incDirs = []string{"include"}
	}
	return fmt.Sprintf(`# Auto-generated by owift wrap
[package]
name = %q
entry = "src/%s_raw.ow"

[build]
macos_min = %q
arch = %q
frameworks = %s

[c_libs]
include_dirs = %s
lib_dirs = []
libs = %s
`, opts.pkgName, opts.pkgName, config.DefaultMacOSMin(), config.DefaultArch(), quoteList(fws), quoteList(incDirs), quoteList(opts.libs))
}
