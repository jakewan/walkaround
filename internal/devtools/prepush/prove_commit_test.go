// Package prepush holds the tests of the pre-push hook's scripts.
package prepush

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// absent is what git gives as the id of a ref that does not exist: as the new
// id, the push deletes the ref.
const absent = "0000000000000000000000000000000000000000"

func TestProveCommit(t *testing.T) {
	tests := []struct {
		name string
		// arrange changes the repository and returns the id being pushed.
		arrange     func(t *testing.T, r repository) string
		vulnFails   bool
		wantRefusal string
		wantRan     string
	}{
		{
			name:    "the commit checked out",
			arrange: func(_ *testing.T, r repository) string { return r.git("rev-parse", "HEAD") },
			wantRan: "ci vuln",
		},
		{
			name:      "a failing vulnerability scan only warns",
			arrange:   func(_ *testing.T, r repository) string { return r.git("rev-parse", "HEAD") },
			vulnFails: true,
			wantRan:   "ci vuln",
		},
		{
			name:    "deleting a branch",
			arrange: func(*testing.T, repository) string { return absent },
		},
		{
			name: "an annotated tag of the commit checked out",
			arrange: func(_ *testing.T, r repository) string {
				r.git("tag", "-a", "-m", "one", "v1")
				return r.git("rev-parse", "v1")
			},
			wantRan: "ci vuln",
		},
		{
			name: "a tag of a tag",
			arrange: func(_ *testing.T, r repository) string {
				r.git("tag", "-a", "-m", "inner", "inner")
				r.git("tag", "-a", "-m", "outer", "outer", "inner")
				return r.git("rev-parse", "outer")
			},
			wantRefusal: "tag of another tag",
		},
		{
			name: "a commit that is not checked out",
			arrange: func(_ *testing.T, r repository) string {
				first := r.git("rev-parse", "HEAD")
				r.git("commit", "--allow-empty", "-m", "second")
				return first
			},
			wantRefusal: "not the commit checked out here",
		},
		{
			name: "an untracked file",
			arrange: func(t *testing.T, r repository) string {
				write(t, filepath.Join(r.dir, "stray.txt"), "stray", 0o600)
				return r.git("rev-parse", "HEAD")
			},
			wantRefusal: "working tree differs",
		},
		{
			name: "a working tree git cannot read",
			arrange: func(t *testing.T, r repository) string {
				head := r.git("rev-parse", "HEAD")
				write(t, filepath.Join(r.dir, ".git", "index"), "not an index", 0o600)
				return head
			},
			wantRefusal: "index",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRepository(t)
			pushed := tt.arrange(t, r)
			output, ran, refused := r.proveCommit(pushed, tt.vulnFails)
			if refused != (tt.wantRefusal != "") {
				t.Errorf("refused = %t, want %t\n%s", refused, tt.wantRefusal != "", output)
			}
			if !strings.Contains(output, tt.wantRefusal) {
				t.Errorf("output %q does not mention %q", output, tt.wantRefusal)
			}
			if ran != tt.wantRan {
				t.Errorf("ran %q, want %q", ran, tt.wantRan)
			}
		})
	}
}

type repository struct {
	t   *testing.T
	dir string
	env []string
}

// newRepository makes a repository with one commit, cut off from the git
// configuration of whoever runs the test, and from the repository a hook
// running the test would point git at.
func newRepository(t *testing.T) repository {
	t.Helper()
	r := repository{t: t, dir: t.TempDir()}
	for _, variable := range os.Environ() {
		if !strings.HasPrefix(variable, "GIT_") {
			r.env = append(r.env, variable)
		}
	}
	r.env = append(r.env,
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	r.git("init", "--quiet")
	r.git("commit", "--allow-empty", "-m", "first")
	return r
}

func (r repository) git(args ...string) string {
	r.t.Helper()
	cmd := exec.CommandContext(r.t.Context(), "git", args...)
	cmd.Dir, cmd.Env = r.dir, r.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// proveCommit runs the script as git would for a push of one ref, with a
// stand-in for just that records the recipes asked for.
func (r repository) proveCommit(pushed string, vulnFails bool) (output, ran string, refused bool) {
	r.t.Helper()
	script, err := filepath.Abs(filepath.Join("..", "..", "..", ".lefthook", "pre-push", "prove-commit.sh"))
	if err != nil {
		r.t.Fatal(err)
	}
	bin := r.t.TempDir()
	record := filepath.Join(bin, "ran")
	standIn := "#!/bin/sh\necho \"$1\" >> '" + record + "'\n"
	if vulnFails {
		standIn += "[ \"$1\" != vuln ]\n"
	}
	write(r.t, filepath.Join(bin, "just"), standIn, 0o700)

	cmd := exec.CommandContext(r.t.Context(), "sh", script)
	cmd.Dir = r.dir
	cmd.Env = append(r.env, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.Stdin = strings.NewReader("refs/heads/x " + pushed + " refs/heads/x " + absent + "\n")
	out, runErr := cmd.CombinedOutput()
	var exit *exec.ExitError
	if runErr != nil && !errors.As(runErr, &exit) {
		r.t.Fatal(runErr)
	}
	recipes, err := os.ReadFile(record)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		r.t.Fatal(err)
	}
	return string(out), strings.Join(strings.Fields(string(recipes)), " "), runErr != nil
}

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}
