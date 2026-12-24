package main

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// refusedPackages are the standard packages for reaching a network, starting a
// program, and loading code. Keeping them out of the binary is a guard toward
// walkaround being safe to run, not proof of it: a dependency can still make
// those system calls directly, and looking up a path can reach a remote
// filesystem. The lint rules in .golangci.yml cover the direct calls in this
// module's own source.
var refusedPackages = []string{"net", "os/exec", "plugin"}

// platforms are those `just cross-build` builds for. A file can be built for
// only one of them, so each is asked about by itself.
var platforms = []struct{ goos, goarch string }{
	{"linux", "amd64"},
	{"linux", "arm64"},
	{"darwin", "amd64"},
	{"darwin", "arm64"},
}

func TestBinaryLinksNoRefusedPackage(t *testing.T) {
	for _, p := range platforms {
		t.Run(p.goos+"/"+p.goarch, func(t *testing.T) {
			if found := refusedIn(linkedPackages(t, p.goos, p.goarch, ".")); len(found) > 0 {
				t.Errorf("the %s/%s binary links %v", p.goos, p.goarch, found)
			}
		})
	}
}

// Without this, a query that listed nothing would pass the test above.
func TestLinkCheckFindsRefusedPackages(t *testing.T) {
	found := refusedIn(linkedPackages(t, "linux", "amd64", "net/http", "os/exec", "plugin"))
	if !slices.Equal(found, refusedPackages) {
		t.Errorf("found %v, want %v", found, refusedPackages)
	}
}

func linkedPackages(t *testing.T, goos, goarch string, patterns ...string) []string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", append([]string{"list", "-deps"}, patterns...)...)
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.String())
	}
	return strings.Fields(string(out))
}

func refusedIn(packages []string) []string {
	found := make([]string, 0, len(refusedPackages))
	for _, name := range refusedPackages {
		if slices.Contains(packages, name) {
			found = append(found, name)
		}
	}
	return found
}
