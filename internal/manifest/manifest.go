// Package manifest reads the file that says what to check. A manifest is used
// whole or refused whole.
package manifest

import (
	"fmt"
	"slices"
)

// Manifest is everything checked on one machine.
type Manifest struct {
	Checks []Check
}

// Check is one named check.
type Check struct {
	Name  string
	Group string
	// When is nil for a check that always runs.
	When  *Condition
	Items []Item
}

// Condition is what must be so for a check to be run: that a path exists or,
// with a target, that it is a link holding that one.
type Condition struct {
	Path string
	// Label is shown in place of the path, where there is one.
	Label string
	// Target is the path the link must hold. It is never shown.
	Target string
}

// Item is one path to look at.
type Item struct {
	Path string
	// Label is shown in place of the path, where there is one.
	Label string
	// Absent asks that nothing has this name, and goes with no other question.
	Absent   bool
	Type     Type
	NotALink bool
	// Target is the path a link must hold. It is never shown.
	Target     string
	Executable bool
	// Mode is four octal digits, or empty where any will do.
	Mode     string
	NotEmpty bool
	// LinksStayIn is Path or a folder above it. It is never shown.
	LinksStayIn string
	// Outcomes has an entry for every code this item can be found to have.
	Outcomes map[Code]Outcome
}

// Type is what a path is meant to be.
type Type string

// The types a path can be asked to be. AnyType asks only that it exists.
const (
	AnyType   Type = ""
	File      Type = "file"
	Directory Type = "directory"
	Link      Type = "link"
)

// Code names one way a path can need attention.
type Code string

// The codes a path can be found to have.
const (
	Missing       Code = "missing"
	Present       Code = "present"
	WrongType     Code = "wrong-type"
	IsLink        Code = "is-link"
	WrongTarget   Code = "wrong-target"
	NotExecutable Code = "not-executable"
	WrongMode     Code = "wrong-mode"
	Empty         Code = "empty"
	LinkLeaves    Code = "link-leaves"
	CouldNotTell  Code = "could-not-tell"
)

var codes = []Code{Missing, Present, WrongType, IsLink, WrongTarget, NotExecutable, WrongMode, Empty, LinkLeaves, CouldNotTell}

// codes are those this item can be found to have.
func (i Item) codes() []Code {
	return slices.DeleteFunc(slices.Clone(codes), func(code Code) bool {
		switch code {
		case Missing:
			return i.Absent
		case Present:
			return !i.Absent
		case WrongType:
			return i.Type == AnyType
		case IsLink:
			return !i.NotALink
		case WrongTarget:
			return i.Target == ""
		case NotExecutable:
			return !i.Executable
		case WrongMode:
			return i.Mode == ""
		case Empty:
			return !i.NotEmpty
		case LinkLeaves:
			return i.LinksStayIn == ""
		}
		return false
	})
}

// Outcome is what a finding means and what to do about it.
type Outcome struct {
	Severity Severity
	Remedy   string
}

// Severity is how much a finding matters. Only Fail makes a run fail.
type Severity string

// The severities, from the most severe.
const (
	Fail Severity = "fail"
	Warn Severity = "warn"
	Info Severity = "info"
)

var severities = []Severity{Fail, Warn, Info}

// Compare orders severities from the most severe. The empty one comes last.
func (s Severity) Compare(other Severity) int { return s.rank() - other.rank() }

func (s Severity) rank() int {
	if at := slices.Index(severities, s); at >= 0 {
		return at
	}
	return len(severities)
}

// Error is why a manifest was refused. It never repeats what the manifest
// holds, because the tool can be pointed at any file.
type Error struct {
	// Line is zero where no line is known.
	Line    int
	Problem string
}

func (e *Error) Error() string {
	if e.Line == 0 {
		return e.Problem
	}
	return fmt.Sprintf("line %d: %s", e.Line, e.Problem)
}
