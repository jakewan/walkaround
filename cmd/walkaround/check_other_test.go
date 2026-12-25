//go:build !linux

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The manifest is one that would pass, so a lookup that wrongly succeeds shows
// a healthy machine rather than some other failure that looks like a refusal.
func TestCheckRefusesWhereItCannotLookSafely(t *testing.T) {
	dir := t.TempDir()
	const content = `
checks:
  - name: here
    kind: path
    items:
      - path: ~/manifest.yml
    severity: fail
    remedy: Restore it.
`
	named := filepath.Join(dir, "manifest.yml")
	byDefault := filepath.Join(dir, ".config", "walkaround", "manifest.yml")
	if err := os.MkdirAll(filepath.Dir(byDefault), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{named, byDefault} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)

	const (
		why            = " could not be read: this system has no way to look it up safely\n"
		refusedDefault = "walkaround: the default manifest" + why
		refusedNamed   = "walkaround: the manifest" + why
	)
	tests := []struct {
		name       string
		args       []string
		wantStderr string
	}{
		{name: "the default manifest", args: []string{"check"}, wantStderr: refusedDefault},
		{name: "as JSON", args: []string{"check", "--json"}, wantStderr: refusedDefault},
		{name: "a relative path", args: []string{"check", "--manifest", "manifest.yml"}, wantStderr: refusedNamed},
		{name: "an absolute path", args: []string{"check", "--manifest", named}, wantStderr: refusedNamed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(t.Context(), tt.args, environment{home: dir}, nil, &stdout, &stderr); code != exitUsage {
				t.Errorf("exit status %d, want %d", code, exitUsage)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout %q, want nothing", stdout.String())
			}
			if stderr.String() != tt.wantStderr {
				t.Errorf("stderr %q, want %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}
