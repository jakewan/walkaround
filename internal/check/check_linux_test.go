package check

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jakewan/walkaround/internal/manifest"
)

// A tree can hold something that is never read to the end, so whatever is found
// is told at once: what the item is before its tree is read, then each link that
// leaves.
func TestLookTellsOfEachFindingAsItIsMade(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a", "b"} {
		if err := os.Symlink("/gone", filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	i := item(dir, manifest.Fail)
	i.Type, i.LinksStayIn, i.Mode = manifest.Directory, dir, "0755"

	const mode = "has mode 0700, not 0755"
	var told [][]string
	says := func(found []Finding) []string {
		var all []string
		for _, f := range found {
			all = append(all, f.Says)
		}
		return all
	}
	last := look(t.Context(), i, "", func(found []Finding) { told = append(told, says(found)) })
	want := [][]string{
		{mode},
		{mode, "has at least 1 link that leads outside the folder it must stay in"},
		{mode, "has at least 2 links that lead outside the folder they must stay in"},
		{mode, "has 2 links that lead outside the folder they must stay in"},
	}
	if !slices.EqualFunc(told, want, slices.Equal) {
		t.Errorf("told %q, want %q", told, want)
	}
	if got := says(last); !slices.Equal(got, []string{mode, "has 2 links that lead outside the folder they must stay in"}) {
		t.Errorf("ended with %q", got)
	}
}

// Not knowing the home directory leaves only the target unknown. What is plain
// without it is still said.
func TestATargetIsOnlyNeededForALink(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("/elsewhere", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]manifest.Code{
		dir:                          manifest.WrongType,
		filepath.Join(dir, "absent"): manifest.Missing,
		filepath.Join(dir, "link"):   manifest.CouldNotTell,
	} {
		i := manifest.Item{Path: path, Type: manifest.Link, Target: "~/marker"}
		if got := look(t.Context(), i, "", nil); len(got) != 1 || got[0].Code != want {
			t.Errorf("an item at %s: %+v, want %s", filepath.Base(path), got, want)
		}
		met, err := holds(t.Context(), manifest.Condition{Path: path, Target: "~/marker"}, "")
		if met || (err != nil) != (want == manifest.CouldNotTell) {
			t.Errorf("a condition on %s: %v, %v", filepath.Base(path), met, err)
		}
	}
}
