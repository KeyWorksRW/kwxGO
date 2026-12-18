package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// bundleManifest is written into every release archive as kwxgo-bundle.json
// and copied into the installed bundle directory. It lets the CLI refuse a
// bundle built for a different lane or an unrelated commit.
type bundleManifest struct {
	Lane       string `json:"lane"`
	Version    string `json:"version"`
	Commit     string `json:"commit,omitempty"`
	GoVersion  string `json:"go_version,omitempty"`
	CreatedUTC string `json:"created_utc,omitempty"`
}

const bundleManifestFile = "kwxgo-bundle.json"

// bundleAssetName returns the release asset filename for a lane.
func bundleAssetName(l lane) string {
	return "kwxgo-" + l.ID + ".tar.gz"
}

// bundleReleaseTag returns the rolling GitHub release tag for a lane.
func bundleReleaseTag(l lane) string {
	return "kwxgo-" + l.ID + "-latest"
}

// bundleDownloadURL returns the default download URL for a lane, honoring
// KWXGO_BUNDLE_URL (a full URL override) and KWXGO_REPO (owner/repo override).
func bundleDownloadURL(l lane) string {
	if u := os.Getenv("KWXGO_BUNDLE_URL"); u != "" {
		return u
	}
	repo := os.Getenv("KWXGO_REPO")
	if repo == "" {
		repo = "KeyWorksRW/kwxGO"
	}
	return fmt.Sprintf("https://github.com/%s/releases/download/%s/%s",
		repo, bundleReleaseTag(l), bundleAssetName(l))
}

// bundleRoot returns the directory under which per-lane bundles are installed:
// the OS cache directory, e.g. %LOCALAPPDATA%\kwxgo on Windows. KWXGO_HOME
// overrides it.
func bundleRoot() (string, error) {
	if h := os.Getenv("KWXGO_HOME"); h != "" {
		return h, nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine the user cache directory: %w", err)
	}
	return filepath.Join(base, "kwxgo"), nil
}

// bundleDir returns the install directory for a lane.
func bundleDir(l lane) (string, error) {
	root, err := bundleRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "bundles", l.ID), nil
}

// installedManifest reads the manifest of an installed bundle. A missing
// manifest or bundle returns a non-nil error.
func installedManifest(dir string) (bundleManifest, error) {
	var m bundleManifest
	data, err := os.ReadFile(filepath.Join(dir, bundleManifestFile))
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, fmt.Errorf("invalid %s in %s: %w", bundleManifestFile, dir, err)
	}
	return m, nil
}

// bundleLayoutOK reports whether dir contains the required bundle files.
func bundleLayoutOK(dir string) error {
	need := []string{
		filepath.Join(dir, "kwxFFI", "include", "kwx_classes.h"),
		filepath.Join(dir, "lib", "Release", "libkwxall.a"),
		filepath.Join(dir, "wx", "app.go"),
	}
	for _, p := range need {
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("bundle at %s is incomplete (missing %s)", dir, p)
		}
	}
	return nil
}

// bundleReady reports whether dir holds a usable bundle for the lane: the
// manifest matches and the required files exist.
func bundleReady(dir string, l lane) error {
	m, err := installedManifest(dir)
	if err != nil {
		return fmt.Errorf("no installed bundle at %s: %w", dir, err)
	}
	if l.ID != "" && m.Lane != "" && m.Lane != l.ID {
		return fmt.Errorf("bundle at %s was built for lane %s, not %s", dir, m.Lane, l.ID)
	}
	return bundleLayoutOK(dir)
}

// installBundleFromArchive extracts a .tar.gz bundle into dest, replacing any
// previous contents. The archive is verified with sha256 when wantSHA is set.
func installBundleFromArchive(archivePath, dest, wantSHA string) (bundleManifest, error) {
	var m bundleManifest

	if wantSHA != "" {
		got, err := fileSHA256(archivePath)
		if err != nil {
			return m, err
		}
		if !strings.EqualFold(got, wantSHA) {
			return m, fmt.Errorf("checksum mismatch for %s: got %s, want %s",
				filepath.Base(archivePath), got, wantSHA)
		}
	}

	tmp, err := os.MkdirTemp(filepath.Dir(dest), ".extract-*")
	if err != nil {
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return m, err
		}
		tmp, err = os.MkdirTemp(filepath.Dir(dest), ".extract-*")
		if err != nil {
			return m, err
		}
	}
	defer os.RemoveAll(tmp)

	if err := extractTarGz(archivePath, tmp); err != nil {
		return m, err
	}
	if err := bundleLayoutOK(tmp); err != nil {
		// Verify the layout before replacing a working install.
		return m, fmt.Errorf("downloaded archive is not a valid kwxGO bundle: %w", err)
	}
	if m, err = installedManifest(tmp); err != nil {
		return m, fmt.Errorf("downloaded archive lacks %s: %w", bundleManifestFile, err)
	}

	// Keep any previously installed go.mod? The bundle owns it, so replace
	// the whole directory to avoid stale files across versions.
	if err := os.RemoveAll(dest); err != nil {
		return m, fmt.Errorf("cannot replace %s: %w", dest, err)
	}
	if err := os.Rename(tmp, dest); err != nil {
		return m, fmt.Errorf("cannot move extracted bundle into %s: %w", dest, err)
	}
	return m, nil
}

// installBundleFromDir copies an already-extracted bundle directory into dest.
func installBundleFromDir(src, dest string) (bundleManifest, error) {
	var m bundleManifest
	if err := bundleLayoutOK(src); err != nil {
		return m, fmt.Errorf("%s is not a valid bundle: %w", src, err)
	}
	if m, err := installedManifest(src); err != nil {
		return m, err
	} else if m.Lane == "" {
		return m, fmt.Errorf("%s lacks a lane in %s", src, bundleManifestFile)
	}
	if absSrc, err := filepath.Abs(src); err == nil {
		if absDest, err := filepath.Abs(dest); err == nil && absSrc == absDest {
			return installedManifest(dest)
		}
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dest), ".copy-*")
	if err != nil {
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return m, err
		}
		tmp, err = os.MkdirTemp(filepath.Dir(dest), ".copy-*")
		if err != nil {
			return m, err
		}
	}
	defer os.RemoveAll(tmp)
	if err := copyTree(src, tmp); err != nil {
		return m, err
	}
	if err := os.RemoveAll(dest); err != nil {
		return m, err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return m, err
	}
	return installedManifest(dest)
}

// downloadBundle downloads the archive for url into a temp file, verifies the
// optional sidecar .sha256, and extracts it into dest.
func downloadBundle(url, dest string) (bundleManifest, error) {
	var m bundleManifest
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return m, err
	}
	tmpFile, err := os.CreateTemp(filepath.Dir(dest), ".download-*.tar.gz")
	if err != nil {
		return m, err
	}
	tmpName := tmpFile.Name()
	defer os.Remove(tmpName)

	fmt.Printf("Downloading %s\n", url)
	client := &http.Client{Timeout: 15 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		tmpFile.Close()
		return m, fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		tmpFile.Close()
		return m, fmt.Errorf("download failed: %s returned %s", url, resp.Status)
	}
	if _, err := io.Copy(tmpFile, resp.Body); err != nil {
		tmpFile.Close()
		return m, fmt.Errorf("download interrupted: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return m, err
	}

	sha := fetchSidecarSHA(url + ".sha256")
	if sha == "" {
		fmt.Println("Note: no .sha256 published for this bundle; skipping checksum verification.")
	}
	return installBundleFromArchive(tmpName, dest, sha)
}

// fetchSidecarSHA downloads a "<asset>.sha256" file and returns its first
// token, or "" when the sidecar is absent or unreadable.
func fetchSidecarSHA(url string) string {
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(url)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		return ""
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return ""
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// extractTarGz extracts a gzip-compressed tar archive into dest, rejecting
// entries that would escape dest.
func extractTarGz(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("%s is not a gzip archive: %w", archive, err)
	}
	defer gz.Close()

	destAbs, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading archive: %w", err)
		}
		name := strings.TrimPrefix(hdr.Name, "./")
		name = filepath.FromSlash(name)
		if name == "" || name == "." {
			continue
		}
		target := filepath.Join(destAbs, name)
		if target != destAbs && !strings.HasPrefix(target, destAbs+string(os.PathSeparator)) {
			return fmt.Errorf("archive entry escapes destination: %s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(hdr.Mode)&0o777|0o600)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		case tar.TypeSymlink:
			// Bundles contain no symlinks; ignore rather than create one.
		default:
			// Skip metadata entries (pax headers, etc.).
		}
	}
}

// copyTree recursively copies src into dst.
func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}
