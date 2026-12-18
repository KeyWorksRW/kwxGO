package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

// cmdSetup installs a prebuilt bundle for the detected (or given) lane.
//
//	kwxgo setup                 download the bundle for this lane
//	kwxgo setup --from <dir>    install an already-extracted bundle directory
//	kwxgo setup --from <file>   install from a local .tar.gz archive
//	kwxgo setup --url <url>     download a specific archive URL
//	kwxgo setup --lane <id>     override the detected lane
func cmdSetup(args []string) int {
	fs := flag.NewFlagSet("kwxgo setup", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	from := fs.String("from", "", "install from a local bundle directory or .tar.gz archive")
	url := fs.String("url", "", "download this bundle archive URL instead of the default")
	laneID := fs.String("lane", "", "lane to install (default: detected from the local toolchain)")
	force := fs.Bool("force", false, "reinstall even when a matching bundle is already present")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	var l lane
	if *laneID != "" {
		var ok bool
		l, ok = knownLanes[*laneID]
		if !ok {
			return failf("unknown lane %q (known: %s)", *laneID, knownLaneList())
		}
	} else {
		tc, err := detectToolchain()
		if err != nil {
			return failf("%v", err)
		}
		l = tc.Lane
	}

	dest, err := bundleDir(l)
	if err != nil {
		return failf("%v", err)
	}

	if !*force {
		if err := bundleReady(dest, l); err == nil {
			m, _ := installedManifest(dest)
			fmt.Printf("Bundle for %s is already installed at %s (version %s).\n",
				l.ID, dest, displayVersion(m))
			fmt.Println("Use --force to reinstall.")
			return 0
		}
	}

	var m bundleManifest
	switch {
	case *from != "":
		fi, err := os.Stat(*from)
		if err != nil {
			return failf("%v", err)
		}
		if fi.IsDir() {
			fmt.Printf("Installing bundle from directory %s ...\n", *from)
			m, err = installBundleFromDir(*from, dest)
		} else {
			fmt.Printf("Installing bundle from archive %s ...\n", *from)
			m, err = installBundleFromArchive(*from, dest, "")
		}
		if err != nil {
			return failf("%v", err)
		}
	case *url != "":
		m, err = downloadBundle(*url, dest)
		if err != nil {
			return failf("%v", err)
		}
	default:
		m, err = downloadBundle(bundleDownloadURL(l), dest)
		if err != nil {
			return failf("%v", err)
		}
	}

	if m.Lane != "" && m.Lane != l.ID {
		return failf("bundle installed at %s is for lane %s, but this toolchain is %s", dest, m.Lane, l.ID)
	}
	fmt.Printf("Installed %s bundle (%s) at %s\n", l.ID, displayVersion(m), dest)
	fmt.Printf("Next: run \"kwxgo new myapp\" to create an application.\n")
	return 0
}

func cmdEnv(args []string) int {
	fs := flag.NewFlagSet("kwxgo env", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	tc, err := detectToolchain()
	if err != nil {
		return failf("%v", err)
	}
	dir, err := resolveBundleDir(tc.Lane)
	if err != nil {
		return failf("%v", err)
	}
	env := cgoEnv(tc, dir)
	for _, kv := range env {
		fmt.Println(kv)
	}
	return 0
}

func cmdDoctor(args []string) int {
	fs := flag.NewFlagSet("kwxgo doctor", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	ok := true
	report := func(label, status, detail string) {
		if status == "FAIL" {
			ok = false
		}
		fmt.Printf("%-6s %-22s %s\n", status, label, detail)
	}

	tc, err := detectToolchain()
	if err != nil {
		report("toolchain", "FAIL", err.Error())
		return 1
	}
	report("toolchain", "ok", fmt.Sprintf("%s (CC=%s, CXX=%s)", tc.Lane.ID, tc.CC, tc.CXX))
	if tc.Windres != "" {
		report("windres", "ok", tc.Windres)
	} else if tc.Lane.GOOS == "windows" {
		report("windres", "warn", "not found; the Common Controls v6 manifest will be missing")
	}

	goPath := lookPath("go")
	if goPath == "" {
		report("go", "FAIL", "go not found on PATH")
	} else {
		report("go", "ok", goPath)
	}

	dir, err := resolveBundleDir(tc.Lane)
	if err != nil {
		report("bundle", "FAIL", err.Error())
		return 1
	}
	if err := bundleReady(dir, tc.Lane); err != nil {
		report("bundle", "FAIL", err.Error()+"\n       Run: kwxgo setup")
	} else {
		m, _ := installedManifest(dir)
		report("bundle", "ok", fmt.Sprintf("%s (%s) at %s", tc.Lane.ID, displayVersion(m), dir))
	}

	if _, err := os.Stat("go.mod"); err == nil {
		mp := readModulePath("go.mod")
		report("project", "ok", fmt.Sprintf("module %s", mp))
		if !hasBundleReplace("go.mod") {
			report("replace", "warn", "go.mod has no replace for "+bundleModulePath+
				"; run \"kwxgo build\" or \"kwxgo env\" to use the bundle directly")
		} else {
			report("replace", "ok", "go.mod points at the installed bundle")
		}
	} else {
		report("project", "note", "no go.mod in the current directory")
	}

	if !ok {
		return 1
	}
	return 0
}

// resolveBundleDir returns the installed bundle for the lane, or an error that
// tells the user how to install one.
func resolveBundleDir(l lane) (string, error) {
	dir, err := bundleDir(l)
	if err != nil {
		return "", err
	}
	if err := bundleReady(dir, l); err != nil {
		return "", fmt.Errorf("%v\nRun \"kwxgo setup\" to download the %s bundle.", err, l.ID)
	}
	return dir, nil
}

// cgoEnv returns the process environment additions needed to compile against
// the bundle at bundleDir using toolchain tc.
func cgoEnv(tc toolchain, bundleDir string) []string {
	flags := tc.Lane.linkFlags(bundleDir)
	// cgo splits LDFLAGS on spaces and treats '\' as an escape, so use
	// forward slashes everywhere.
	ld := ""
	for i, f := range flags {
		if i > 0 {
			ld += " "
		}
		ld += filepath.ToSlash(f)
	}
	cf := filepath.ToSlash(tc.Lane.cflags(bundleDir)[0])
	env := []string{
		"CGO_ENABLED=1",
		"CC=" + filepath.ToSlash(tc.CC),
		"CXX=" + filepath.ToSlash(tc.CXX),
		"CGO_CFLAGS=" + cf,
		"CGO_LDFLAGS=" + ld,
	}
	return env
}

func displayVersion(m bundleManifest) string {
	if m.Version != "" {
		return m.Version
	}
	return "unknown"
}

func knownLaneList() string {
	s := ""
	for i, id := range []string{
		"windows-amd64-clang-mingw", "windows-amd64-gcc-mingw",
		"linux-amd64-gcc", "darwin-arm64-clang",
	} {
		if i > 0 {
			s += ", "
		}
		s += id
	}
	return s
}
