// Command walkaround will check a machine against a manifest and show what
// needs attention. It checks nothing yet.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"
)

const (
	// exitFailure reports a command that was called correctly but could not do
	// its job.
	exitFailure = 1
	// exitUsage is the conventional status for a command-line usage error.
	exitUsage = 2
)

const usage = `usage:
  walkaround --version
  walkaround --help`

const help = `walkaround will check a machine against a manifest you write, and show what
needs attention. It is at its very start: it checks nothing yet.

` + usage

func main() {
	// Without build information the pointer is nil, which version reports.
	build, _ := debug.ReadBuildInfo()
	os.Exit(run(os.Args[1:], build, os.Stdout, os.Stderr))
}

// run handles one invocation. Diagnostics go to stderr, so stdout carries only
// what was asked for.
func run(args []string, build *debug.BuildInfo, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		// Not a success: a caller reading only the status would take that for
		// a healthy machine.
		return refuse(stderr, "there are no checks yet, so nothing was checked")
	}
	if len(args) > 1 {
		return refuse(stderr, fmt.Sprintf("unexpected argument %q", args[1]))
	}
	switch args[0] {
	case "--version":
		return answer(stdout, "walkaround "+version(build))
	case "--help", "-h":
		return answer(stdout, help)
	}
	return refuse(stderr, fmt.Sprintf("unknown argument %q", args[0]))
}

func answer(stdout io.Writer, text string) int {
	if _, err := fmt.Fprintln(stdout, text); err != nil {
		return exitFailure
	}
	return 0
}

func refuse(stderr io.Writer, problem string) int {
	if _, err := fmt.Fprintf(stderr, "walkaround: %s\n%s\n", problem, usage); err != nil {
		return exitFailure
	}
	return exitUsage
}

// version describes a build from what Go recorded in it, so no build step has
// to pass a version in. Go records the commit only for a build made in a
// checkout.
func version(build *debug.BuildInfo) string {
	if build == nil {
		return "unknown"
	}
	settings := make(map[string]string, len(build.Settings))
	for _, s := range build.Settings {
		settings[s.Key] = s.Value
	}
	commit := settings["vcs.revision"]
	if commit == "" {
		return build.Main.Version
	}
	if settings["vcs.modified"] == "true" {
		commit += ", with uncommitted changes"
	}
	return fmt.Sprintf("%s (commit %s)", build.Main.Version, commit)
}
