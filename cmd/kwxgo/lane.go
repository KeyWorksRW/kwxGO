package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// lane identifies one platform + compiler ABI combination. A prebuilt bundle is
// locked to exactly one lane: the merged archive contains C++ objects built by
// a specific compiler with a specific C++ runtime, so mixing lanes produces
// link failures or silent ABI mismatches.
type lane struct {
	ID          string // e.g. windows-amd64-clang-mingw
	GOOS        string
	GOARCH      string
	Compiler    string // "clang" or "gcc"
	description string
}

// toolchain holds the resolved compiler executables for a lane.
type toolchain struct {
	CC      string
	CXX     string
	Windres string
	Lane    lane
}

var windowsSystemLibs = []string{
	"-lgdiplus", "-lmsimg32", "-lcomctl32", "-luuid", "-loleacc", "-lgdi32",
	"-luser32", "-lole32", "-loleaut32", "-luxtheme", "-lwinspool", "-lwinmm",
	"-lshell32", "-lcomdlg32", "-ladvapi32", "-lwsock32", "-lws2_32",
	"-lshlwapi", "-lversion", "-lopengl32",
}

var knownLanes = map[string]lane{
	"windows-amd64-clang-mingw": {
		ID: "windows-amd64-clang-mingw", GOOS: "windows", GOARCH: "amd64",
		Compiler: "clang", description: "Windows/amd64, clang (MinGW target), libc++",
	},
	"windows-amd64-gcc-mingw": {
		ID: "windows-amd64-gcc-mingw", GOOS: "windows", GOARCH: "amd64",
		Compiler: "gcc", description: "Windows/amd64, GCC (MinGW-w64), libstdc++",
	},
	"linux-amd64-gcc": {
		ID: "linux-amd64-gcc", GOOS: "linux", GOARCH: "amd64",
		Compiler: "gcc", description: "Linux/amd64, GCC",
	},
	"darwin-arm64-clang": {
		ID: "darwin-arm64-clang", GOOS: "darwin", GOARCH: "arm64",
		Compiler: "clang", description: "macOS/arm64, Apple clang",
	},
}

// linkFlags returns the cgo LDFLAGS needed to link against a bundle installed
// at bundleDir for this lane.
func (l lane) linkFlags(bundleDir string) []string {
	libDir := filepath.Join(bundleDir, "lib", "Release")
	flags := []string{"-L" + libDir}
	switch l.GOOS {
	case "windows":
		if l.Compiler == "clang" {
			// clang64's -lstdc++ resolves to libc++, and a dynamic libc++.dll
			// would require MSYS2 on PATH at runtime; -static keeps the .exe
			// depending only on Windows system DLLs.
			return append(flags,
				append([]string{"-Wl,--start-group", "-lkwxall", "-Wl,--end-group"},
					append(windowsSystemLibs, "-static", "-lc++", "-lunwind")...)...)
		}
		return append(flags,
			append([]string{"-Wl,--start-group", "-lkwxall", "-Wl,--end-group"},
				append(windowsSystemLibs, "-lstdc++", "-lgcc_s", "-lgcc")...)...)
	case "darwin":
		flags = append(flags, "-lkwxall",
			"-framework", "OpenGL", "-framework", "Cocoa",
			"-framework", "IOKit", "-framework", "Carbon",
			"-lc++")
	case "linux":
		flags = append(flags, "-Wl,--start-group", "-lkwxall", "-Wl,--end-group",
			"-lGL", "-lGLU", "-lstdc++")
	}
	return flags
}

// cflags returns the cgo CFLAGS needed to compile against a bundle.
func (l lane) cflags(bundleDir string) []string {
	return []string{"-I" + filepath.Join(bundleDir, "kwxFFI", "include")}
}

// detectTarget resolves the GOOS/GOARCH to build for, honoring GOOS/GOARCH.
func detectTarget() (goos, goarch string) {
	goos = os.Getenv("GOOS")
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch = os.Getenv("GOARCH")
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	return goos, goarch
}

// detectToolchain finds a usable compiler for the target and the matching lane.
// Environment overrides, in order: KWXGO_CC / KWXGO_CXX / KWXGO_WINDRES, then
// CC / CXX, then PATH, then the default MSYS2 installation directories.
func detectToolchain() (toolchain, error) {
	goos, goarch := detectTarget()
	var tc toolchain

	if goos != runtime.GOOS {
		return tc, fmt.Errorf("cross-compiling (%s/%s from %s/%s) is not supported; "+
			"build on the target platform", goos, goarch, runtime.GOOS, runtime.GOARCH)
	}

	if goos == "windows" {
		if cxx := firstExisting(os.Getenv("KWXGO_CXX"), os.Getenv("CXX")); cxx != "" {
			cc := firstExisting(os.Getenv("KWXGO_CC"), os.Getenv("CC"))
			if cc == "" {
				cc = guessCompanion(cxx)
			}
			if cc != "" {
				tc.CC, tc.CXX = cc, cxx
			}
		}
		if tc.CC == "" {
			if cc, cxx := findClangPair(); cc != "" {
				tc.CC, tc.CXX = cc, cxx
			} else if cc, cxx := findGCCPair(); cc != "" {
				tc.CC, tc.CXX = cc, cxx
			}
		}
		if tc.CC == "" {
			return tc, fmt.Errorf("no C compiler found.\n" +
				"Install MSYS2 (https://www.msys2.org) and run:\n" +
				"  pacman -S mingw-w64-clang-x86_64-toolchain\n" +
				"or set KWXGO_CC / KWXGO_CXX to your clang or gcc executables.")
		}
		tc.Windres = firstExisting(os.Getenv("KWXGO_WINDRES"),
			lookPath("windres"), lookPath("llvm-windres"),
			probe("C:/msys64/clang64/bin/windres.exe"),
			probe("C:/msys64/mingw64/bin/windres.exe"))
		tc.Lane = laneFor("windows", "amd64", tc.CXX)
		return tc, nil
	}

	// Unix: detect from CC/CXX or the default compiler.
	cxx := firstExisting(os.Getenv("KWXGO_CXX"), os.Getenv("CXX"), lookPath("clang++"), lookPath("g++"))
	cc := firstExisting(os.Getenv("KWXGO_CC"), os.Getenv("CC"), lookPath("clang"), lookPath("gcc"))
	if cc == "" || cxx == "" {
		return tc, fmt.Errorf("no C compiler found (need clang or gcc on PATH)")
	}
	tc.CC, tc.CXX = cc, cxx
	tc.Lane = laneFor(goos, goarch, cxx)
	return tc, nil
}

// laneFor maps a compiler name to the matching lane.
func laneFor(goos, goarch, compiler string) lane {
	base := strings.ToLower(filepath.Base(compiler))
	kind := "gcc"
	if strings.HasPrefix(base, "clang") || strings.Contains(base, "clang++") {
		kind = "clang"
	}
	id := fmt.Sprintf("%s-%s-%s", goos, goarch, kind)
	if goos == "windows" {
		if kind == "clang" {
			id = "windows-amd64-clang-mingw"
		} else {
			id = "windows-amd64-gcc-mingw"
		}
	} else if goos == "darwin" {
		id = "darwin-" + goarch + "-clang"
	} else {
		id = goos + "-" + goarch + "-gcc"
	}
	if l, ok := knownLanes[id]; ok {
		return l
	}
	return lane{ID: id, GOOS: goos, GOARCH: goarch, Compiler: kind,
		description: fmt.Sprintf("%s/%s, %s", goos, goarch, kind)}
}

// guessCompanion derives the C compiler from the C++ compiler path.
func guessCompanion(cxx string) string {
	for _, cand := range []string{
		strings.Replace(strings.ToLower(cxx), "clang++", "clang", 1),
		strings.Replace(strings.ToLower(cxx), "g++", "gcc", 1),
	} {
		if p := probe(cand); p != "" {
			return p
		}
	}
	return ""
}

func findClangPair() (string, string) {
	for _, d := range []string{"", "C:/msys64/clang64/bin/"} {
		cc := firstExisting(lookPath("clang"), probe(d+"clang.exe"), probe(d+"clang"))
		cxx := firstExisting(lookPath("clang++"), probe(d+"clang++.exe"), probe(d+"clang++"))
		if cc != "" && cxx != "" {
			return cc, cxx
		}
	}
	return "", ""
}

func findGCCPair() (string, string) {
	for _, d := range []string{"", "C:/msys64/ucrt64/bin/", "C:/msys64/mingw64/bin/"} {
		cc := firstExisting(lookPath("gcc"), probe(d+"gcc.exe"), probe(d+"gcc"))
		cxx := firstExisting(lookPath("g++"), probe(d+"g++.exe"), probe(d+"g++"))
		if cc != "" && cxx != "" {
			return cc, cxx
		}
	}
	return "", ""
}

func lookPath(name string) string {
	if name == "" {
		return ""
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return p
}

func probe(path string) string {
	if path == "" {
		return ""
	}
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		return path
	}
	return ""
}

func firstExisting(vals ...string) string {
	for _, v := range vals {
		if v == "" {
			continue
		}
		// First token of CC/CXX may carry arguments (e.g. "clang --target=...");
		// only a plain executable path is accepted here.
		v = strings.TrimSpace(v)
		if p := probe(v); p != "" {
			return p
		}
		if p := lookPath(v); p != "" {
			return p
		}
	}
	return ""
}
