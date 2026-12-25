package localpath

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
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
