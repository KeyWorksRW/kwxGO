package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The installed bundle ships the wx/ package and a go.mod that replaces the
// upstream import path with the local bundle directory. The CLI copies that
// replace line into the user's go.mod at `kwxgo new` time, so the file becomes
// byte-for-byte part of the user's module configuration.
const (
	bundleModulePath  = "github.com/KeyWorksRW/kwxGO"
	bundleReplaceMark = "// kwxgo-bundle"
)

// readModulePath returns the module path declared by a go.mod file, or "".
func readModulePath(gomod string) string {
	data, err := os.ReadFile(gomod)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "module ") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(line, "module "))
		if i := strings.IndexAny(rest, " \t"); i >= 0 {
			rest = rest[:i]
		}
		return strings.Trim(rest, `"`)
	}
	return ""
}

// hasBundleReplace reports whether gomod already replaces the wxGO module.
func hasBundleReplace(gomod string) bool {
	data, err := os.ReadFile(gomod)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, "replace "+bundleModulePath) {
			return true
		}
	}
	return false
}

// ensureBundleReplace appends a replace directive pointing the wxGO module at
// the installed bundle directory. It is idempotent: an existing replace line
// is rewritten to the current bundle path.
func ensureBundleReplace(gomod, bundleDir string) error {
	data, err := os.ReadFile(gomod)
	if err != nil {
		return err
	}
	// Paths in go.mod use forward slashes even on Windows.
	dir := filepath.ToSlash(bundleDir)
	line := fmt.Sprintf("replace %s => %s", bundleModulePath, dir)

	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	replaced := false
	for i, l := range lines {
		if strings.Contains(l, "replace "+bundleModulePath) {
			lines[i] = line
			replaced = true
		}
	}
	if !replaced {
		lines = append(lines, "", line)
	}
	out := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(gomod, []byte(out), 0o644); err != nil {
		return err
	}
	return nil
}
