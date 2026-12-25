// Package check runs a manifest's checks and says what it found.
package check

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jakewan/walkaround/internal/localpath"
	"github.com/jakewan/walkaround/internal/manifest"
)

const (
	// limit is how long one check may take.
	limit = 10 * time.Second
	// atOnce bounds how many run together, since each holds files open.
	atOnce = 16
)

// State is how a check turned out.
type State string

// The states of a check. One that could not be answered is never OK.
const (
	OK           State = "ok"
	Problem      State = "problem"
	CouldNotTell State = "could-not-tell"
)

// Result is what one check found.
type Result struct {
	Name     string
	Group    string
	State    State
	Severity manifest.Severity
	Findings []Finding
}

// Finding is one thing that needs attention.
type Finding struct {
	Code manifest.Code
	// Subject is the path as the manifest wrote it, or its label. It is empty
	// where the finding is about the whole check.
	Subject string
	// Says finishes a sentence that Subject begins.
	Says string
	manifest.Outcome
}

// Failed reports whether any result is severe enough to fail the run.
func Failed(results []Result) bool {
	return slices.ContainsFunc(results, func(r Result) bool { return r.Severity == manifest.Fail })
}

// Run runs every check and returns the results in the same order. home is what
// ~ stands for.
func Run(ctx context.Context, checks []manifest.Check, home string) []Result {
	return runEach(ctx, checks, limit, func(ctx context.Context, item manifest.Item) *Finding {
		return look(ctx, item, home)
	})
}

type looker func(context.Context, manifest.Item) *Finding

func runEach(ctx context.Context, checks []manifest.Check, limit time.Duration, look looker) []Result {
	results := make([]Result, len(checks))
	slots := make(chan struct{}, atOnce)
	done := make(chan struct{})
	for i, c := range checks {
		go func() {
			slots <- struct{}{}
			results[i] = result(c, runOne(ctx, c, limit, look))
			<-slots
			done <- struct{}{}
		}()
	}
	for range checks {
		<-done
	}
	return results
}

// runOne answers in time even when the check does not. What it leaves behind
// is stuck in the system, and nothing can be done for it but to stop waiting.
func runOne(ctx context.Context, c manifest.Check, limit time.Duration, look looker) []Finding {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// Room for every finding, so that sending never waits.
	found := make(chan Finding, len(c.Items)+1)
	go func() {
		defer close(found)
		defer func() {
			// What it crashed on can hold anything, so none of it is shown.
			if recover() != nil {
				found <- unfinished(c, "The check crashed.")
			}
		}()
		for _, item := range c.Items {
			finding := look(ctx, item)
			if ctx.Err() != nil && (finding == nil || finding.Code == manifest.CouldNotTell) {
				// It was told to stop, which is not an answer about the item.
				return
			}
			if finding != nil {
				found <- *finding
			}
		}
	}()

	var findings []Finding
	for {
		select {
		case finding, more := <-found:
			if more {
				findings = append(findings, finding)
				continue
			}
			if ctx.Err() == nil {
				return findings
			}
		case <-ctx.Done():
			// Both can be ready at once, so take what was already found.
			for len(found) > 0 {
				findings = append(findings, <-found)
			}
		}
		return append(findings, unfinished(c, "The check did not finish in time."))
	}
}

// unfinished takes the most severe outcome any of the check's items has for
// not being able to tell.
func unfinished(c manifest.Check, says string) Finding {
	worst := c.Items[0].Outcomes[manifest.CouldNotTell]
	for _, item := range c.Items[1:] {
		if outcome := item.Outcomes[manifest.CouldNotTell]; outcome.Severity.Compare(worst.Severity) < 0 {
			worst = outcome
		}
	}
	return Finding{Code: manifest.CouldNotTell, Says: says, Outcome: worst}
}

func result(c manifest.Check, findings []Finding) Result {
	r := Result{Name: c.Name, Group: c.Group, State: OK, Findings: findings}
	for _, finding := range findings {
		if finding.Code != manifest.CouldNotTell {
			r.State = Problem
		} else if r.State == OK {
			r.State = CouldNotTell
		}
		if finding.Severity.Compare(r.Severity) < 0 {
			r.Severity = finding.Severity
		}
	}
	return r
}

// look returns what is wrong with one path, or nil.
func look(ctx context.Context, item manifest.Item, home string) *Finding {
	find := func(code manifest.Code, says string) *Finding {
		subject := item.Path
		if item.Label != "" {
			subject = item.Label
		}
		return &Finding{Code: code, Subject: subject, Says: says, Outcome: item.Outcomes[code]}
	}
	cannotTell := func(err error) *Finding {
		return find(manifest.CouldNotTell, "could not be checked: "+reason(err))
	}

	path := item.Path
	if rest, fromHome := strings.CutPrefix(path, "~/"); fromHome {
		if !strings.HasPrefix(home, "/") {
			return find(manifest.CouldNotTell, "could not be checked: HOME does not say where the home directory is")
		}
		path = home + "/" + rest
	}
	held, err := localpath.Hold(ctx, path)
	if errors.Is(err, localpath.ErrMissing) {
		return find(manifest.Missing, "is missing")
	}
	if err != nil {
		return cannotTell(err)
	}
	defer held.Close()

	switch {
	case item.Type == manifest.File && held.Kind() != localpath.KindFile:
		return find(manifest.WrongType, "is not a file")
	case item.Type == manifest.Directory && held.Kind() != localpath.KindDirectory:
		return find(manifest.WrongType, "is not a directory")
	}
	if item.Executable {
		executable, err := held.Executable()
		if err != nil {
			return cannotTell(err)
		}
		if !executable {
			return find(manifest.NotExecutable, "is not executable")
		}
	}
	if item.NotEmpty {
		empty, err := held.Empty()
		if err != nil {
			return cannotTell(err)
		}
		if empty {
			return find(manifest.Empty, "is empty")
		}
	}
	return nil
}

// reason passes on only the sentences localpath is known to fix.
func reason(err error) string {
	var known localpath.CannotTellError
	if errors.As(err, &known) {
		return known.Error()
	}
	return localpath.ErrUnexpected.Error()
}
