package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// cmdBuild compiles the Go package in the current directory against the
// installed bundle, then optionally launches it.
//
// The build always:
//   - sets CGO_ENABLED=1 plus the bundle's include path and link line
//   - compiles a .rc file to <name>_windows.syso when windres is available
//   - passes -tags kwxrelease is NOT needed: the CLI supplies the flags
//     itself, so the wx package builds without the release-only file.
func cmdBuild(args []string, runAfter bool) int {
	fs := flag.NewFlagSet("kwxgo build", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	out := fs.String("o", "", "output file (default: <package directory name>[.exe])")
	debug := fs.Bool("debug", false, "disable optimization and inlining for debugging")
	tags := fs.String("tags", "", "additional build tags (comma-separated)")
	keep := fs.Bool("gui", true, "use the Windows GUI subsystem (-H=windowsgui)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	tc, err := detectToolchain()
	if err != nil {
		return failf("%v", err)
	}
	bdir, err := resolveBundleDir(tc.Lane)
	if err != nil {
		return failf("%v", err)
	}

	// Warn when go.mod does not point at the bundle: `go build` would then
	// resolve the wx package from a module proxy where the headers and archive
	// do not exist.
	if _, err := os.Stat("go.mod"); err == nil && !hasBundleReplace("go.mod") {
		fmt.Println("Note: go.mod does not replace github.com/KeyWorksRW/kwxGO with the installed bundle.")
		fmt.Println("      Re-run \"kwxgo new\" or add the replace line manually.")
	}

	// Windows: compile the .rc into a .syso in the package directory so the
	// Common Controls v6 manifest is embedded in the executable.
	if tc.Lane.GOOS == "windows" {
		if err := compileResources(tc); err != nil {
			fmt.Fprintf(os.Stderr, "kwxgo: warning: %v\n", err)
		}
	}

	// Determine the output path.
	exe := *out
	if exe == "" {
		name := filepath.Base(func() string {
			wd, err := os.Getwd()
			if err != nil {
				return "app"
			}
			return wd
		}())
		if tc.Lane.GOOS == "windows" {
			name += ".exe"
		}
		exe = name
	} else {
		// add extension when omitted on Windows
		if tc.Lane.GOOS == "windows" && filepath.Ext(exe) == "" {
			exe += ".exe"
		}
	}

	argsGo := []string{"build", "-o", exe}
	if *debug {
		argsGo = append(argsGo, "-gcflags=all=-N -l")
	}
	if tc.Lane.GOOS == "windows" && *keep {
		// Link as a GUI application so no console window appears.
		argsGo = append(argsGo, "-ldflags", "-H=windowsgui")
	}
	if *tags != "" {
		argsGo = append(argsGo, "-tags", *tags)
	}
	argsGo = append(argsGo, ".")

	cmd := exec.Command("go", argsGo...)
	cmd.Env = append(os.Environ(), cgoEnv(tc, bdir)...)
	cmd.Dir = "."
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	fmt.Printf("Building %s (%s) ...\n", exe, tc.Lane.ID)
	if err := cmd.Run(); err != nil {
		return failf("go build failed: %v", err)
	}
	fmt.Printf("Built %s\n", exe)

	if !runAfter {
		return 0
	}
	return launch(exe)
}

// compileResources finds a .rc file in the current directory and compiles it
// with windres into <basename>_windows.syso, which go build links automatically.
func compileResources(tc toolchain) error {
	rcs, err := filepath.Glob("*.rc")
	if err != nil || len(rcs) == 0 {
		return nil
	}
	if len(rcs) > 1 {
		return fmt.Errorf("found %d .rc files in this directory; expected one", len(rcs))
	}
	rc := rcs[0]
	if tc.Windres == "" {
		return fmt.Errorf("%s not compiled: windres not found (the executable will lack the Common Controls v6 manifest); install MSYS2 or set KWXGO_WINDRES", rc)
	}
	base := strings.TrimSuffix(rc, filepath.Ext(rc))
	syso := base + "_windows.syso"
	cmd := exec.Command(tc.Windres, "-i", rc, "-o", syso, "-O", "coff")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	fmt.Printf("windres: %s -> %s\n", rc, syso)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("windres failed for %s: %w", rc, err)
	}
	return nil
}

// launch starts the built executable detached from the CLI.
func launch(exe string) int {
	abs, err := filepath.Abs(exe)
	if err != nil {
		abs = exe
	}
	cmd := exec.Command(abs)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	fmt.Printf("Running %s ...\n", exe)
	if err := cmd.Start(); err != nil {
		return failf("cannot launch %s: %v", exe, err)
	}
	if err := cmd.Wait(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		return failf("%v", err)
	}
	return 0
}
