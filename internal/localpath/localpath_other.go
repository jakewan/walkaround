//go:build !linux

package localpath

import "context"

// Held is something found at a path. Nothing can be held on this system yet, so
// none is ever made.
type Held struct{}

func hold(context.Context, string) (*Held, error) { return nil, ErrUnsupported }

func holdName(context.Context, string, string) (*Held, error) { return nil, ErrUnsupported }

// WorkingDirectory is the directory the program was started in.
func WorkingDirectory() (string, error) { return "", ErrUnsupported }

// Close lets go of it.
func (h *Held) Close() {}

// Kind says what it is.
func (h *Held) Kind() Kind { return KindOther }

// Target is the text a link holds.
func (h *Held) Target() (string, error) { return "", ErrUnsupported }

// Follow holds what a link leads to in place of the link.
func (h *Held) Follow(context.Context) error { return ErrUnsupported }

// Mode is its permissions, with the set-user, set-group and sticky bits.
func (h *Held) Mode() uint32 { return 0 }

// Executable reports whether this user may run it.
func (h *Held) Executable() (bool, error) { return false, ErrUnsupported }

// Empty reports whether a directory has nothing in it.
func (h *Held) Empty() (bool, error) { return false, ErrUnsupported }

// Leaving counts the links in a directory's tree that lead out of the folder it
// was held within.
func (h *Held) Leaving(context.Context, func(int)) (int, error) { return 0, ErrUnsupported }

// Read returns a file's contents, refusing one larger than limit bytes.
func (h *Held) Read(int64) ([]byte, error) { return nil, ErrUnsupported }
