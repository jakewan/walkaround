package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/jakewan/walkaround/internal/check"
	"github.com/jakewan/walkaround/internal/localpath"
	"github.com/jakewan/walkaround/internal/manifest"
	"github.com/jakewan/walkaround/internal/report"
)

// maxManifest is far more than a manifest needs, and small enough that being
// pointed at the wrong file costs nothing.
const maxManifest = 1 << 20

func runCheck(ctx context.Context, args []string, env environment, stdout, stderr io.Writer) int {
	asked, err := parseCheckArgs(args)
	if err != nil {
		return refuse(stderr, err.Error())
	}
	if asked.help {
		return answer(stdout, help)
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
	help     bool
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
		case arg == "--help":
			asked.help = true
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
