package main

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidName(t *testing.T) {
	for _, n := range []string{"myapp", "my-app", "my_app", "app.v2", "A1"} {
		if !validName(n) {
			t.Errorf("validName(%q) = false, want true", n)
		}
	}
	for _, n := range []string{"", ".", "..", "a/b", "a b", "a:b"} {
		if validName(n) {
			t.Errorf("validName(%q) = true, want false", n)
		}
	}
}

func TestLaneFor(t *testing.T) {
	cases := []struct {
		goos, goarch, compiler, want string
	}{
		{"windows", "amd64", "C:/msys64/clang64/bin/clang++.exe", "windows-amd64-clang-mingw"},
		{"windows", "amd64", "g++.exe", "windows-amd64-gcc-mingw"},
		{"darwin", "arm64", "/usr/bin/clang++", "darwin-arm64-clang"},
		{"linux", "amd64", "/usr/bin/g++", "linux-amd64-gcc"},
	}
	for _, c := range cases {
		if got := laneFor(c.goos, c.goarch, c.compiler).ID; got != c.want {
			t.Errorf("laneFor(%s,%s,%s) = %s, want %s", c.goos, c.goarch, c.compiler, got, c.want)
		}
	}
}

func TestLinkFlags(t *testing.T) {
	l := knownLanes["windows-amd64-clang-mingw"]
	flags := l.linkFlags("/tmp/bundle")
	joined := filepath.ToSlash(strings.Join(flags, " "))
	if !strings.Contains(joined, "-L/tmp/bundle/lib/Release") {
		t.Errorf("missing library path in %q", joined)
	}
	if !strings.Contains(joined, "-lkwxall") {
		t.Errorf("missing -lkwxall in %q", joined)
	}
	if !strings.Contains(joined, "-static -lc++ -lunwind") {
		t.Errorf("missing static libc++ flags in %q", joined)
	}
	gcc := knownLanes["windows-amd64-gcc-mingw"]
	if !strings.Contains(strings.Join(gcc.linkFlags("/x"), " "), "-lstdc++") {
		t.Errorf("gcc lane should link libstdc++")
	}
}

func TestEnsureBundleReplace(t *testing.T) {
	dir := t.TempDir()
	gomod := filepath.Join(dir, "go.mod")
	base := "module example.com/app\n\ngo 1.21\n"
	if err := os.WriteFile(gomod, []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureBundleReplace(gomod, "/opt/kwxgo"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(gomod)
	if !strings.Contains(string(data), "replace github.com/KeyWorksRW/kwxGO => /opt/kwxgo") {
		t.Fatalf("replace line missing:\n%s", data)
	}
	// Idempotent rewrite to a new path.
	if err := ensureBundleReplace(gomod, "C:/bundle/dir"); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(gomod)
	s := string(data)
	if strings.Count(s, "replace github.com/KeyWorksRW/kwxGO") != 1 {
		t.Fatalf("expected exactly one replace line:\n%s", s)
	}
	if !strings.Contains(s, "=> C:/bundle/dir") || strings.Contains(s, "/opt/kwxgo") {
		t.Fatalf("replace line was not updated:\n%s", s)
	}
}

func TestExtractTarGzRejectsTraversal(t *testing.T) {
	arch := filepath.Join(t.TempDir(), "bad.tar.gz")
	f, err := os.Create(arch)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	body := []byte("x")
	if err := tw.WriteHeader(&tar.Header{Name: "../escape.txt", Mode: 0o644, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	tw.Close()
	gz.Close()
	f.Close()
	if err := extractTarGz(arch, t.TempDir()); err == nil {
		t.Fatal("expected traversal error, got nil")
	}
}

func TestReadModulePath(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "go.mod")
	if err := os.WriteFile(p, []byte("module \"example.com/x\" // comment\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readModulePath(p); got != "example.com/x" {
		t.Errorf("readModulePath = %q", got)
	}
}
