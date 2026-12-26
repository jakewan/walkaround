package report

import (
	"strings"
	"testing"

	"github.com/jakewan/walkaround/internal/check"
	"github.com/jakewan/walkaround/internal/manifest"
)

func finding(subject, says string, severity manifest.Severity, remedy string) check.Finding {
	return check.Finding{Subject: subject, Says: says, Outcome: manifest.Outcome{Severity: severity, Remedy: remedy}}
}

func TestText(t *testing.T) {
	results := []check.Result{
		{Name: "fine", State: check.OK},
		{Name: "minor", State: check.Problem, Severity: manifest.Info, Findings: []check.Finding{
			finding("~/x", "is missing", manifest.Info, "Get x."),
		}},
		{Name: "plugins", State: check.Problem, Severity: manifest.Fail, Findings: []check.Finding{
			finding("~/a", "is missing", manifest.Fail, "Clone it."),
			finding("~/b", "is missing", manifest.Warn, "Clone it."),
			finding("~/c", "is empty", manifest.Fail, "Fill it."),
		}},
		{Name: "stuck", State: check.CouldNotTell, Severity: manifest.Fail, Findings: []check.Finding{
			finding("", "The check crashed.", manifest.Fail, "Look."),
		}},
	}
	const want = `FAIL  plugins
      ~/a is missing
      ~/b is missing (warn)
      → Clone it.
      ~/c is empty
      → Fill it.

FAIL  stuck
      The check crashed.
      → Look.

INFO  minor
      ~/x is missing
      → Get x.

3 of 4 checks need attention. 1 passed.
`
	var out strings.Builder
	if err := Text(&out, results, false); err != nil {
		t.Fatal(err)
	}
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestSummary(t *testing.T) {
	tests := []struct {
		total, passed, notRun int
		want                  string
	}{
		{1, 1, 0, "The check passed."},
		{2, 2, 0, "All 2 checks passed."},
		{1, 0, 0, "1 of 1 check needs attention."},
		{5, 4, 0, "1 of 5 checks needs attention. 4 passed."},
		{5, 0, 0, "5 of 5 checks need attention."},
		{5, 4, 1, "4 of 5 checks passed. 1 was not run."},
		{5, 3, 2, "3 of 5 checks passed. 2 were not run."},
		{5, 3, 1, "1 of 5 checks needs attention. 3 passed. 1 was not run."},
		{3, 0, 1, "2 of 3 checks need attention. 1 was not run."},
		{1, 0, 1, "The check was not run, because its condition is not met."},
		{3, 0, 3, "None of the 3 checks were run, because their conditions are not met."},
	}
	for _, tt := range tests {
		if got := summary(tt.total, tt.passed, tt.notRun); got != tt.want {
			t.Errorf("got %q, want %q", got, tt.want)
		}
	}
}
