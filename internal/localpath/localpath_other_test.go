//go:build !linux

package localpath

import (
	"errors"
	"testing"
)

// A caller that uses both gets the same answer whichever one refused, so each
// is asked on its own.
func TestEachLookupRefuses(t *testing.T) {
	t.Run("Hold", func(t *testing.T) {
		held, err := Hold(t.Context(), t.TempDir())
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("got error %v, want %v", err, ErrUnsupported)
		}
		if held != nil {
			t.Error("it held something")
		}
	})
	t.Run("HoldName", func(t *testing.T) {
		held, err := HoldName(t.Context(), t.TempDir(), "")
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("got error %v, want %v", err, ErrUnsupported)
		}
		if held != nil {
			t.Error("it held something")
		}
	})
	t.Run("Target", func(t *testing.T) {
		if _, err := new(Held).Target(); !errors.Is(err, ErrUnsupported) {
			t.Errorf("got error %v, want %v", err, ErrUnsupported)
		}
	})
	t.Run("Follow", func(t *testing.T) {
		if err := new(Held).Follow(t.Context()); !errors.Is(err, ErrUnsupported) {
			t.Errorf("got error %v, want %v", err, ErrUnsupported)
		}
	})
	t.Run("Leaving", func(t *testing.T) {
		if _, err := new(Held).Leaving(t.Context(), nil); !errors.Is(err, ErrUnsupported) {
			t.Errorf("got error %v, want %v", err, ErrUnsupported)
		}
	})
	t.Run("WorkingDirectory", func(t *testing.T) {
		dir, err := WorkingDirectory()
		if !errors.Is(err, ErrUnsupported) {
			t.Errorf("got error %v, want %v", err, ErrUnsupported)
		}
		if dir != "" {
			t.Errorf("got %q, want nothing", dir)
		}
	})
}
