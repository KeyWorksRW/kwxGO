// Command kwxgo is the developer CLI for kwxGO.
//
// It turns a fresh machine into a working Go + wxWidgets setup in three
// commands:
//
//	kwxgo setup   download the prebuilt bundle for this toolchain lane
//	kwxgo new     scaffold a new application
//	kwxgo build   compile it with the right cgo environment
//
// The CLI itself is pure Go (no cgo, no third-party modules) so it can be
// installed with `go install github.com/KeyWorksRW/kwxGO/cmd/kwxgo@latest`
// before any bundle or compiler is present.
package main

import (
	"fmt"
	"io"
	"os"
)

const cliVersion = "0.1.0"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		usage(os.Stdout)
		return 0
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		usage(os.Stdout)
		return 0
	case "version", "--version", "-v":
		fmt.Printf("kwxgo %s\n", cliVersion)
		return 0
	case "new":
		return cmdNew(rest)
	case "setup":
		return cmdSetup(rest)
	case "build":
		return cmdBuild(rest, false)
	case "run":
		return cmdBuild(rest, true)
	case "env":
		return cmdEnv(rest)
	case "doctor":
		return cmdDoctor(rest)
	default:
		fmt.Fprintf(os.Stderr, "kwxgo: unknown command %q\n\n", cmd)
		usage(os.Stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `kwxgo — build Go + wxWidgets applications

Usage:
  kwxgo <command> [arguments]

Commands:
  setup     Download and install the prebuilt wxWidgets bundle for this lane
  new       Scaffold a new kwxGO application
  build     Compile the application in the current directory
  run       Build, then run the application
  env       Print the cgo environment (CC, CXX, CGO_CFLAGS, CGO_LDFLAGS)
  doctor    Check the toolchain, bundle, and project state
  version   Print the kwxgo version

Run "kwxgo <command> -h" for the flags of a command.
`)
}

// failf reports an error on stderr and returns the conventional exit code.
func failf(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "kwxgo: "+format+"\n", a...)
	return 1
}
