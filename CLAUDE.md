# walkaround — Agent Guide

This file orients an AI agent, or a new contributor, working in this repository.

## What walkaround is

A command-line tool that will compare a machine with a manifest, a file listing what to check, and show what needs attention first. It is meant for people and for AI agents, so it must be plain that running it is safe: the aim is that a run changes nothing on the machine, uses no network, and never prints environment values or file contents.

**It checks nothing yet, and that aim is not yet a promise it makes.** `--help` states a guarantee only once something here holds it.

**Read `docs/vision.md` before changing what walkaround reads, runs, accepts or prints.** It holds the decisions already made, the questions still open, and the safety aim in full, with its exceptions. A change that departs from it updates it in the same pull request.

## Layout

```
cmd/walkaround/     # the binary and its tests
docs/vision.md      # what walkaround is to become
.lefthook/pre-push/ # the scripts the pre-push hook runs
internal/devtools/  # tests of those scripts
```

Other packages arrive under `internal/` when a change needs them. Do not create them speculatively.

## Build, test, lint

```sh
mise install    # install the pinned tools
just hooks      # install the git hooks
just ci         # every check a change must pass
just vuln       # scan for known vulnerabilities; the push hook only warns on it
just fmt        # format the code
just sweep-file # check text for private terms before publishing it on GitHub
just install    # build and install to ~/.local/bin
```

`just ci` in the `justfile` is the one definition of a sound change. There is no hosted CI, so a failure it misses reaches `main`. It builds and lints for Linux and macOS, but runs the tests only on the platform it is run on: run it on a Mac before merging a change that behaves differently there.

A push is refused unless the commit being pushed is the one checked out, with nothing uncommitted or untracked, because the checks read the working tree. Files git ignores are not looked at.

## Two guards toward being safe to run

- `TestBinaryLinksNoRefusedPackage` fails if the binary links Go's packages for networking, starting programs or loading plugins.
- The `depguard` and `forbidigo` rules in `.golangci.yml` refuse `os.StartProcess`, `syscall` and `golang.org/x/sys`, which can do the first two without those packages.

Neither proves a run is safe. A dependency can still make those calls, and looking up a path can reach a remote filesystem. When a change needs one of the refused packages, open the rule for one named package and say why there.

## Development approach

[BDD][bdd]-style/outside-in [TDD][tdd] for non-trivial code: write a failing test from the caller's side first, then the least code that passes, then refactor. Tests use the standard `testing` package, prefer tables, and isolate files with `t.TempDir()`. See a new guard fail before relying on it.

## Conventions

- `.claude/rules/comment-conventions.md`: comments say why, and survive edits made elsewhere
- `.claude/rules/go-practices.md`: Go conventions, loaded when a Go file is read
- `.claude/rules/no-personal-details.md`: keep private details out of this public repository
- `.claude/rules/pr-conventions.md`: pull requests, commits and the changelog
- `.claude/rules/toolchain.md`: moving a pinned version, loaded when a pin's file is read

[bdd]: https://en.wikipedia.org/wiki/Behavior-driven_development
[tdd]: https://en.wikipedia.org/wiki/Test-driven_development
