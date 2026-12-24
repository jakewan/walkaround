# PR and Commit Conventions

## PR Descriptions

(extension point: `pr-description-format`)

- **Overview** first: what the change accomplishes and why.
- **How it works**, only for mechanics a reviewer cannot see in the diff.
- **Issue references**, with the closing keyword repeated for each issue.

Do not list the diff file by file, narrate how the change was drafted, or hard-wrap prose. Sweep the title and body with `just sweep-file` before posting.

## Commit Messages

(extension point: `squash-commit-format`)

Conventional Commits, `type(scope): subject`. The scope is the `internal/` package a change centers on, `cli` for `cmd/walkaround`, or `build`, `docs`, `rules`, `dx` (recipes and hooks) or `deps`. The body says why, in proportion to the change.

A squash message lands on `main` without crossing the pre-push hook, so sweep it before merging.

## Pre-Merge Checks

(extension point: `pre-merge-checks`)

There is no hosted CI, so "no checks reported" says nothing about a pull request. Before merging, run `just ci` on its head commit in a clean checkout. Where the change behaves differently on macOS, run it on a Mac as well.

## Changelog

(extension point: `changelog-convention`)

`CHANGELOG.md` follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and is written by hand in the pull request making the change. A change a user can see needs an entry under `## [Unreleased]`, ending with the pull request as `(#N)`. Refactors, tests, tooling, documentation and agent rules need none. Amend an unreleased entry rather than logging a fix to something that never shipped.
