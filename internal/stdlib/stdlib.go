package stdlib

import (
	"embed"
	"path/filepath"
)

//go:embed core/*.ow
var coreFS embed.FS

// Read loads an embedded standard library module by relative path (e.g. "path.ow", "rt.ow").
func Read(relPath string) ([]byte, bool) {
	p := filepath.ToSlash(filepath.Join("core", relPath))
	data, err := coreFS.ReadFile(p)
	if err != nil {
		return nil, false
	}
	return data, true
}
