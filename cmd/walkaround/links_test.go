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

func TestBinaryLinksNoRefusedPackage(t *testing.T) {
	for _, goos := range []string{"linux", "darwin"} {
		t.Run(goos, func(t *testing.T) {
			if found := refusedIn(linkedPackages(t, goos, ".")); len(found) > 0 {
				t.Errorf("the %s binary links %v", goos, found)
			}
		})
	}
}

// Without this, a query that listed nothing would pass the test above.
func TestLinkCheckFindsRefusedPackages(t *testing.T) {
	found := refusedIn(linkedPackages(t, "linux", "net/http", "os/exec", "plugin"))
	if !slices.Equal(found, refusedPackages) {
		t.Errorf("found %v, want %v", found, refusedPackages)
	}
}

func linkedPackages(t *testing.T, goos string, patterns ...string) []string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", append([]string{"list", "-deps"}, patterns...)...)
	cmd.Env = append(os.Environ(), "GOOS="+goos, "CGO_ENABLED=0")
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
