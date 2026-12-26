package check

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jakewan/walkaround/internal/manifest"
)

func item(path string, severity manifest.Severity) manifest.Item {
	return manifest.Item{Path: path, Outcomes: map[manifest.Code]manifest.Outcome{
		manifest.Missing:      {Severity: severity, Remedy: "Get it."},
		manifest.CouldNotTell: {Severity: severity, Remedy: "Look."},
	}}
}

// One check that hangs or crashes must not take the others with it.
func TestRunAnswersForEveryCheck(t *testing.T) {
	checks := []manifest.Check{
		{Name: "hangs", Items: []manifest.Item{item("/fine", manifest.Info), item("/hang", manifest.Warn)}},
		{Name: "crashes", Items: []manifest.Item{item("/crash", manifest.Fail)}},
		{Name: "passes", Items: []manifest.Item{item("/fine", manifest.Fail)}},
	}
	release := make(chan struct{})
	defer close(release)
	look := func(_ context.Context, i manifest.Item, tell func([]Finding)) {
		switch i.Path {
		case "/hang":
			<-release
		case "/crash":
			panic("hunter2")
		}
	}

	start := time.Now()
	results := runEach(t.Context(), checks, 50*time.Millisecond, asker{look: look})
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("took %v", took)
	}
	want := []struct {
		state    State
		severity manifest.Severity
		says     string
	}{
		{CouldNotTell, manifest.Warn, "in time"},
		{CouldNotTell, manifest.Fail, "crashed"},
		{OK, "", ""},
	}
	for i, w := range want {
		r := results[i]
		if r.Name != checks[i].Name || r.State != w.state || r.Severity != w.severity {
			t.Errorf("%s: %+v, want %+v", checks[i].Name, r, w)
		}
		if w.says == "" {
			continue
		}
		if len(r.Findings) != 1 || !strings.Contains(r.Findings[0].Says, w.says) || strings.Contains(r.Findings[0].Says, "hunter2") {
			t.Errorf("%s: findings %+v, want one that mentions %q", r.Name, r.Findings, w.says)
		}
	}
}

// What was found before a check stopped is still true, and can matter more than
// having stopped.
func TestRunKeepsWhatItFoundBeforeStopping(t *testing.T) {
	for _, path := range []string{"/hang", "/crash", "/slow"} {
		t.Run(path, func(t *testing.T) {
			first, second := item("/gone", manifest.Fail), item(path, manifest.Warn)
			first.Outcomes[manifest.CouldNotTell] = manifest.Outcome{Severity: manifest.Warn, Remedy: "Look."}
			release := make(chan struct{})
			defer close(release)
			look := func(ctx context.Context, i manifest.Item, tell func([]Finding)) {
				switch i.Path {
				case "/hang":
					<-release
				case "/crash":
					panic("hunter2")
				case "/slow":
					// As a real lookup does, it stops when told to.
					<-ctx.Done()
					tell([]Finding{{Code: manifest.CouldNotTell, Subject: i.Path, Outcome: i.Outcomes[manifest.CouldNotTell]}})
					return
				}
				tell([]Finding{{Code: manifest.Missing, Subject: i.Path, Outcome: i.Outcomes[manifest.Missing]}})
			}
			results := runEach(t.Context(), []manifest.Check{{Name: "one", Items: []manifest.Item{first, second}}}, 50*time.Millisecond, asker{look: look})
			r := results[0]
			if !Failed(results) || r.State != Problem || len(r.Findings) != 2 ||
				r.Findings[0].Subject != "/gone" || r.Findings[1].Code != manifest.CouldNotTell || r.Findings[1].Subject != "" {
				t.Errorf("got %+v, want the missing path, then that the check stopped", r)
			}
		})
	}
}

// An item can be stuck having already found something worse than not finishing.
func TestRunKeepsWhatAnItemFoundSoFar(t *testing.T) {
	for _, path := range []string{"/hang", "/crash"} {
		t.Run(path, func(t *testing.T) {
			first, second := item("/gone", manifest.Info), item(path, manifest.Warn)
			release := make(chan struct{})
			defer close(release)
			look := func(_ context.Context, i manifest.Item, tell func([]Finding)) {
				if i.Path == "/gone" {
					tell([]Finding{{Code: manifest.Missing, Outcome: i.Outcomes[manifest.Missing]}})
					return
				}
				for _, says := range []string{"1", "2"} {
					tell([]Finding{{Code: manifest.LinkLeaves, Says: says, Outcome: manifest.Outcome{Severity: manifest.Fail}}})
				}
				if path == "/crash" {
					panic("hunter2")
				}
				<-release
			}
			results := runEach(t.Context(), []manifest.Check{{Name: "one", Items: []manifest.Item{first, second}}}, 50*time.Millisecond, asker{look: look})
			f := results[0].Findings
			if !Failed(results) || len(f) != 3 || f[0].Code != manifest.Missing || f[1].Says != "2" || f[2].Code != manifest.CouldNotTell {
				t.Errorf("got %+v, want the missing path, the latest count, then that the check stopped", results[0])
			}
		})
	}
}

// Time can run out while a finding is being replaced by the next. Whatever had
// been told by then is kept, however the two fall together.
func TestRunNeverLosesWhatItWasTold(t *testing.T) {
	for range 300 {
		told := make(chan int, 1)
		look := func(ctx context.Context, _ manifest.Item, tell func([]Finding)) {
			last := 0
			for n := 1; ctx.Err() == nil; n++ {
				tell([]Finding{{Code: manifest.LinkLeaves, Says: strconv.Itoa(n)}})
				if ctx.Err() == nil {
					last = n
				}
			}
			told <- last
		}
		r := runEach(t.Context(), []manifest.Check{{Name: "one", Items: []manifest.Item{item("/a", manifest.Warn)}}}, time.Millisecond, asker{look: look})[0]
		last, kept := <-told, 0
		if len(r.Findings) == 2 {
			var err error
			if kept, err = strconv.Atoi(r.Findings[0].Says); err != nil {
				t.Fatal(err)
			}
		}
		if kept < last {
			t.Fatalf("kept finding %d, but had been told %d in time", kept, last)
		}
	}
}

// Being told to stop is not something wrong with the item, but what could not be
// told before that is.
func TestRunTellsStoppingFromNotBeingAbleToTell(t *testing.T) {
	for range 50 {
		ctx, stop := context.WithCancel(t.Context())
		look := func(ctx context.Context, i manifest.Item, tell func([]Finding)) {
			all := []Finding{{Code: manifest.CouldNotTell, Subject: i.Path, Says: "real"}}
			tell(all)
			// Stopping it here, not by a time limit, fixes the order.
			stop()
			<-ctx.Done()
			all = append(all, Finding{Code: manifest.CouldNotTell, Subject: i.Path, Says: "stopped"})
			tell(all)
		}
		r := runEach(ctx, []manifest.Check{{Name: "one", Items: []manifest.Item{item("/a", manifest.Warn)}}}, limit, asker{look: look})[0]
		if len(r.Findings) != 2 || r.Findings[0].Says != "real" || r.Findings[1].Subject != "" {
			t.Fatalf("got %+v, want what could not be told, then that the check stopped", r.Findings)
		}
	}
}

// A condition that has no answer must not switch its check off, nor let it pass.
func TestRunAnswersForAConditionItCannotSettle(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	ask := asker{
		look: func(context.Context, manifest.Item, func([]Finding)) {},
		holds: func(_ context.Context, when manifest.Condition) (bool, error) {
			switch when.Path {
			case "/hang":
				<-release
			case "/crash":
				panic("hunter2")
			case "/odd":
				return false, errors.New("hunter2")
			}
			return when.Path == "/met", nil
		},
	}
	for path, want := range map[string]State{"/hang": CouldNotTell, "/crash": CouldNotTell, "/odd": CouldNotTell, "/met": OK, "/unmet": NotRun} {
		c := manifest.Check{Name: "one", When: &manifest.Condition{Path: path}, Items: []manifest.Item{item("/a", manifest.Info), item("/b", manifest.Fail)}}
		r := runEach(t.Context(), []manifest.Check{c}, 50*time.Millisecond, ask)[0]
		wantSeverity := manifest.Severity("")
		if want == CouldNotTell {
			wantSeverity = manifest.Fail
		}
		if r.State != want || r.Severity != wantSeverity {
			t.Errorf("%s: %+v, want %s", path, r, want)
		}
		for _, f := range r.Findings {
			if strings.Contains(f.Says, "hunter2") {
				t.Errorf("%s: it was shown what went wrong inside: %q", path, f.Says)
			}
		}
	}
}

func TestRunHandlesMoreChecksThanItRunsAtOnce(t *testing.T) {
	checks := make([]manifest.Check, 3*atOnce)
	for i := range checks {
		checks[i] = manifest.Check{Name: strings.Repeat("x", i+1), Items: []manifest.Item{item("/fine", manifest.Fail)}}
	}
	for i, r := range runEach(t.Context(), checks, limit, asker{look: func(context.Context, manifest.Item, func([]Finding)) {}}) {
		if r.Name != checks[i].Name || r.State != OK {
			t.Errorf("result %d is %+v", i, r)
		}
	}
}

func TestResultPutsAProblemAboveNotKnowing(t *testing.T) {
	r := result(manifest.Check{Name: "both"}, progress{findings: []Finding{
		{Code: manifest.CouldNotTell, Outcome: manifest.Outcome{Severity: manifest.Fail}},
		{Code: manifest.Missing, Outcome: manifest.Outcome{Severity: manifest.Info}},
	}})
	if r.State != Problem || r.Severity != manifest.Fail {
		t.Errorf("got %+v", r)
	}
}

func TestLookWithoutAHome(t *testing.T) {
	for _, home := range []string{"", "relative"} {
		i := item("~/a", manifest.Warn)
		found := lookOnce(t, i, home)
		if len(found) != 1 || found[0].Code != manifest.CouldNotTell || found[0].Subject != "~/a" {
			t.Errorf("home %q: %+v", home, found)
		}
	}
}

// lookOnce returns the last that look tells.
func lookOnce(t *testing.T, i manifest.Item, home string) []Finding {
	t.Helper()
	var last []Finding
	look(t.Context(), i, home, func(found []Finding) { last = found })
	return last
}
