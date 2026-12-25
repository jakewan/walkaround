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
	Items []Item
}

// Item is one path to look at.
type Item struct {
	Path string
	// Label is shown in place of the path, where there is one.
	Label      string
	Type       Type
	Executable bool
	NotEmpty   bool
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
)

// Code names one way a path can need attention.
type Code string

// The codes a path can be found to have.
const (
	Missing       Code = "missing"
	WrongType     Code = "wrong-type"
	NotExecutable Code = "not-executable"
	Empty         Code = "empty"
	CouldNotTell  Code = "could-not-tell"
)

var codes = []Code{Missing, WrongType, NotExecutable, Empty, CouldNotTell}

// codes are those this item can be found to have.
func (i Item) codes() []Code {
	return slices.DeleteFunc(slices.Clone(codes), func(code Code) bool {
		switch code {
		case WrongType:
			return i.Type == AnyType
		case NotExecutable:
			return !i.Executable
		case Empty:
			return !i.NotEmpty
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
