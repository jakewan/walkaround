# walkaround

A command-line tool that checks a machine against a list you write, and shows you what needs attention.

Before a flight, a pilot walks around the aircraft with a checklist: look at everything on it, touch nothing. walkaround does that for a workstation. You describe what a healthy machine looks like in a manifest, and it tells you where yours differs.

**It is early.** It can check files, directories and links, on Linux. On a Mac it builds, but cannot check anything yet.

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

A check's name is made of letters, digits, `-`, `_` and `.`. Every item has a `path`, starting with `/` or `~/` and not ending in `/`. Links are followed, and one that leads nowhere counts as missing, except where the table says otherwise. An item can also have:

| Field                     | Asks that the path                                                               |
| ------------------------- | -------------------------------------------------------------------------------- |
| `type: file`              | is a file                                                                        |
| `type: directory`         | is a directory                                                                   |
| `type: link`              | is itself a link, and leads somewhere                                            |
| `target: ~/dotfiles/x`    | is a link holding that path, and leads somewhere                                 |
| `not-a-link: true`        | is not itself a link; one that leads nowhere is still a link                     |
| `absent: true`            | is not there, not even as a link that leads nowhere                              |
| `executable: true`        | is a file you can run                                                            |
| `mode: "0600"`            | has exactly these permissions, as four octal digits in quotes                    |
| `not-empty: true`         | is a directory with something in it                                              |
| `links-stay-in: ~/a-repo` | is a directory, and neither it nor any link inside it leads out of that folder   |

`label` is shown in place of a path that should stay private. The output never says what a `target` or a `links-stay-in` folder is. That folder is part of the item's own path, though, so where it should stay private, give the item a `label`.

- **`target` compares the link's own text,** with `~/` filled in. A relative link never matches, even one that leads to the right place, and neither does one whose text ends in `/`, unless it is only `/`. Where a link leads to another link, give the path it holds, not where the second one ends up.
- **`links-stay-in` is the item's own path or a folder above it,** written the same way: both with `~/`, or both in full. A link may go out of the folder and back in only by the way the folder's own path goes. Links that leave are counted and not named, and a link that leads nowhere is fine unless it points outside.
- **`links-stay-in` can pass wrongly on a locked encrypted folder.** Until a folder encrypted with Linux's own file encryption (fscrypt) is unlocked, the system gives its links as scrambled text. They look like links that lead nowhere, so one that leaves can go uncounted. Unlock the folder before relying on this check.
- **`absent` also passes where the folder that would hold the path is missing.** Check that folder too, if it matters.
- **`absent` goes with no other question,** and `type: link` and `target` only with each other.

### Checks that do not always apply

`when` runs a check only where a path exists or, with a `target`, only where the path is a link holding it:

```yaml
  - name: scanner
    kind: path
    when: { path: ~/scans }
    items:
      - path: ~/bin/sort-scans
        executable: true
    severity: warn
    remedy: Link the script into place, and mark it executable.
```

Where the condition is not met, the check is "not run": it is counted apart from those that passed, and `--all` names it. Where walkaround cannot tell, the check is reported with its `could-not-tell` severity. The condition's path can have a `label` too. Its `target` is compared as an item's is, but where the link leads does not matter. So a `target` condition on a link that can never match is never met, and its check never runs.

### Severity and remedy

`severity` is `fail`, `warn` or `info`, and only `fail` makes the run fail. `remedy` says what to do. Every item needs both: set them on the check, or on an item to replace the check's.

Either can be one value, or one for each thing that can be found: `missing`, `present`, `wrong-type`, `is-link`, `wrong-target`, `not-executable`, `wrong-mode`, `empty`, `link-leaves` and `could-not-tell`. Where an item's severities differ, `could-not-tell` needs its own.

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
