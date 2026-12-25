# walkaround

A command-line tool that will check a machine against a list you write, and show you what needs attention.

Before a flight, a pilot walks around the aircraft with a checklist: look at everything on it, touch nothing. walkaround is meant to do that for a workstation. You describe what a healthy machine looks like in a manifest, and it tells you where yours differs.

**It checks nothing yet.** The project is at its very start: what exists is the tooling the rest will be built on.

[docs/vision.md](docs/vision.md) describes what it is to become, what will make it safe to run, and what is still open.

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
