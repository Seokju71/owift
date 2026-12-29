package config

import (
	"strings"
	"testing"
)

func TestParseValidTomlWithInlineCommentsAndMultilineArray(t *testing.T) {
	src := `
# owift.toml
[package]
name = "audio_tool" # inline comment
entry = "src/main.ow"

[build]
macos_min = "10.9"
arch = "universal"
frameworks = [
    "Foundation",
    "AppKit", # GUI
    "AudioToolbox",
]
cflags = ["-O3", "-ffast-math"]

[c_libs]
include_dirs = ["/usr/local/include"]
lib_dirs = ["/usr/local/lib"]
libs = ["sqlite3"]

[dependencies]
cocoa_ui = "../../libs/cocoa_ui"

[bundle]
name = "AudioTool"
identifier = "com.owift.audiotool"
icon = "assets/icon.png"
`
	cfg, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if cfg.Dependencies["cocoa_ui"] != "../../libs/cocoa_ui" {
		t.Fatalf("unexpected dependencies: %v", cfg.Dependencies)
	}
	if cfg.Bundle.Name != "AudioTool" || cfg.Bundle.Identifier != "com.owift.audiotool" || cfg.Bundle.Icon != "assets/icon.png" {
		t.Fatalf("unexpected bundle config: %+v", cfg.Bundle)
	}
	if cfg.Package.Name != "audio_tool" || cfg.Build.Arch != "universal" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if len(cfg.Build.Frameworks) != 3 || cfg.Build.Frameworks[1] != "AppKit" {
		t.Fatalf("unexpected frameworks: %v", cfg.Build.Frameworks)
	}
	if len(cfg.Build.CFlags) != 2 || cfg.Build.CFlags[0] != "-O3" || cfg.Build.CFlags[1] != "-ffast-math" {
		t.Fatalf("unexpected cflags: %v", cfg.Build.CFlags)
	}
	if cfg.SliceMinVersion("x86_64") != "10.9" || cfg.SliceMinVersion("arm64") != "11.0" {
		t.Fatalf("unexpected slice min versions: x86_64=%s arm64=%s", cfg.SliceMinVersion("x86_64"), cfg.SliceMinVersion("arm64"))
	}
}

func TestParseValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "duplicate section",
			src:  "[build]\narch = \"x86_64\"\n[build]\nmacos_min = \"10.9\"\n",
			want: "duplicate section [build]",
		},
		{
			name: "duplicate key",
			src:  "[build]\narch = \"x86_64\"\narch = \"arm64\"\n",
			want: `duplicate key "arch"`,
		},
		{
			name: "arm64 with macos_min 10.9",
			src:  "[build]\nmacos_min = \"10.9\"\narch = \"arm64\"\n",
			want: `arch="arm64" requires macos_min >= "11.0"`,
		},
		{
			name: "unsupported table array",
			src:  "[[targets]]\nname = \"a\"\n",
			want: "unsupported TOML table array",
		},
		{
			name: "unsupported float literal",
			src:  "[package]\nname = 3.14\n",
			want: "unsupported TOML literal",
		},
		{
			name: "cflags must be array",
			src:  "[build]\ncflags = \"-O3\"\n",
			want: "[build].cflags must be a string array",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.src)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Parse(%s) err = %v, want substring %q", tc.name, err, tc.want)
			}
		})
	}
}

func TestEnvOverrideMacOSMin(t *testing.T) {
	t.Setenv("OWIFT_MACOS_MIN", "10.14")

	def := Default()
	if def.Build.MacOSMin != "10.14" {
		t.Fatalf("Default().Build.MacOSMin = %q, want 10.14", def.Build.MacOSMin)
	}

	cfg, err := Parse("[build]\nmacos_min = \"10.9\"\narch = \"x86_64\"\n")
	if err != nil {
		t.Fatalf("Parse unexpected error: %v", err)
	}
	if cfg.Build.MacOSMin != "10.14" {
		t.Fatalf("Parse().Build.MacOSMin = %q, want 10.14", cfg.Build.MacOSMin)
	}

	t.Setenv("OWIFT_MACOS_MIN", "11.0")
	armCfg, err := Parse("[build]\nmacos_min = \"10.9\"\narch = \"arm64\"\n")
	if err != nil {
		t.Fatalf("Parse with OWIFT_MACOS_MIN=11.0 and arm64 unexpected error: %v", err)
	}
	if armCfg.Build.MacOSMin != "11.0" {
		t.Fatalf("armCfg.Build.MacOSMin = %q, want 11.0", armCfg.Build.MacOSMin)
	}
}

func TestEnvOverrideArch(t *testing.T) {
	t.Setenv("OWIFT_MACOS_MIN", "")
	t.Setenv("OWIFT_ARCH", "arm64")

	cfg, err := Parse("[build]\nmacos_min = \"10.9\"\narch = \"x86_64\"\n")
	if err != nil {
		t.Fatalf("Parse with OWIFT_ARCH=arm64 unexpected error: %v", err)
	}
	if cfg.Build.Arch != "arm64" {
		t.Fatalf("cfg.Build.Arch = %q, want arm64", cfg.Build.Arch)
	}
	if cfg.Build.MacOSMin != "11.0" {
		t.Fatalf("cfg.Build.MacOSMin = %q, want 11.0 (auto-bumped for arm64)", cfg.Build.MacOSMin)
	}

	t.Setenv("OWIFT_ARCH", "universal")
	uniCfg, err := Parse("[build]\nmacos_min = \"10.9\"\narch = \"x86_64\"\n")
	if err != nil {
		t.Fatalf("Parse with OWIFT_ARCH=universal unexpected error: %v", err)
	}
	if uniCfg.Build.Arch != "universal" {
		t.Fatalf("uniCfg.Build.Arch = %q, want universal", uniCfg.Build.Arch)
	}
	if uniCfg.SliceMinVersion("x86_64") != "10.9" || uniCfg.SliceMinVersion("arm64") != "11.0" {
		t.Fatalf("unexpected universal slice mins: x86_64=%s arm64=%s", uniCfg.SliceMinVersion("x86_64"), uniCfg.SliceMinVersion("arm64"))
	}
}
