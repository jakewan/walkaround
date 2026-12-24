# Must stay first: a recipe above this one becomes the default.

# Show this list. Running `just` with no recipe does the same.
default:
    @just --list

# The one definition of a sound change. The pre-push hook runs it, and a hosted
# workflow would too, so add a check here rather than in either of them.

# Run every check a change must pass
[parallel]
ci: lint tidy-check verify test-race cross-build

# CGO_ENABLED=0 here and in cross-build: the binary needs no C library, and a
# build that quietly came to need one would stop cross-compiling. The race
# detector does need cgo, so test-race leaves it alone.

# Build the binary
build:
    @mkdir -p bin
    CGO_ENABLED=0 go build -o bin/walkaround ./cmd/walkaround

# cp then mv: mv swaps the file in one step, so installing works while an older
# copy is running.

# Install the binary to ~/.local/bin
install: build
    @mkdir -p ~/.local/bin
    cp bin/walkaround ~/.local/bin/walkaround.tmp && mv ~/.local/bin/walkaround.tmp ~/.local/bin/walkaround
    @echo "Installed to ~/.local/bin/walkaround"
    @echo "(ensure ~/.local/bin is in your PATH)"

# Build for every supported platform, keeping nothing
[parallel]
cross-build: (build-for "linux" "amd64") (build-for "linux" "arm64") (build-for "darwin" "amd64") (build-for "darwin" "arm64")

[private]
build-for os arch:
    CGO_ENABLED=0 GOOS={{ os }} GOARCH={{ arch }} go build -o /dev/null ./cmd/walkaround

# -count=1 stops Go replaying an earlier pass. It decides that from what the test
# program itself reads, so it misses what TestBinaryLinksNoRefusedPackage asks
# another program, and a file built only for another platform could go unseen.

# Run the tests
test:
    go test -count=1 ./...

# Run the tests under the race detector, as `just ci` does
test-race:
    go test -race -count=1 ./...

# Linting for one platform skips files built only for the other. Formatting is
# checked here too, by the formatters .golangci.yml enables.

# Lint, and check formatting, for every supported platform
lint: (lint-for "linux" "amd64") (lint-for "linux" "arm64") (lint-for "darwin" "amd64") (lint-for "darwin" "arm64")

[private]
lint-for os arch:
    CGO_ENABLED=0 GOOS={{ os }} GOARCH={{ arch }} golangci-lint run ./...

# Format the code
fmt:
    golangci-lint fmt ./...

# Tidy module dependencies
tidy:
    go mod tidy

# Verify module dependencies
verify:
    go mod verify

# Fail if go.mod or go.sum is not tidy, changing neither
tidy-check:
    go mod tidy -diff

# Not part of `just ci`: an advisory can appear with no change here and before
# any fix exists, and a check nobody can satisfy teaches people to skip the
# hooks, the disclosure sweep included.

# Scan for known vulnerabilities, for each supported operating system
vuln: (vuln-for "linux") (vuln-for "darwin")

# The scanner is found before GOOS is set. `go tool` builds a tool for the
# platform GOOS names, so a scan of the other platform could not start.
[private]
vuln-for os:
    scanner=$(go tool -n govulncheck) && CGO_ENABLED=0 GOOS={{ os }} "$scanner" ./...

# Sweep the tree and unpushed commits for terms in the private denylist
sweep:
    go tool sweep

# Positional arguments reach the command as "$@", each quoted, so a path with
# spaces arrives intact. Relative paths resolve from the repository root, where
# just runs its recipes, whatever directory it is called from.

# Sweep text before publishing it on GitHub
[positional-arguments]
sweep-file +files:
    go tool sweep -- "$@"

# --bump compares with the newest release. Without it an exact pin is compared
# with itself and always looks current.

# Report pinned tools with newer versions available
toolchain-outdated:
    mise outdated --bump --local

# Remove build output
clean:
    rm -rf bin/
    rm -f coverage.out

# Install the git hooks
hooks:
    lefthook install
