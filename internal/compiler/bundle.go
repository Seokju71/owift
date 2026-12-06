package compiler

import (
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"owift/internal/config"
)

//go:embed assets/default_icon.icns
var defaultOwlIconICNS []byte

// CreateAppBundle packages binPath into a macOS .app bundle at <root>/<AppName>.app
// so Finder launches it without a Terminal window and with an optional icon.
func CreateAppBundle(root, binPath string, cfg *config.Config) (string, error) {
	if cfg == nil {
		cfg = config.Default()
	}
	appName := cfg.Bundle.Name
	if appName == "" {
		appName = cfg.Package.Name
	}
	bundleID := cfg.Bundle.Identifier
	if bundleID == "" {
		cleanPkg := strings.ReplaceAll(cfg.Package.Name, "_", "-")
		bundleID = "com.owift." + cleanPkg
	}
	exeName := cfg.Package.Name
	if exeName == "" {
		exeName = filepath.Base(binPath)
	}

	appDir := filepath.Join(root, appName+".app")
	contentsDir := filepath.Join(appDir, "Contents")
	macOSDir := filepath.Join(contentsDir, "MacOS")
	resDir := filepath.Join(contentsDir, "Resources")

	if err := os.MkdirAll(macOSDir, 0o755); err != nil {
		return "", err
	}
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		return "", err
	}

	// Copy compiled executable into Contents/MacOS/<exeName>
	binData, err := os.ReadFile(binPath)
	if err != nil {
		return "", fmt.Errorf("read binary for bundle: %w", err)
	}
	dstBin := filepath.Join(macOSDir, exeName)
	if err := os.WriteFile(dstBin, binData, 0o755); err != nil {
		return "", fmt.Errorf("write bundle executable: %w", err)
	}

	// Handle icon: custom [bundle].icon or embedded default Owl icon
	dstIcns := filepath.Join(resDir, "AppIcon.icns")
	if cfg.Bundle.Icon != "" {
		iconSrc := cfg.Bundle.Icon
		if !filepath.IsAbs(iconSrc) {
			iconSrc = filepath.Join(root, iconSrc)
		}
		if err := installBundleIcon(iconSrc, dstIcns); err != nil {
			return "", err
		}
	} else {
		if err := os.WriteFile(dstIcns, defaultOwlIconICNS, 0o644); err != nil {
			return "", fmt.Errorf("write default owl icon: %w", err)
		}
	}
	iconEntry := "\t<key>CFBundleIconFile</key>\n\t<string>AppIcon</string>\n"

	minOS := cfg.Build.MacOSMin
	if minOS == "" {
		minOS = "10.9"
	}

	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDevelopmentRegion</key>
	<string>en</string>
	<key>CFBundleExecutable</key>
	<string>%s</string>
	<key>CFBundleIdentifier</key>
	<string>%s</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleName</key>
	<string>%s</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>1.0</string>
	<key>CFBundleVersion</key>
	<string>1</string>
	<key>LSMinimumSystemVersion</key>
	<string>%s</string>
	<key>NSHighResolutionCapable</key>
	<true/>
%s</dict>
</plist>
`, exeName, bundleID, appName, minOS, iconEntry)

	if err := os.WriteFile(filepath.Join(contentsDir, "Info.plist"), []byte(plist), 0o644); err != nil {
		return "", fmt.Errorf("write Info.plist: %w", err)
	}

	return appDir, nil
}

func installBundleIcon(srcPath, dstIcns string) error {
	if _, err := os.Stat(srcPath); err != nil {
		return fmt.Errorf("bundle icon not found at %s: %w", srcPath, err)
	}
	if strings.EqualFold(filepath.Ext(srcPath), ".icns") {
		data, err := os.ReadFile(srcPath)
		if err != nil {
			return err
		}
		return os.WriteFile(dstIcns, data, 0o644)
	}

	// Convert .png (or other sips-supported image) to .icns using macOS sips + iconutil
	tmpDir, err := os.MkdirTemp("", "owift-icon-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	iconsetDir := filepath.Join(tmpDir, "AppIcon.iconset")
	if err := os.MkdirAll(iconsetDir, 0o755); err != nil {
		return err
	}

	sizes := []struct {
		px   int
		name string
	}{
		{16, "icon_16x16.png"},
		{32, "icon_16x16@2x.png"},
		{32, "icon_32x32.png"},
		{64, "icon_32x32@2x.png"},
		{128, "icon_128x128.png"},
		{256, "icon_128x128@2x.png"},
		{256, "icon_256x256.png"},
		{512, "icon_256x256@2x.png"},
		{512, "icon_512x512.png"},
		{1024, "icon_512x512@2x.png"},
	}

	for _, sz := range sizes {
		outPNG := filepath.Join(iconsetDir, sz.name)
		cmd := exec.Command("sips", "-s", "format", "png", "-z", fmt.Sprintf("%d", sz.px), fmt.Sprintf("%d", sz.px), srcPath, "--out", outPNG)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("sips failed for %s: %w (%s)", sz.name, err, string(out))
		}
	}

	cmd := exec.Command("iconutil", "-c", "icns", iconsetDir, "-o", dstIcns)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("iconutil failed: %w (%s)", err, string(out))
	}
	return nil
}
