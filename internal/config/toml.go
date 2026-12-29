package config

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"

	"owift/internal/bridge"
)

// Config represents the parsed owift.toml project configuration.
type Config struct {
	Package      PackageConfig
	Build        BuildConfig
	CLibs        CLibsConfig
	Bundle       BundleConfig
	Dependencies map[string]string
	RawHash      string // optional raw file content for build cache hashing
}

type BundleConfig struct {
	Name       string
	Identifier string
	Icon       string
}

type PackageConfig struct {
	Name  string
	Entry string
}

type BuildConfig struct {
	MacOSMin   string
	Arch       string // "x86_64", "arm64", "universal"
	Frameworks []string
	CFlags     []string
}

type CLibsConfig struct {
	IncludeDirs []string
	LibDirs     []string
	Libs        []string
}

// DefaultArch returns the default target architecture for the current host.
// On Apple Silicon Macs (darwin/arm64) it defaults to "arm64"; otherwise "x86_64".
func DefaultArch() string {
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		return "arm64"
	}
	return "x86_64"
}

// DefaultMacOSMin returns the default minimum macOS version for the current host.
// On Apple Silicon Macs (darwin/arm64) it defaults to "11.0"; otherwise "10.9".
func DefaultMacOSMin() string {
	if DefaultArch() == "arm64" {
		return "11.0"
	}
	return "10.9"
}

// Default returns a Config populated with SPEC §3.1 defaults,
// applying host architecture defaults and environment overrides
// (OWIFT_MACOS_MIN, OWIFT_ARCH).
func Default() *Config {
	cfg := &Config{
		Package: PackageConfig{
			Name:  "app",
			Entry: "src/main.ow",
		},
		Build: BuildConfig{
			MacOSMin:   DefaultMacOSMin(),
			Arch:       DefaultArch(),
			Frameworks: []string{"Foundation"},
		},
		Dependencies: make(map[string]string),
	}
	ApplyEnvOverrides(cfg)
	return cfg
}

// ApplyEnvOverrides applies runtime environment variable overrides to a Config.
// Supported variables:
//   - OWIFT_MACOS_MIN: overrides [build].macos_min for apps, single files, and libraries.
//   - OWIFT_ARCH: overrides [build].arch ("x86_64", "arm64", "universal").
func ApplyEnvOverrides(c *Config) {
	if c == nil {
		return
	}
	envMin := strings.TrimSpace(os.Getenv("OWIFT_MACOS_MIN"))
	envArch := strings.TrimSpace(os.Getenv("OWIFT_ARCH"))
	if envMin != "" {
		c.Build.MacOSMin = envMin
	}
	if envArch != "" {
		c.Build.Arch = envArch
		if envArch == "arm64" && envMin == "" && bridge.CompareVersions(c.Build.MacOSMin, "11.0") < 0 {
			c.Build.MacOSMin = "11.0"
		}
	}
}

// LoadFile reads and parses an owift.toml file.
func LoadFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(string(data))
}

// Parse parses owift.toml content without external dependencies (SPEC §3.1).
func Parse(src string) (*Config, error) {
	cfg := Default()
	seenSections := make(map[string]bool)
	seenKeys := make(map[string]map[string]bool)

	lines := strings.Split(src, "\n")
	curSection := ""

	for i := 0; i < len(lines); i++ {
		lineNo := i + 1
		line := strings.TrimSpace(stripInlineComment(lines[i]))
		if line == "" {
			continue
		}

		// Reject unsupported TOML table arrays [[...]]
		if strings.HasPrefix(line, "[[") {
			return nil, fmt.Errorf("owift.toml:%d: unsupported TOML table array syntax", lineNo)
		}

		// Section header [name]
		if strings.HasPrefix(line, "[") {
			if !strings.HasSuffix(line, "]") {
				return nil, fmt.Errorf("owift.toml:%d: malformed section header %q", lineNo, line)
			}
			sec := strings.TrimSpace(line[1 : len(line)-1])
			if sec == "" {
				return nil, fmt.Errorf("owift.toml:%d: empty section name", lineNo)
			}
			if seenSections[sec] {
				return nil, fmt.Errorf("owift.toml:%d: duplicate section [%s]", lineNo, sec)
			}
			seenSections[sec] = true
			seenKeys[sec] = make(map[string]bool)
			curSection = sec
			continue
		}

		if curSection == "" {
			return nil, fmt.Errorf("owift.toml:%d: key-value pair outside of any [section]", lineNo)
		}

		key, valStr, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("owift.toml:%d: expected 'key = value'", lineNo)
		}
		key = strings.TrimSpace(key)
		valStr = strings.TrimSpace(valStr)
		if key == "" {
			return nil, fmt.Errorf("owift.toml:%d: empty key name", lineNo)
		}
		if seenKeys[curSection][key] {
			return nil, fmt.Errorf("owift.toml:%d: duplicate key %q in section [%s]", lineNo, key, curSection)
		}
		seenKeys[curSection][key] = true

		// Support multi-line arrays `[ ... \n ... ]`
		if strings.HasPrefix(valStr, "[") && !strings.HasSuffix(valStr, "]") {
			var combined strings.Builder
			combined.WriteString(valStr)
			closed := false
			for i+1 < len(lines) {
				i++
				nextPart := strings.TrimSpace(stripInlineComment(lines[i]))
				if nextPart == "" {
					continue
				}
				combined.WriteByte(' ')
				combined.WriteString(nextPart)
				if strings.HasSuffix(nextPart, "]") {
					closed = true
					break
				}
			}
			if !closed {
				return nil, fmt.Errorf("owift.toml:%d: unterminated array for key %q", lineNo, key)
			}
			valStr = combined.String()
		}

		val, err := parseValue(valStr, lineNo)
		if err != nil {
			return nil, err
		}

		if err := assignConfig(cfg, curSection, key, val, lineNo); err != nil {
			return nil, err
		}
	}

	ApplyEnvOverrides(cfg)

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Validate checks arch and macos_min compatibility (SPEC §3.1).
func (c *Config) Validate() error {
	switch c.Build.Arch {
	case "x86_64", "arm64", "universal":
	default:
		return fmt.Errorf("owift.toml: unsupported build.arch %q (allowed: x86_64, arm64, universal)", c.Build.Arch)
	}
	if c.Build.Arch == "arm64" && bridge.CompareVersions(c.Build.MacOSMin, "11.0") < 0 {
		return fmt.Errorf("owift.toml: arch=\"arm64\" requires macos_min >= \"11.0\" (got %q)", c.Build.MacOSMin)
	}
	if c.Package.Name == "" {
		return fmt.Errorf("owift.toml: package.name must not be empty")
	}
	if c.Package.Entry == "" {
		return fmt.Errorf("owift.toml: package.entry must not be empty")
	}
	return nil
}

// SliceMinVersion returns the effective macOS deployment target for an architecture slice.
// For universal builds, arm64 automatically uses max(macos_min, "11.0").
func (c *Config) SliceMinVersion(sliceArch string) string {
	if sliceArch == "arm64" && bridge.CompareVersions(c.Build.MacOSMin, "11.0") < 0 {
		return "11.0"
	}
	return c.Build.MacOSMin
}

func stripInlineComment(line string) string {
	inQuote := false
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inQuote {
			escaped = true
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			continue
		}
		if ch == '#' && !inQuote {
			return line[:i]
		}
	}
	return line
}

func parseValue(raw string, lineNo int) (any, error) {
	if raw == "" {
		return nil, fmt.Errorf("owift.toml:%d: empty value", lineNo)
	}
	if strings.HasPrefix(raw, "\"") {
		s, err := strconv.Unquote(raw)
		if err != nil {
			return nil, fmt.Errorf("owift.toml:%d: invalid string literal %q: %w", lineNo, raw, err)
		}
		return s, nil
	}
	if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
		inner := strings.TrimSpace(raw[1 : len(raw)-1])
		if inner == "" {
			return []string{}, nil
		}
		items, err := splitArrayItems(inner, lineNo)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, it := range items {
			s, err := strconv.Unquote(it)
			if err != nil {
				return nil, fmt.Errorf("owift.toml:%d: array element %q must be a quoted string", lineNo, it)
			}
			out = append(out, s)
		}
		return out, nil
	}
	if raw == "true" {
		return true, nil
	}
	if raw == "false" {
		return false, nil
	}
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return n, nil
	}
	return nil, fmt.Errorf("owift.toml:%d: unsupported TOML literal %q", lineNo, raw)
}

func splitArrayItems(inner string, lineNo int) ([]string, error) {
	var items []string
	var cur strings.Builder
	inQuote := false
	escaped := false

	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && inQuote {
			cur.WriteByte(ch)
			escaped = true
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			cur.WriteByte(ch)
			continue
		}
		if ch == ',' && !inQuote {
			part := strings.TrimSpace(cur.String())
			if part != "" {
				items = append(items, part)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	if inQuote {
		return nil, fmt.Errorf("owift.toml:%d: unterminated string in array", lineNo)
	}
	if tail := strings.TrimSpace(cur.String()); tail != "" {
		items = append(items, tail)
	}
	return items, nil
}

func assignConfig(cfg *Config, sec, key string, val any, lineNo int) error {
	asString := func() (string, error) {
		s, ok := val.(string)
		if !ok {
			return "", fmt.Errorf("owift.toml:%d: [%s].%s must be a string", lineNo, sec, key)
		}
		return s, nil
	}
	asStringSlice := func() ([]string, error) {
		ss, ok := val.([]string)
		if !ok {
			return nil, fmt.Errorf("owift.toml:%d: [%s].%s must be a string array", lineNo, sec, key)
		}
		return ss, nil
	}

	switch sec {
	case "package":
		switch key {
		case "name":
			s, err := asString()
			if err != nil {
				return err
			}
			cfg.Package.Name = s
		case "entry":
			s, err := asString()
			if err != nil {
				return err
			}
			cfg.Package.Entry = s
		default:
			return fmt.Errorf("owift.toml:%d: unknown key %q in [package]", lineNo, key)
		}
	case "build":
		switch key {
		case "macos_min":
			s, err := asString()
			if err != nil {
				return err
			}
			cfg.Build.MacOSMin = s
		case "arch":
			s, err := asString()
			if err != nil {
				return err
			}
			cfg.Build.Arch = s
		case "frameworks":
			ss, err := asStringSlice()
			if err != nil {
				return err
			}
			cfg.Build.Frameworks = ss
		case "cflags":
			ss, err := asStringSlice()
			if err != nil {
				return err
			}
			cfg.Build.CFlags = ss
		default:
			return fmt.Errorf("owift.toml:%d: unknown key %q in [build]", lineNo, key)
		}
	case "c_libs":
		switch key {
		case "include_dirs":
			ss, err := asStringSlice()
			if err != nil {
				return err
			}
			cfg.CLibs.IncludeDirs = ss
		case "lib_dirs":
			ss, err := asStringSlice()
			if err != nil {
				return err
			}
			cfg.CLibs.LibDirs = ss
		case "libs":
			ss, err := asStringSlice()
			if err != nil {
				return err
			}
			cfg.CLibs.Libs = ss
		default:
			return fmt.Errorf("owift.toml:%d: unknown key %q in [c_libs]", lineNo, key)
		}
	case "dependencies":
		s, err := asString()
		if err != nil {
			return err
		}
		if cfg.Dependencies == nil {
			cfg.Dependencies = make(map[string]string)
		}
		cfg.Dependencies[key] = s
	case "bundle":
		s, err := asString()
		if err != nil {
			return err
		}
		switch key {
		case "name":
			cfg.Bundle.Name = s
		case "identifier":
			cfg.Bundle.Identifier = s
		case "icon":
			cfg.Bundle.Icon = s
		default:
			return fmt.Errorf("owift.toml:%d: unknown key %q in [bundle]", lineNo, key)
		}
	default:
		return fmt.Errorf("owift.toml:%d: unknown section [%s]", lineNo, sec)
	}
	return nil
}
