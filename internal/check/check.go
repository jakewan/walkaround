// Package check runs a manifest's checks and says what it found.
package check

import (
	"context"
	"errors"
	"fmt"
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
	return runEach(ctx, checks, limit, func(ctx context.Context, item manifest.Item) []Finding {
		return look(ctx, item, home)
	})
}

type looker func(context.Context, manifest.Item) []Finding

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
	// Room for every item's findings, so that sending never waits.
	found := make(chan []Finding, len(c.Items)+1)
	go func() {
		defer close(found)
		defer func() {
			// What it crashed on can hold anything, so none of it is shown.
			if recover() != nil {
				found <- []Finding{unfinished(c, "The check crashed.")}
			}
		}()
		for _, item := range c.Items {
			findings := look(ctx, item)
			if ctx.Err() != nil {
				// Not being able to tell is then only being told to stop, which says
				// nothing about the item.
				found <- slices.DeleteFunc(findings, func(f Finding) bool { return f.Code == manifest.CouldNotTell })
				return
			}
			found <- findings
		}
	}()

	var findings []Finding
	for {
		select {
		case more, open := <-found:
			if open {
				findings = append(findings, more...)
				continue
			}
			if ctx.Err() == nil {
				return findings
			}
		case <-ctx.Done():
			// Both can be ready at once, so take what was already found.
			for len(found) > 0 {
				findings = append(findings, (<-found)...)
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

// look returns everything wrong with one path. A path that is not the kind of
// thing asked for ends it, and every question after that is answered on its own,
// so that a mild finding never hides a severe one.
func look(ctx context.Context, item manifest.Item, home string) []Finding {
	var found []Finding
	add := func(code manifest.Code, says string) {
		subject := item.Path
		if item.Label != "" {
			subject = item.Label
		}
		found = append(found, Finding{Code: code, Subject: subject, Says: says, Outcome: item.Outcomes[code]})
	}
	cannotTell := func(err error) { add(manifest.CouldNotTell, "could not be checked: "+reason(err)) }

	path, known := expand(item.Path, home)
	target, targetKnown := expand(item.Target, home)
	if !known || !targetKnown {
		add(manifest.CouldNotTell, "could not be checked: HOME does not say where the home directory is")
		return found
	}
	held, err := localpath.HoldName(ctx, path)
	if err == nil {
		defer held.Close()
	}
	if errors.Is(err, localpath.ErrMissing) && item.Absent {
		return nil
	}
	if err == nil && item.Absent {
		add(manifest.Present, "is there but should not be")
		return found
	}
	if err == nil && held.Kind() == localpath.KindLink {
		if item.NotALink {
			add(manifest.IsLink, "is a link")
			return found
		}
		if item.Target != "" {
			actual, targetErr := held.Target()
			if targetErr != nil {
				cannotTell(targetErr)
				return found
			}
			if actual != target {
				add(manifest.WrongTarget, "does not hold the expected target")
				return found
			}
		}
		err = held.Follow(ctx)
	} else if err == nil && item.Type == manifest.Link {
		add(manifest.WrongType, "is not a link")
		return found
	}
	if errors.Is(err, localpath.ErrMissing) {
		add(manifest.Missing, "is missing")
		return found
	}
	if err != nil {
		cannotTell(err)
		return found
	}

	switch {
	case item.Type == manifest.File && held.Kind() != localpath.KindFile:
		add(manifest.WrongType, "is not a file")
		return found
	case item.Type == manifest.Directory && held.Kind() != localpath.KindDirectory:
		add(manifest.WrongType, "is not a directory")
		return found
	}
	if item.Executable {
		if executable, askErr := held.Executable(); askErr != nil {
			cannotTell(askErr)
		} else if !executable {
			add(manifest.NotExecutable, "is not executable")
		}
	}
	if item.Mode != "" {
		if mode := fmt.Sprintf("%04o", held.Mode()); mode != item.Mode {
			add(manifest.WrongMode, "has mode "+mode+", not "+item.Mode)
		}
	}
	if item.NotEmpty {
		if empty, askErr := held.Empty(); askErr != nil {
			cannotTell(askErr)
		} else if empty {
			add(manifest.Empty, "is empty")
		}
	}
	return found
}

// expand puts home in place of ~, and reports whether it could.
func expand(path, home string) (string, bool) {
	rest, fromHome := strings.CutPrefix(path, "~/")
	if !fromHome {
		return path, true
	}
	// A link's text is compared with the result, so a slash at the end of home
	// must not double the one that follows.
	return strings.TrimRight(home, "/") + "/" + rest, strings.HasPrefix(home, "/")
}

// reason passes on only the sentences localpath is known to fix.
func reason(err error) string {
	var known localpath.CannotTellError
	if errors.As(err, &known) {
		return known.Error()
	}
	return localpath.ErrUnexpected.Error()
}
