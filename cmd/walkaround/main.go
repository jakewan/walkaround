// Command walkaround checks a machine against a manifest and shows what needs
// attention.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/jakewan/walkaround/internal/check"
	"github.com/jakewan/walkaround/internal/localpath"
	"github.com/jakewan/walkaround/internal/manifest"
	"github.com/jakewan/walkaround/internal/report"
)

const (
	exitHealthy = 0
	// exitFailed reports at least one check at fail severity.
	exitFailed = 1
	// exitUsage reports a command used wrongly, or a manifest that cannot be
	// used.
	exitUsage = 2
	// exitUnfinished reports that walkaround itself could not finish, which says
	// nothing about the machine.
	exitUnfinished = 3
)

// maxManifest is far more than a manifest needs, and small enough that being
// pointed at the wrong file costs nothing.
const maxManifest = 1 << 20

const usage = `usage:
  walkaround check [--manifest FILE] [--all] [--json] [NAME...]
  walkaround --version
  walkaround --help`

const help = `walkaround checks a machine against a manifest you write, and shows what needs
attention.

` + usage + `

  --manifest FILE  use FILE instead of $XDG_CONFIG_HOME/walkaround/manifest.yml,
                   or ~/.config/walkaround/manifest.yml where that is not set
  --all            name the checks that passed too
  --json           write every result as JSON
  NAME             run only this check, or this group

exit status:
  0  nothing failed; there can still be warnings
  1  at least one check failed, or could not tell and counts as a failure
  2  the command was used wrongly, or the manifest could not be used
  3  walkaround could not finish

It is safe to run. It changes nothing on the machine, uses no network, starts no
program, and never prints environment values or file contents. A manifest cannot
name a program to run. Two limits:
  - Reading a file, listing a folder or following a link can update the
    last-read time the system keeps for it.
  - It looks only where the system says a filesystem is local. It cannot see that
    a local filesystem is on a remote disk, or stop a network share from being
    mounted in the instant before it crosses into a local one.
What it prints is its own findings plus names, paths, labels and remedies from
the manifest, so the manifest's author decides whether those are safe to share.

Checking works on Linux only for now.`

// environment is all that is taken from the caller's.
type environment struct {
	home   string
	config string
}

func main() {
	// The YAML library reads anything shaped like a date, and Go then opens the
	// file $TZ names to learn the local time zone.
	time.Local = time.UTC
	// Without build information the pointer is nil, which version reports.
	build, _ := debug.ReadBuildInfo()
	env := environment{home: os.Getenv("HOME"), config: os.Getenv("XDG_CONFIG_HOME")}
	os.Exit(run(context.Background(), os.Args[1:], env, build, os.Stdout, os.Stderr))
}

// run handles one invocation. Diagnostics go to stderr, so stdout carries only
// what was asked for.
func run(ctx context.Context, args []string, env environment, build *debug.BuildInfo, stdout, stderr io.Writer) (code int) {
	defer func() {
		// What it crashed on can hold anything, so none of it is shown.
		if recover() != nil {
			code = say(stderr, "it crashed before it could finish", exitUnfinished)
		}
	}()
	if len(args) == 0 {
		// Not a success: a caller reading only the status would take that for
		// a healthy machine.
		return refuse(stderr, "no command was given, so nothing was checked")
	}
	if args[0] == "check" {
		return runCheck(ctx, args[1:], env, stdout, stderr)
	}
	if len(args) > 1 {
		return refuse(stderr, fmt.Sprintf("unexpected argument %q", args[1]))
	}
	switch args[0] {
	case "--version":
		return answer(stdout, "walkaround "+version(build))
	case "--help":
		return answer(stdout, help)
	}
	return refuse(stderr, fmt.Sprintf("unknown argument %q", args[0]))
}

func runCheck(ctx context.Context, args []string, env environment, stdout, stderr io.Writer) int {
	asked, err := parseCheckArgs(args)
	if err != nil {
		return refuse(stderr, err.Error())
	}
	m, err := readManifest(ctx, asked.manifest, env)
	if err != nil {
		return say(stderr, err.Error(), exitUsage)
	}
	checks, err := choose(m.Checks, asked.names)
	if err != nil {
		return say(stderr, err.Error(), exitUsage)
	}
	results := check.Run(ctx, checks, env.home)
	if asked.json {
		err = report.JSON(stdout, results)
	} else {
		err = report.Text(stdout, results, asked.all)
	}
	if err != nil {
		return exitUnfinished
	}
	if check.Failed(results) {
		return exitFailed
	}
	return exitHealthy
}

type checkArgs struct {
	manifest string
	all      bool
	json     bool
	names    []string
}

func parseCheckArgs(args []string) (checkArgs, error) {
	var asked checkArgs
	for i := 0; i < len(args); i++ {
		arg := args[i]
		file, hasFile := strings.CutPrefix(arg, "--manifest=")
		switch {
		case arg == "--":
			asked.names = append(asked.names, args[i+1:]...)
			return asked, nil
		case arg == "--all":
			asked.all = true
		case arg == "--json":
			asked.json = true
		case arg == "--manifest" || hasFile:
			if !hasFile {
				file = ""
				if i++; i < len(args) {
					file = args[i]
				}
			}
			if file == "" {
				return checkArgs{}, errors.New("--manifest needs a file")
			}
			asked.manifest = file
		case strings.HasPrefix(arg, "-"):
			return checkArgs{}, fmt.Errorf("unknown argument %q", arg)
		default:
			asked.names = append(asked.names, arg)
		}
	}
	return asked, nil
}

// readManifest reads file, or the default where file is empty. Its errors never
// say where the default is, since that comes from the environment.
func readManifest(ctx context.Context, file string, env environment) (manifest.Manifest, error) {
	what := "the manifest"
	if file == "" {
		what = "the default manifest"
		config := env.config
		if !strings.HasPrefix(config, "/") {
			if !strings.HasPrefix(env.home, "/") {
				return manifest.Manifest{}, errors.New("neither HOME nor XDG_CONFIG_HOME says where the default manifest is; name one with --manifest")
			}
			config = env.home + "/.config"
		}
		file = config + "/walkaround/manifest.yml"
	}
	data, err := readFile(ctx, file)
	if err != nil {
		return manifest.Manifest{}, fmt.Errorf("%s could not be read: %w", what, err)
	}
	m, err := manifest.Parse(data)
	if err != nil {
		return manifest.Manifest{}, fmt.Errorf("%s was refused: %w", what, err)
	}
	return m, nil
}

func readFile(ctx context.Context, file string) ([]byte, error) {
	if !strings.HasPrefix(file, "/") {
		dir, err := localpath.WorkingDirectory()
		if err != nil {
			return nil, err
		}
		file = dir + "/" + file
	}
	held, err := localpath.Hold(ctx, file)
	if err != nil {
		return nil, err
	}
	defer held.Close()
	return held.Read(maxManifest)
}

// choose returns the checks that names ask for, each once and in the manifest's
// order, or all of them where there are no names.
func choose(checks []manifest.Check, names []string) ([]manifest.Check, error) {
	if len(names) == 0 {
		return checks, nil
	}
	for _, name := range names {
		if !slices.ContainsFunc(checks, func(c manifest.Check) bool { return goesBy(c, name) }) {
			return nil, fmt.Errorf("no check or group is named %q", name)
		}
	}
	var chosen []manifest.Check
	for _, c := range checks {
		if slices.ContainsFunc(names, func(name string) bool { return goesBy(c, name) }) {
			chosen = append(chosen, c)
		}
	}
	return chosen, nil
}

func goesBy(c manifest.Check, name string) bool {
	return name != "" && (c.Name == name || c.Group == name)
}

func answer(stdout io.Writer, text string) int {
	if _, err := fmt.Fprintln(stdout, text); err != nil {
		return exitUnfinished
	}
	return exitHealthy
}

// refuse is for a command used wrongly, where seeing how to use it helps.
func refuse(stderr io.Writer, problem string) int {
	return say(stderr, problem+"\n"+usage, exitUsage)
}

func say(stderr io.Writer, problem string, code int) int {
	if _, err := fmt.Fprintf(stderr, "walkaround: %s\n", problem); err != nil {
		return exitUnfinished
	}
	return code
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
