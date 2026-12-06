package bridge

import (
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CacheFilename returns the versioned gob cache filename (SPEC §2):
// cocoa_sdk<ver>_min<ver>_v025.gob
func CacheFilename(sdkVer, macOSMin string) string {
	clean := func(s string) string {
		s = strings.TrimSpace(s)
		if s == "" {
			return "unknown"
		}
		return strings.ReplaceAll(s, ".", "_")
	}
	return fmt.Sprintf("cocoa_sdk%s_min%s_%s.gob", clean(sdkVer), clean(macOSMin), CacheFormatVersion)
}

// DefaultCacheDir returns ~/.owift/cache.
func DefaultCacheDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".owift", "cache"), nil
}

// SaveCache serializes reg to a gob file inside cacheDir.
func SaveCache(cacheDir string, reg *Registry) (string, error) {
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(cacheDir, CacheFilename(reg.SDKVersion, reg.MacOSMin))
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	if err := gob.NewEncoder(f).Encode(reg); err != nil {
		return "", err
	}
	return path, nil
}

// LoadCache deserializes a Registry gob file for (sdkVer, macOSMin).
func LoadCache(cacheDir, sdkVer, macOSMin string) (*Registry, error) {
	path := filepath.Join(cacheDir, CacheFilename(sdkVer, macOSMin))
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var reg Registry
	if err := gob.NewDecoder(f).Decode(&reg); err != nil {
		return nil, err
	}
	if reg.FormatVer != CacheFormatVersion {
		return nil, fmt.Errorf("cache format mismatch: got %q, want %q", reg.FormatVer, CacheFormatVersion)
	}
	return &reg, nil
}
