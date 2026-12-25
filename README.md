# walkaround

A command-line tool that checks a machine against a list you write, and shows you what needs attention.

Before a flight, a pilot walks around the aircraft with a checklist: look at everything on it, touch nothing. walkaround does that for a workstation. You describe what a healthy machine looks like in a manifest, and it tells you where yours differs.

**It is early.** It can check files and directories, on Linux. On a Mac it builds, but cannot check anything yet.

## Use

Write a manifest at `~/.config/walkaround/manifest.yml`:

```yaml
checks:
  - name: scripts
    group: home
    kind: path
    items:
      - path: ~/bin/back-up-photos
        executable: true
      - path: ~/bin/sort-scans
        executable: true
        severity: { missing: warn, wrong-type: fail, not-executable: fail, could-not-tell: fail }
    severity: fail
    remedy: Link the scripts into place, and mark them executable.
```

Then run it. Here the first script is missing:

```console
$ walkaround check
FAIL  scripts
      ~/bin/back-up-photos is missing
      → Link the scripts into place, and mark them executable.

1 of 1 check needs attention.
```

`walkaround check NAME` runs one check or group, `--all` names the ones that passed, and `--json` writes every result for a program to read. `walkaround --help` has the exit statuses.

### What an item can ask

A check's name is made of letters, digits, `-`, `_` and `.`. Every item has a `path`, starting with `/` or `~/` and not ending in `/`. Links are followed, and one that leads nowhere counts as missing. An item can also have:

| Field              | Asks that the path                       |
| ------------------ | ---------------------------------------- |
| `type: file`       | is a file                                |
| `type: directory`  | is a directory                           |
| `executable: true` | is a file you can run                    |
| `not-empty: true`  | is a directory with something in it      |

`label` is shown in place of a path that should stay private.

### Severity and remedy

`severity` is `fail`, `warn` or `info`, and only `fail` makes the run fail. `remedy` says what to do. Every item needs both: set them on the check, or on an item to replace the check's.

Either can be one value, or one for each thing that can be found: `missing`, `wrong-type`, `not-executable`, `empty` and `could-not-tell`. Where an item's severities differ, `could-not-tell` needs its own.

### Is it safe to run?

Yes, whatever the manifest says: it changes nothing, uses no network, starts no program, and never prints environment values or file contents. `walkaround --help` states that promise with its limits, and [docs/vision.md](docs/vision.md) says what holds it, what walkaround is to become, and what is still open.

A path on a filesystem that is not known to be local is reported as "could not be checked" and never looked up. That covers network shares and FUSE, and also overlay. Where the root itself is an overlay, as in most containers, walkaround refuses the manifest and checks nothing.

## Development

Tool versions are managed by [mise](https://mise.jdx.dev/), and tasks run through [just](https://github.com/casey/just):

```sh
mise install   # install the pinned Go, golangci-lint, just and lefthook
just hooks     # install the git hooks
just ci        # run every check a change must pass
just install   # build and install to ~/.local/bin
```

`just ci` runs on your own machine, and the pre-push hook runs it on what you push. There is no hosted CI yet.

## License

[MIT](LICENSE)
