package check

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jakewan/walkaround/internal/manifest"
)

// A tree can hold something that is never read to the end, so each link that
// leaves is told at once, beside what the same item was already found to be.
func TestLookTellsOfEachLinkAsItIsFound(t *testing.T) {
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
		{mode, "has at least 1 link that leads outside the folder it must stay in"},
		{mode, "has at least 2 links that lead outside the folder they must stay in"},
	}
	if !slices.EqualFunc(told, want, slices.Equal) {
		t.Errorf("told %q, want %q", told, want)
	}
	if got := says(last); !slices.Equal(got, []string{mode, "has 2 links that lead outside the folder they must stay in"}) {
		t.Errorf("ended with %q", got)
	}
}
