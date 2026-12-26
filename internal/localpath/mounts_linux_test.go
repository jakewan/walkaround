package localpath

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

const (
	insideVariable = "WALKAROUND_TEST_INSIDE"
	skipVariable   = "WALKAROUND_SKIP_MOUNT_TESTS"
)

// inPrivateMounts runs the calling test again where it may mount things that
// nothing else on the machine sees, and reports whether this is that second
// run. A machine that forbids this fails the test, because a quiet skip would
// read as a pass.
func inPrivateMounts(t *testing.T) bool {
	t.Helper()
	if os.Getenv(insideVariable) != "" {
		if err := syscall.Mount("", "/", "", syscall.MS_REC|syscall.MS_PRIVATE, ""); err != nil {
			t.Fatal(err)
		}
		return true
	}
	if os.Getenv(skipVariable) != "" {
		t.Skip(skipVariable + " is set, so nothing here has shown that a walk stays on this machine")
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
	cmd.Env = append(os.Environ(), insideVariable+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS,
		UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}},
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Errorf("in a private mount namespace: %v\n%s\nWhere the system forbids these, set %s=1 to skip.", err, out, skipVariable)
	} else if !strings.Contains(string(out), "--- PASS: "+t.Name()) {
		t.Errorf("the second run did not run this test:\n%s", out)
	}
	return false
}

func mountOn(t *testing.T, fstype, path string) {
	t.Helper()
	if err := syscall.Mount("none", path, fstype, 0, ""); err != nil {
		t.Fatalf("mounting %s: %v", fstype, err)
	}
	unmountAfter(t, path)
}

// unmountAfter lets the test's folder be removed.
func unmountAfter(t *testing.T, path string) {
	t.Helper()
	t.Cleanup(func() {
		if err := syscall.Unmount(path, syscall.MNT_DETACH); err != nil {
			t.Errorf("unmounting: %v", err)
		}
	})
}

// ramfs stands in for every type not on the list. Like a network share it is
// refused by name, and unlike one it needs no server.
const unlisted = "ramfs"

// neverAsked fails the test if the filesystem at refused is asked anything,
// which is too late to refuse it.
func neverAsked(t *testing.T, refused string) hooks {
	return hooks{beforeAsk: func(place string) {
		if place == refused {
			t.Errorf("asked the filesystem at %s before refusing it", place)
		}
	}}
}

func TestHoldCrossesOnlyIntoLocalMounts(t *testing.T) {
	if !inPrivateMounts(t) {
		return
	}
	dir := t.TempDir()
	sub := func(name string) string { return mkdir(t, filepath.Join(dir, name)) }

	local := sub("local")
	mountOn(t, "tmpfs", local)
	write(t, filepath.Join(local, "file"), "", 0o644)
	expectHold(t, local, KindDirectory, nil)
	expectHold(t, filepath.Join(local, "file"), KindFile, nil)

	other := sub("other")
	mountOn(t, unlisted, other)
	write(t, filepath.Join(other, "file"), "", 0o644)
	expectHold(t, other, 0, ErrNotLocal)
	expectHold(t, filepath.Join(other, "file"), 0, ErrNotLocal)

	link(t, other, filepath.Join(dir, "link"))
	expectHold(t, filepath.Join(dir, "link/file"), 0, ErrNotLocal)

	spaced := sub("with space")
	mountOn(t, unlisted, spaced)
	expectHold(t, spaced, 0, ErrNotLocal)

	stacked := sub("stacked")
	mountOn(t, unlisted, stacked)
	mountOn(t, "tmpfs", stacked)
	expectHold(t, stacked, 0, ErrNotLocal)

	mountOn(t, unlisted, sub("Cased"))
	expectHold(t, sub("cased"), 0, ErrNotLocal)
	mountOn(t, "tmpfs", sub("Fine"))
	expectHold(t, sub("fine"), KindDirectory, nil)

	// One file mounted over another, which is how some sandboxes hide one.
	over, under := filepath.Join(local, "file"), filepath.Join(dir, "under")
	write(t, under, "", 0o644)
	if err := syscall.Mount(over, under, "", syscall.MS_BIND, ""); err != nil {
		t.Fatal(err)
	}
	unmountAfter(t, under)
	expectHold(t, under, KindFile, nil)

	// Going back up out of a mount returns to the folder it is in.
	link(t, "../local/file", filepath.Join(local, "out-and-in"))
	expectHold(t, filepath.Join(local, "out-and-in"), KindFile, nil)
}

// A mount inside a tree is read only where it is local, and is never taken for
// an empty folder where it is not.
func TestLeavingCrossesOnlyIntoLocalMounts(t *testing.T) {
	if !inPrivateMounts(t) {
		return
	}
	dir := t.TempDir()
	local := mkdir(t, filepath.Join(dir, "local"))
	mountOn(t, "tmpfs", local)
	link(t, "../file", filepath.Join(local, "in"))
	link(t, "/gone", filepath.Join(local, "out"))
	leaving := func(h hooks) (int, error) {
		held, err := holdWith(t.Context(), lookup{path: dir, within: dir}, h)
		if err != nil {
			t.Fatal(err)
		}
		defer held.Close()
		return held.Leaving(t.Context(), func(int) {})
	}
	if n, err := leaving(hooks{}); n != 1 || err != nil {
		t.Errorf("with a local mount: %d, %v, want 1", n, err)
	}
	other := mkdir(t, filepath.Join(dir, "other"))
	mountOn(t, unlisted, other)
	if n, err := leaving(neverAsked(t, other)); n != 1 || !errors.Is(err, ErrNotLocal) {
		t.Errorf("with one that is not: %d, %v, want 1 and %v", n, err, ErrNotLocal)
	}
}

func TestHoldNoticesAMountThatAppears(t *testing.T) {
	if !inPrivateMounts(t) {
		return
	}
	dir := t.TempDir()
	for _, fstype := range []string{unlisted, "tmpfs"} {
		late := mkdir(t, filepath.Join(dir, "late-"+fstype))
		expectHoldWith(t, late, hooks{
			afterList: func() { mountOn(t, fstype, late) },
			beforeCross: func(place string) {
				if place == late {
					t.Errorf("crossed into a %s mount that was not listed", fstype)
				}
			},
		}, 0, ErrNotLocal)
	}

	listed := mkdir(t, filepath.Join(dir, "listed"))
	mountOn(t, "tmpfs", listed)
	expectHoldWith(t, listed, hooks{beforeCross: func(place string) {
		if place == listed {
			mountOn(t, unlisted, listed)
		}
	}}, 0, ErrNotLocal)
}

// The kernel gives a new mount the number of one that has gone, so the number
// alone does not show that the mount reached is the one that was listed.
func TestHoldNoticesAMountThatTookANumber(t *testing.T) {
	if !inPrivateMounts(t) {
		return
	}
	id := func(path string) uint64 {
		var stat unix.Statx_t
		if err := unix.Statx(unix.AT_FDCWD, path, 0, unix.STATX_MNT_ID, &stat); err != nil {
			t.Fatal(err)
		}
		return stat.Mnt_id
	}
	dir := t.TempDir()
	// Another program can take the number first, so try more than once.
	for try := range 20 {
		path := mkdir(t, filepath.Join(dir, strconv.Itoa(try)))
		if err := syscall.Mount("none", path, "tmpfs", 0, ""); err != nil {
			t.Fatal(err)
		}
		before, after := id(path), uint64(0)
		h := neverAsked(t, path)
		h.beforeCross = func(place string) {
			if place != path {
				return
			}
			if err := syscall.Unmount(path, 0); err != nil {
				t.Fatal(err)
			}
			mountOn(t, unlisted, path)
			after = id(path)
		}
		expectHoldWith(t, path, h, 0, ErrNotLocal)
		if before == after {
			return
		}
	}
	t.Error("no mount took the number of another, so this showed nothing")
}

// A process can be started with a folder as its root. The list then has no
// entry for the filesystem that folder is on, or has another mount's.
func TestHoldRefusesARootItCannotPlace(t *testing.T) {
	if !inPrivateMounts(t) {
		return
	}
	jail := t.TempDir()
	write(t, filepath.Join(jail, "file"), "", 0o644)
	proc := mkdir(t, filepath.Join(jail, "proc"))
	if err := syscall.Mount("/proc", proc, "", syscall.MS_BIND|syscall.MS_REC, ""); err != nil {
		t.Fatal(err)
	}
	unmountAfter(t, proc)
	outside, err := os.Open("/")
	if err != nil {
		t.Fatal(err)
	}
	if err = syscall.Chroot(jail); err != nil {
		t.Fatal(err)
	}
	covered := false
	t.Cleanup(func() {
		if leaveErr := errors.Join(outside.Chdir(), syscall.Chroot("."), outside.Close()); leaveErr != nil {
			t.Fatal(leaveErr)
		}
		if covered {
			if coverErr := syscall.Unmount(jail, syscall.MNT_DETACH); coverErr != nil {
				t.Errorf("unmounting: %v", coverErr)
			}
		}
	})

	expectHoldWith(t, "/file", neverAsked(t, "/"), 0, ErrNotLocal)
	// This covers the root for anything that arrives later, but not for a
	// process already in it.
	if err = syscall.Mount("none", "/", "tmpfs", 0, ""); err != nil {
		t.Fatal(err)
	}
	covered = true
	expectHoldWith(t, "/file", neverAsked(t, "/"), 0, ErrNotLocal)
}
