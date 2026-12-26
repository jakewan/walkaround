package localpath

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func mkdir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

// expectHold holds path and wants the error, or the kind where there is none.
func expectHold(t *testing.T, path string, kind Kind, want error) {
	t.Helper()
	expectHoldWith(t, path, hooks{}, kind, want)
}

func expectHoldWith(t *testing.T, path string, h hooks, kind Kind, want error) {
	t.Helper()
	held, err := holdWith(t.Context(), lookup{path: path}, h)
	if err == nil {
		defer held.Close()
	}
	if !errors.Is(err, want) {
		t.Fatalf("holding %s: error %v, want %v", path, err, want)
	}
	if want == nil && held.Kind() != kind {
		t.Errorf("holding %s: kind %v, want %v", path, held.Kind(), kind)
	}
}

func TestHoldFindsWhatIsThere(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "file"), "", 0o644)
	mkdir(t, filepath.Join(dir, "sub/deep"))
	link(t, "sub/../file", filepath.Join(dir, "relative"))
	link(t, filepath.Join(dir, "sub"), filepath.Join(dir, "absolute"))
	link(t, "../../file", filepath.Join(dir, "sub/deep/up"))
	link(t, "gone", filepath.Join(dir, "dangling"))
	link(t, "loop", filepath.Join(dir, "loop"))
	link(t, "file/..", filepath.Join(dir, "through-a-file"))
	link(t, "file/", filepath.Join(dir, "file-as-folder"))
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		path string
		kind Kind
		want error
	}{
		{name: "a file", path: "file", kind: KindFile},
		{name: "a directory", path: "sub", kind: KindDirectory},
		{name: "a relative link that goes back up", path: "relative", kind: KindFile},
		{name: "an absolute link, then on past it", path: "absolute/deep", kind: KindDirectory},
		{name: "a link up out of a folder reached by a link", path: "absolute/deep/up", kind: KindFile},
		{name: "a pipe is not opened", path: "pipe", kind: KindOther},
		{name: "nothing", path: "gone", want: ErrMissing},
		{name: "a link that leads nowhere", path: "dangling", want: ErrMissing},
		{name: "a link to itself", path: "loop", want: ErrLinks},
		{name: "something inside a file", path: "file/x", want: ErrMissing},
		{name: "a link that goes back up from a file", path: "through-a-file", want: ErrMissing},
		{name: "a link that needs a file to be a folder", path: "file-as-folder", want: ErrMissing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			expectHold(t, filepath.Join(dir, tt.path), tt.kind, tt.want)
		})
	}

	t.Run("the root", func(t *testing.T) { expectHold(t, "/", KindDirectory, nil) })
	t.Run("a path that is not absolute", func(t *testing.T) { expectHold(t, "file", 0, ErrUnexpected) })
}

func TestHoldNameStopsAtTheLastLink(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(mkdir(t, filepath.Join(dir, "sub")), "file"), "", 0o644)
	link(t, "sub", filepath.Join(dir, "folder"))
	link(t, "file", filepath.Join(dir, "sub/first"))
	link(t, "folder/first", filepath.Join(dir, "second"))
	link(t, "gone", filepath.Join(dir, "dangling"))
	link(t, "loop", filepath.Join(dir, "loop"))

	tests := []struct {
		path   string
		target string
		want   error
	}{
		{path: "folder/first", target: "file"},
		{path: "second", target: "folder/first"},
		{path: "dangling", target: "gone", want: ErrMissing},
		{path: "loop", target: "loop", want: ErrLinks},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			held, err := HoldName(t.Context(), filepath.Join(dir, tt.path), "")
			if err != nil {
				t.Fatal(err)
			}
			defer held.Close()
			if held.Kind() != KindLink {
				t.Fatalf("kind %v, want a link", held.Kind())
			}
			if target, targetErr := held.Target(); targetErr != nil || target != tt.target {
				t.Errorf("target %q, %v, want %q", target, targetErr, tt.target)
			}
			if err = held.Follow(t.Context()); !errors.Is(err, tt.want) {
				t.Fatalf("following it: %v, want %v", err, tt.want)
			}
			if tt.want == nil && held.Kind() != KindFile {
				t.Errorf("it led to kind %v, want a file", held.Kind())
			}
		})
	}
	t.Run("a file", func(t *testing.T) {
		held, err := HoldName(t.Context(), filepath.Join(dir, "folder/file"), "")
		if err != nil {
			t.Fatal(err)
		}
		defer held.Close()
		if held.Kind() != KindFile {
			t.Errorf("kind %v, want a file", held.Kind())
		}
	})
}

// The kernel counts the links in a whole path, so stopping at the last one must
// not start the count again.
func TestFollowKeepsTheCountOfLinks(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "file"), "", 0o644)
	link(t, ".", filepath.Join(dir, "here"))
	link(t, "file", filepath.Join(dir, "last"))
	for before, want := range map[int]error{maxLinks - 1: nil, maxLinks: ErrLinks} {
		path := dir + strings.Repeat("/here", before) + "/last"
		if _, err := os.Stat(path); (err == nil) != (want == nil) {
			t.Fatalf("%d links before the last: the kernel says %v", before, err)
		}
		held, err := HoldName(t.Context(), path, "")
		if err != nil {
			t.Fatal(err)
		}
		if err = held.Follow(t.Context()); !errors.Is(err, want) {
			t.Errorf("%d links before the last: %v, want %v", before, err, want)
		}
		held.Close()
	}
}

func TestHoldSaysWhenItMayNotLook(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may look anywhere")
	}
	dir := mkdir(t, filepath.Join(t.TempDir(), "closed"))
	write(t, filepath.Join(dir, "file"), "", 0o644)
	// The kernel asks to search a folder even to stay in it or go back up.
	beside := filepath.Dir(dir)
	write(t, filepath.Join(beside, "tool"), "", 0o644)
	link(t, "closed/../tool", filepath.Join(beside, "out-again"))
	link(t, "closed/.", filepath.Join(beside, "in-place"))
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Error(err)
		}
	})
	expectHold(t, filepath.Join(dir, "file"), 0, ErrDenied)
	expectHold(t, filepath.Join(beside, "out-again"), 0, ErrDenied)
	expectHold(t, filepath.Join(beside, "in-place"), 0, ErrDenied)
	expectHold(t, dir, KindDirectory, nil)
}

func TestHoldStopsWhenCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Hold(ctx, "/"); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want %v", err, context.Canceled)
	}
}

func TestHeldAnswers(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "plain"), "hello", 0o644)
	write(t, filepath.Join(dir, "program"), "hello", 0o755)
	mkdir(t, filepath.Join(dir, "empty"))
	get := func(t *testing.T, name string) *Held {
		t.Helper()
		held, err := Hold(t.Context(), filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(held.Close)
		return held
	}

	for name, want := range map[string]bool{"plain": false, "program": true} {
		if got, err := get(t, name).Executable(); err != nil || got != want {
			t.Errorf("%s executable = %v, %v, want %v", name, got, err, want)
		}
	}
	for name, want := range map[string]bool{".": false, "empty": true} {
		if got, err := get(t, name).Empty(); err != nil || got != want {
			t.Errorf("%s empty = %v, %v, want %v", name, got, err, want)
		}
	}
	if got, err := get(t, "plain").Read(5); err != nil || string(got) != "hello" {
		t.Errorf("read %q, %v", got, err)
	}
	if _, err := get(t, "plain").Read(4); !errors.Is(err, ErrTooLarge) {
		t.Errorf("reading past the limit: %v, want %v", err, ErrTooLarge)
	}
	if _, err := get(t, "empty").Read(5); !errors.Is(err, ErrNotOrdinary) {
		t.Errorf("reading a directory: %v, want %v", err, ErrNotOrdinary)
	}
}

// A name can be pointed at something else after it was checked.
func TestReadGetsTheFileThatWasChecked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	write(t, path, "checked", 0o644)
	held, err := Hold(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}

	read := make(chan string, 1)
	go func() {
		data, readErr := held.Read(100)
		if readErr != nil {
			read <- readErr.Error()
			return
		}
		read <- string(data)
	}()
	select {
	case got := <-read:
		if got != "checked" {
			t.Errorf("read %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reading hung on what replaced the file")
	}
}

// A lookup can already reach another machine, so a link that leaves is found out
// before anything outside is looked up, and not from what the lookup says.
func TestNothingOutsideIsLookedUp(t *testing.T) {
	dir := t.TempDir()
	repo := mkdir(t, filepath.Join(dir, "real"))
	link(t, repo, filepath.Join(dir, "repo"))
	mkdir(t, filepath.Join(dir, "outside"))
	tree := mkdir(t, filepath.Join(repo, "tree"))
	for name, target := range map[string]string{
		"there": "../../outside", "not-there": "../../gone", "from-the-root": "/gone/x",
		"back": filepath.Join(dir, "repo/tree"), "another-way": dir + "/outside/../repo/tree",
	} {
		link(t, target, filepath.Join(tree, name))
	}
	link(t, "../outside", filepath.Join(repo, "away"))

	// Only the way to the repository may be looked up: once for the path as it was
	// written, and once more for the link that is part of it.
	looked := map[string]int{}
	h := hooks{beforeLook: func(place string) {
		looked[place]++
		if !isWithin(place, repo) && (!isWithin(filepath.Join(dir, "repo"), place) || looked[place] > 2) {
			t.Errorf("looked up %s", place)
		}
	}}
	within := filepath.Join(dir, "repo")
	held, err := holdWith(t.Context(), lookup{path: filepath.Join(dir, "repo/tree"), within: within, stopAtLink: true}, h)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	var counts []int
	n, err := held.Leaving(t.Context(), func(count int) { counts = append(counts, count) })
	if err != nil || n != 4 || !slices.Equal(counts, []int{1, 2, 3, 4}) {
		t.Errorf("%d links leave, %v, counted %v, want 4", n, err, counts)
	}

	clear(looked)
	away, err := holdWith(t.Context(), lookup{path: filepath.Join(dir, "repo/away"), within: within, stopAtLink: true}, h)
	if err != nil {
		t.Fatal(err)
	}
	defer away.Close()
	if err = away.Follow(t.Context()); !errors.Is(err, ErrLeaves) {
		t.Errorf("following a link out: %v, want %v", err, ErrLeaves)
	}
}

func TestLeavingStopsWhenCanceled(t *testing.T) {
	dir := t.TempDir()
	link(t, "/a", filepath.Join(dir, "a"))
	link(t, "/b", filepath.Join(dir, "b"))
	held, err := HoldName(t.Context(), dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	ctx, cancel := context.WithCancel(t.Context())
	n, err := held.Leaving(ctx, func(int) { cancel() })
	if n != 1 || !errors.Is(err, context.Canceled) {
		t.Errorf("%d links leave, %v, want 1 and %v", n, err, context.Canceled)
	}
}

func TestHoldLeavesNothingOpen(t *testing.T) {
	dir := t.TempDir()
	mkdir(t, filepath.Join(dir, "a/b"))
	link(t, "a/../a/b", filepath.Join(dir, "link"))
	link(t, "gone", filepath.Join(dir, "dangling"))
	count := func() int {
		entries, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Fatal(err)
		}
		return len(entries)
	}
	before := count()
	for range 20 {
		expectHold(t, filepath.Join(dir, "link"), KindDirectory, nil)
		expectHold(t, filepath.Join(dir, "dangling"), 0, ErrMissing)
		for _, name := range []string{"link", "dangling"} {
			held, err := HoldName(t.Context(), filepath.Join(dir, name), "")
			if err != nil {
				t.Fatal(err)
			}
			if err = held.Follow(t.Context()); err != nil && !errors.Is(err, ErrMissing) {
				t.Fatal(err)
			}
			held.Close()
			unfollowed, err := HoldName(t.Context(), filepath.Join(dir, name), "")
			if err != nil {
				t.Fatal(err)
			}
			unfollowed.Close()
		}
	}
	inside := mkdir(t, filepath.Join(dir, "a/tree/sub"))
	link(t, "../../b", filepath.Join(inside, "in"))
	link(t, filepath.Join(dir, "a/b"), filepath.Join(inside, "by-the-root"))
	link(t, "../../../link", filepath.Join(inside, "out"))
	for range 20 {
		held, err := HoldName(t.Context(), filepath.Join(dir, "a/tree"), filepath.Join(dir, "a"))
		if err != nil {
			t.Fatal(err)
		}
		if n, leavingErr := held.Leaving(t.Context(), func(int) {}); leavingErr != nil || n != 1 {
			t.Errorf("%d links leave, %v, want 1", n, leavingErr)
		}
		held.Close()
		if _, err = HoldName(t.Context(), filepath.Join(inside, "out/x"), inside); !errors.Is(err, ErrLeaves) {
			t.Errorf("a path that leaves: %v, want %v", err, ErrLeaves)
		}
	}
	if after := count(); after != before {
		t.Errorf("%d open before, %d after", before, after)
	}
}

func TestWorkingDirectoryIgnoresTheEnvironment(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("PWD", "/somewhere/else")
	if got, dirErr := WorkingDirectory(); dirErr != nil || got != dir {
		t.Errorf("got %q, %v, want %q", got, dirErr, dir)
	}
}

func TestParseMounts(t *testing.T) {
	got, err := parseMounts([]byte("36 35 98:0 /mnt1 /a\\040b\\134c rw master:1 - ext3 /dev/root rw\n" +
		"37 35 98:0 / /plain rw - nfs4 host:/share rw\n" +
		"38 35 98:0 /a\u00a0b /c\u00a0d rw - ext4 /dev/root rw\n"))
	// The kernel leaves every space but the plain one as it is.
	if err != nil || len(got) != 3 || got[2] != (mount{38, "/c\u00a0d", "ext4"}) || got[0] != (mount{36, `/a b\c`, "ext3"}) || got[1] != (mount{37, "/plain", "nfs4"}) {
		t.Errorf("got %v, %v", got, err)
	}
	for _, bad := range []string{"", "nonsense\n", "x 35 98:0 / /a rw - ext4 d rw\n", "36 35 98:0 / /a rw ext4 d rw\n"} {
		if _, err = parseMounts([]byte(bad)); !errors.Is(err, ErrUnexpected) {
			t.Errorf("parsing %q: %v, want %v", bad, err, ErrUnexpected)
		}
	}
}
