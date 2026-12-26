// Package report writes results for a person or a program to read.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/jakewan/walkaround/internal/check"
	"github.com/jakewan/walkaround/internal/manifest"
)

// jsonVersion changes when a program reading the JSON would have to.
const jsonVersion = 2

const indent = "      "

// Text writes what needs attention, the most severe first, then one line
// counting the rest. With all, it names every check.
func Text(w io.Writer, results []check.Result, all bool) error {
	var out strings.Builder
	var passed, notRun []string
	for _, r := range bySeverity(results) {
		switch r.State {
		case check.OK:
			passed = append(passed, fmt.Sprintf("%-6s%s\n", "OK", r.Name))
		case check.NotRun:
			notRun = append(notRun, fmt.Sprintf("%-6s%s (not run)\n", "-", r.Name))
		default:
			writeResult(&out, r)
		}
	}
	if quiet := slices.Concat(passed, notRun); all && len(quiet) > 0 {
		out.WriteString(strings.Join(quiet, "") + "\n")
	}
	out.WriteString(summary(len(results), len(passed), len(notRun)) + "\n")
	_, err := io.WriteString(w, out.String())
	return err
}

func writeResult(out *strings.Builder, r check.Result) {
	fmt.Fprintf(out, "%-6s%s\n", strings.ToUpper(string(r.Severity)), r.Name)
	for i, finding := range r.Findings {
		line := strings.TrimSpace(finding.Subject + " " + finding.Says)
		if finding.Severity != r.Severity {
			line += " (" + string(finding.Severity) + ")"
		}
		out.WriteString(indent + line + "\n")
		// Neighbors that share a remedy show it once.
		if i+1 == len(r.Findings) || r.Findings[i+1].Remedy != finding.Remedy {
			out.WriteString(indent + "→ " + finding.Remedy + "\n")
		}
	}
	out.WriteString("\n")
}

func summary(total, passed, notRun int) string {
	switch {
	case total == 1 && passed == 1:
		return "The check passed."
	case total == 1 && notRun == 1:
		return "The check was not run, because its condition is not met."
	case passed == total:
		return fmt.Sprintf("All %d checks passed.", total)
	case notRun == total:
		return fmt.Sprintf("None of the %d checks were run, because their conditions are not met.", total)
	}
	checks := plural(total, "check", "checks")
	line := ""
	if problems := total - passed - notRun; problems > 0 {
		line = fmt.Sprintf("%d of %d %s %s attention.", problems, total, checks, plural(problems, "needs", "need"))
		if passed > 0 {
			line += fmt.Sprintf(" %d passed.", passed)
		}
	} else {
		line = fmt.Sprintf("%d of %d checks passed.", passed, total)
	}
	if notRun > 0 {
		line += fmt.Sprintf(" %d %s not run.", notRun, plural(notRun, "was", "were"))
	}
	return line
}

func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return many
}

func bySeverity(results []check.Result) []check.Result {
	sorted := slices.Clone(results)
	slices.SortStableFunc(sorted, func(a, b check.Result) int { return a.Severity.Compare(b.Severity) })
	return sorted
}

type jsonReport struct {
	Version int                 `json:"version"`
	Summary map[check.State]int `json:"summary"`
	Checks  []jsonCheck         `json:"checks"`
}

type jsonCheck struct {
	Name     string            `json:"name"`
	Group    string            `json:"group,omitempty"`
	State    check.State       `json:"state"`
	Severity manifest.Severity `json:"severity,omitempty"`
	Findings []jsonFinding     `json:"findings"`
}

type jsonFinding struct {
	Code     manifest.Code     `json:"code"`
	Subject  string            `json:"subject,omitempty"`
	Says     string            `json:"says"`
	Severity manifest.Severity `json:"severity"`
	Remedy   string            `json:"remedy"`
}

// JSON writes every result, the most severe first.
func JSON(w io.Writer, results []check.Result) error {
	report := jsonReport{
		Version: jsonVersion,
		Summary: map[check.State]int{"checks": len(results), check.OK: 0, check.Problem: 0, check.CouldNotTell: 0, check.NotRun: 0},
		Checks:  make([]jsonCheck, 0, len(results)),
	}
	for _, r := range bySeverity(results) {
		report.Summary[r.State]++
		entry := jsonCheck{Name: r.Name, Group: r.Group, State: r.State, Severity: r.Severity, Findings: make([]jsonFinding, 0, len(r.Findings))}
		for _, f := range r.Findings {
			entry.Findings = append(entry.Findings, jsonFinding{Code: f.Code, Subject: f.Subject, Says: f.Says, Severity: f.Severity, Remedy: f.Remedy})
		}
		report.Checks = append(report.Checks, entry)
	}
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(report)
}
