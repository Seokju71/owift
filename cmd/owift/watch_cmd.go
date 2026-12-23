package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func cmdWatch(root string, args []string) error {
	var singleFile string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			return fmt.Errorf("unknown flag for watch: %s", a)
		}
		singleFile = a
	}

	snapshot := func() map[string]time.Time {
		m := make(map[string]time.Time)
		if singleFile != "" {
			if st, err := os.Stat(singleFile); err == nil {
				m[singleFile] = st.ModTime()
			}
			return m
		}
		tomlPath := filepath.Join(root, "owift.toml")
		if st, err := os.Stat(tomlPath); err == nil {
			m[tomlPath] = st.ModTime()
		}
		srcDir := filepath.Join(root, "src")
		_ = filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if strings.HasSuffix(path, ".ow") {
				if st, err := d.Info(); err == nil {
					m[path] = st.ModTime()
				}
			}
			return nil
		})
		return m
	}

	changed := func(prev, cur map[string]time.Time) bool {
		if len(prev) != len(cur) {
			return true
		}
		for k, tv := range cur {
			if pv, ok := prev[k]; !ok || !pv.Equal(tv) {
				return true
			}
		}
		return false
	}

	runCheck := func() {
		fmt.Printf("[%s] checking...\n", time.Now().Format("15:04:05"))
		if err := cmdCheck(root, singleFile); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}

	last := snapshot()
	runCheck()
	fmt.Println("Watching for changes (Ctrl+C to stop)...")
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for range ticker.C {
		cur := snapshot()
		if changed(last, cur) {
			last = cur
			runCheck()
		}
	}
	return nil
}
