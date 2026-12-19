package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"owift/internal/owiftfmt"
)

func cmdFmt(root string, args []string) error {
	checkOnly := false
	toStdout := false
	var targets []string

	for _, a := range args {
		switch a {
		case "--check":
			checkOnly = true
		case "--stdout":
			toStdout = true
		default:
			if !strings.HasPrefix(a, "-") {
				targets = append(targets, a)
			}
		}
	}

	if len(targets) == 0 {
		targets = []string{root}
	}

	var files []string
	seen := make(map[string]bool)
	addFile := func(p string) {
		abs, err := filepath.Abs(p)
		if err != nil {
			abs = p
		}
		if seen[abs] {
			return
		}
		seen[abs] = true
		files = append(files, p)
	}

	for _, t := range targets {
		st, err := os.Stat(t)
		if err != nil {
			return fmt.Errorf("fmt target not found: %w", err)
		}
		if !st.IsDir() {
			addFile(t)
			continue
		}
		err = filepath.WalkDir(t, func(p string, d fs.DirEntry, walkErr error) error {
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
			if strings.HasSuffix(p, ".ow") {
				addFile(p)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	if len(files) == 0 {
		fmt.Println("No .ow files found to format")
		return nil
	}

	unformatted := 0
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		orig := string(raw)
		formatted := owiftfmt.Format(orig)

		if toStdout {
			fmt.Print(formatted)
			continue
		}
		if formatted == orig {
			continue
		}
		if checkOnly {
			fmt.Printf("needs formatting: %s\n", f)
			unformatted++
			continue
		}
		info, err := os.Stat(f)
		mode := os.FileMode(0o644)
		if err == nil {
			mode = info.Mode().Perm()
		}
		if err := os.WriteFile(f, []byte(formatted), mode); err != nil {
			return err
		}
		fmt.Printf("formatted: %s\n", f)
	}

	if checkOnly && unformatted > 0 {
		return fmt.Errorf("%d file(s) need formatting (run 'owift fmt')", unformatted)
	}
	return nil
}
