// Package localpath finds and reads files without leaving this machine. It is
// the only package here that may touch a file.
//
// Looking up a name can already reach a network share or set off an automatic
// mount, so a path is walked one part at a time and never past a filesystem
// that is not known to be local. What has been checked is held from then on: a
// name looked up a second time could lead somewhere else.
package localpath

import (
	"context"
	"errors"
)

// ErrMissing reports that nothing is at a path, or that a link on the way to it
// leads nowhere.
var ErrMissing = errors.New("nothing is there")

// ErrLeaves reports that a path leads out of the folder it must stay in.
var ErrLeaves = errors.New("it leads outside the folder it must stay in")

// CannotTellError is why a question about a path has no answer. Each one is a
// fixed sentence, safe to print: a system's own message can carry a path.
type CannotTellError string

func (e CannotTellError) Error() string { return string(e) }

// The reasons a path can go unanswered.
const (
	ErrNotLocal    CannotTellError = "it is not on a filesystem known to be local"
	ErrDenied      CannotTellError = "permission was denied"
	ErrLinks       CannotTellError = "too many links lead to it"
	ErrNotOrdinary CannotTellError = "it is not an ordinary file"
	ErrTooLarge    CannotTellError = "it is too large to read"
	ErrUnsupported CannotTellError = "this system has no way to look it up safely"
	ErrUnexpected  CannotTellError = "looking it up failed"
)

// Kind is what a held path is.
type Kind int

// The kinds told apart. Only HoldName finds a link, because Hold follows them.
const (
	KindOther Kind = iota
	KindFile
	KindDirectory
	KindLink
)

// Hold finds what is at path, following links, and holds it. The path must be
// absolute. The caller closes what it gets.
//
// The error is ErrMissing, a CannotTellError, or the context's own.
func Hold(ctx context.Context, path string) (*Held, error) {
	return hold(ctx, path)
}

// HoldName is Hold for the name itself: where the last part of path is a link,
// it holds that link, which Follow can then follow without looking it up again.
//
// Where within is not empty, the error is ErrLeaves if anything past that folder
// leads out of it, now or in Follow. A link may go out and come back only by the
// way that was taken to the folder; nothing else outside it is looked up. within
// is path itself or a folder above it, written the same way.
func HoldName(ctx context.Context, path, within string) (*Held, error) {
	return holdName(ctx, path, within)
}
