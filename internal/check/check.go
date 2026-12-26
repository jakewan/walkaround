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

// The states of a check. One that could not be answered, or that was not run, is
// never OK.
const (
	OK           State = "ok"
	Problem      State = "problem"
	CouldNotTell State = "could-not-tell"
	// NotRun is for a check whose condition is not met. It has no severity and no
	// findings.
	NotRun State = "not-run"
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
	return runEach(ctx, checks, limit, asker{
		look: func(ctx context.Context, item manifest.Item, soFar func([]Finding)) []Finding {
			return look(ctx, item, home, soFar)
		},
		holds: func(ctx context.Context, when manifest.Condition) (bool, error) {
			return holds(ctx, when, home)
		},
	})
}

// asker is how a check's questions are put to the machine.
type asker struct {
	look  looker
	holds func(ctx context.Context, when manifest.Condition) (bool, error)
}

type looker func(ctx context.Context, item manifest.Item, soFar func([]Finding)) []Finding

func runEach(ctx context.Context, checks []manifest.Check, limit time.Duration, ask asker) []Result {
	results := make([]Result, len(checks))
	slots := make(chan struct{}, atOnce)
	done := make(chan struct{})
	for i, c := range checks {
		go func() {
			slots <- struct{}{}
			results[i] = result(c, runOne(ctx, c, limit, ask))
			<-slots
			done <- struct{}{}
		}()
	}
	for range checks {
		<-done
	}
	return results
}

// progress is all that a check has found by some point.
type progress struct {
	findings []Finding
	// notRun is for a check whose condition is not met.
	notRun bool
	done   bool
}

// runOne answers in time even when the check does not. What it leaves behind
// is stuck in the system, and nothing can be done for it but to stop waiting.
func runOne(ctx context.Context, c manifest.Check, limit time.Duration, ask asker) progress {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// It always holds the latest, except for the moment it takes to replace it.
	// So taking from it waits for that, and never finds nothing there.
	latest := make(chan progress, 1)
	latest <- progress{}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		work(ctx, c, ask, func(p progress) {
			<-latest
			latest <- p
		})
	}()

	select {
	case <-stopped:
	case <-ctx.Done():
	}
	last := <-latest
	// Put back, or a check that is only slow would wait here for good, holding
	// files open.
	latest <- last
	if !last.done {
		last.findings = slices.Concat(last.findings, []Finding{unfinished(c, "The check did not finish in time.")})
	}
	return last
}

// work looks at each item in turn, where the check's condition is met. It sends
// all it has found each time that changes, until it is told to stop. From then on
// not being able to tell can be only that, which says nothing about the item.
func work(ctx context.Context, c manifest.Check, ask asker, send func(progress)) {
	// before is what earlier items found, and now adds the one being looked at.
	// Each send has a slice of its own, since the last can still be being read.
	var before, now []Finding
	defer func() {
		// What it crashed on can hold anything, so none of it is shown.
		if recover() != nil {
			send(progress{findings: slices.Concat(now, []Finding{unfinished(c, "The check crashed.")}), done: true})
		}
	}()
	soFar := func(more []Finding) {
		if ctx.Err() == nil {
			now = slices.Concat(before, more)
			send(progress{findings: now})
		}
	}
	if c.When != nil {
		met, err := ask.holds(ctx, *c.When)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			finding := unfinished(c, "decides whether this check runs, and could not be checked: "+reason(err))
			finding.Subject = shown(c.When.Path, c.When.Label)
			send(progress{findings: []Finding{finding}, done: true})
			return
		}
		if !met {
			send(progress{notRun: true, done: true})
			return
		}
	}
	for _, item := range c.Items {
		findings := ask.look(ctx, item, soFar)
		if ctx.Err() != nil {
			return
		}
		now = slices.Concat(before, findings)
		send(progress{findings: now})
		before = now
	}
	send(progress{findings: now, done: true})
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

func result(c manifest.Check, end progress) Result {
	r := Result{Name: c.Name, Group: c.Group, State: OK, Findings: end.findings}
	if end.notRun {
		r.State = NotRun
	}
	for _, finding := range end.findings {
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

// look returns everything wrong with one path. What it has found by a point it
// may not get past goes to soFar, each time replacing the last.
func look(ctx context.Context, item manifest.Item, home string, soFar func([]Finding)) []Finding {
	held, ended := reach(ctx, item, home)
	if held == nil {
		return ended
	}
	defer held.Close()
	return examine(ctx, item, held, soFar)
}

// reach holds what is at an item's path, if it is the kind of thing asked for.
// Otherwise nothing is held, and the findings are all there is to say: none for
// a path that is rightly absent.
func reach(ctx context.Context, item manifest.Item, home string) (*localpath.Held, []Finding) {
	end := func(code manifest.Code, says string) (*localpath.Held, []Finding) {
		return nil, []Finding{found(item, code, says)}
	}
	path, pathErr := expand(item.Path, home)
	within, withinErr := expand(item.LinksStayIn, home)
	if err := errors.Join(pathErr, withinErr); err != nil {
		return nil, []Finding{notTold(item, err)}
	}
	held, err := localpath.HoldName(ctx, path, within)
	if err != nil {
		if item.Absent && errors.Is(err, localpath.ErrMissing) {
			return nil, nil
		}
		return nil, []Finding{unreached(item, err)}
	}
	keep := false
	defer func() {
		if !keep {
			held.Close()
		}
	}()

	isLink := held.Kind() == localpath.KindLink
	switch {
	case item.Absent:
		return end(manifest.Present, "is there but should not be")
	case isLink && item.NotALink:
		return end(manifest.IsLink, "is a link")
	case !isLink && item.Type == manifest.Link:
		return end(manifest.WrongType, "is not a link")
	}
	if item.Target != "" {
		matches, matchErr := holdsTarget(held, item.Target, home)
		if matchErr != nil {
			return nil, []Finding{notTold(item, matchErr)}
		}
		if !matches {
			return end(manifest.WrongTarget, "does not hold the expected target")
		}
	}
	if isLink {
		if err = held.Follow(ctx); err != nil {
			return nil, []Finding{unreached(item, err)}
		}
	}
	switch {
	case item.Type == manifest.File && held.Kind() != localpath.KindFile:
		return end(manifest.WrongType, "is not a file")
	case item.Type == manifest.Directory && held.Kind() != localpath.KindDirectory:
		return end(manifest.WrongType, "is not a directory")
	}
	keep = true
	return held, nil
}

// examine answers every question asked of what was reached, each on its own, so
// that a mild finding never hides a severe one. Each answer goes to soFar at
// once, because the next question may never be answered.
func examine(ctx context.Context, item manifest.Item, held *localpath.Held, soFar func([]Finding)) []Finding {
	var all []Finding
	add := func(f Finding) {
		all = append(all, f)
		soFar(all)
	}
	if item.Executable {
		if executable, err := held.Executable(); err != nil {
			add(notTold(item, err))
		} else if !executable {
			add(found(item, manifest.NotExecutable, "is not executable"))
		}
	}
	if item.Mode != "" {
		if mode := fmt.Sprintf("%04o", held.Mode()); mode != item.Mode {
			add(found(item, manifest.WrongMode, "has mode "+mode+", not "+item.Mode))
		}
	}
	if item.NotEmpty {
		if empty, err := held.Empty(); err != nil {
			add(notTold(item, err))
		} else if empty {
			add(found(item, manifest.Empty, "is empty"))
		}
	}
	if item.LinksStayIn != "" {
		count, err := held.Leaving(ctx, func(count int) {
			soFar(slices.Concat(all, []Finding{found(item, manifest.LinkLeaves, leaves(count, true))}))
		})
		if count > 0 {
			add(found(item, manifest.LinkLeaves, leaves(count, err != nil)))
		}
		if err != nil {
			add(found(item, manifest.CouldNotTell, "could not be checked in full: "+reason(err)))
		}
	}
	return all
}

func found(item manifest.Item, code manifest.Code, says string) Finding {
	return Finding{Code: code, Subject: shown(item.Path, item.Label), Says: says, Outcome: item.Outcomes[code]}
}

func notTold(item manifest.Item, err error) Finding {
	return found(item, manifest.CouldNotTell, "could not be checked: "+reason(err))
}

// unreached says why nothing could be held at an item's path.
func unreached(item manifest.Item, err error) Finding {
	switch {
	case errors.Is(err, localpath.ErrMissing):
		return found(item, manifest.Missing, "is missing")
	case errors.Is(err, localpath.ErrLeaves):
		return found(item, manifest.LinkLeaves, leaves(1, false))
	}
	return notTold(item, err)
}

// leaves says how many links leave. more is for when there can be others.
func leaves(count int, more bool) string {
	atLeast := ""
	if more {
		atLeast = "at least "
	}
	if count == 1 {
		return "has " + atLeast + "1 link that leads outside the folder it must stay in"
	}
	return fmt.Sprintf("has %s%d links that lead outside the folder they must stay in", atLeast, count)
}

// holdsTarget compares a link's own text with a target. It is asked only once
// there is a link, so that not knowing home hides nothing that is plain without
// it.
func holdsTarget(link *localpath.Held, target, home string) (bool, error) {
	want, err := expand(target, home)
	if err != nil {
		return false, err
	}
	actual, err := link.Target()
	return err == nil && actual == want, err
}

// holds reports whether a condition is met. A target is compared as text and
// never followed, so where the link leads does not matter.
func holds(ctx context.Context, when manifest.Condition, home string) (bool, error) {
	path, err := expand(when.Path, home)
	if err != nil {
		return false, err
	}
	held, err := localpath.HoldName(ctx, path, "")
	if errors.Is(err, localpath.ErrMissing) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer held.Close()
	isLink := held.Kind() == localpath.KindLink
	if when.Target != "" {
		if !isLink {
			return false, nil
		}
		return holdsTarget(held, when.Target, home)
	}
	if isLink {
		err = held.Follow(ctx)
	}
	if errors.Is(err, localpath.ErrMissing) {
		return false, nil
	}
	return err == nil, err
}

// shown is how a path is written in the output.
func shown(path, label string) string {
	if label != "" {
		return label
	}
	return path
}

// errNoHome is a sentence reason may pass on.
const errNoHome localpath.CannotTellError = "HOME does not say where the home directory is"

// expand puts home in place of ~.
func expand(path, home string) (string, error) {
	rest, fromHome := strings.CutPrefix(path, "~/")
	if !fromHome {
		return path, nil
	}
	if !strings.HasPrefix(home, "/") {
		return "", errNoHome
	}
	// A link's text is compared with the result, so a slash at the end of home
	// must not double the one that follows.
	return strings.TrimRight(home, "/") + "/" + rest, nil
}

// reason passes on only a sentence fixed in the source.
func reason(err error) string {
	var known localpath.CannotTellError
	if errors.As(err, &known) {
		return known.Error()
	}
	return localpath.ErrUnexpected.Error()
}
