---
paths:
  - "mise.toml"
  - "mise.lock"
  - "go.mod"
  - "lefthook.yml"
  - ".golangci.yml"
  - "justfile"
---

# Toolchain

- **`mise.lock` moves with every pin in `mise.toml`.** Run `mise lock` after a change, not only an install, which has been seen to drop the other platforms' checksums (mise 2026.7.7). Read the diff.
- **The `go` line in `go.mod` matches the Go pin in `mise.toml`.** Move both together.
- **Run `just ci` after moving Go, a patch release included.** golangci-lint can be too old to read a newer Go's compiled packages, and then lint is the only check that fails.
- **The disclosure sweep and `govulncheck` are pinned as tools in `go.mod`.** Update the sweep with `go get -tool github.com/jakewan/lookout/internal/devtools/sweep@main`. It sits under another project's `internal/`, so it can move: if it does, the push hook fails rather than passing.
- **After moving lefthook,** check what `lefthook.yml` says about scripts.
