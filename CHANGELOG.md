# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- `walkaround --version` prints the version and commit it was built from, and `walkaround --help` describes it. Run with no arguments it says that nothing was checked and exits 2, so it is never taken for a healthy result. (#1)
- `walkaround check` checks paths against a manifest, on Linux, and shows only what needs attention, each with its remedy. It can run one check or group by name, name the checks that passed with `--all`, and write JSON with `--json`. `--help` states what it promises about being safe to run. (#3)
- A manifest can ask that a path is absent (`absent`), is a link (`type: link`), is a link holding a given path (`target`), is not a link (`not-a-link`), or has exact permissions (`mode`), and that no link in a directory leads out of a folder (`links-stay-in`). (#4)
- `when` runs a check only where a path exists or a link holds a given path. A check whose condition is not met is reported as not run, apart from those that passed. The JSON has a new `not-run` state and count, and its version is now 2. (#4)
- `walkaround check --help` prints the help. (#4)
