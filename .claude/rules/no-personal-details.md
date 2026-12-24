# Keep Personal Details Out

This is a public repository. Keep identifying details out of everything published here: code, comments, test fixtures, commit messages, issues, pull requests and comments on them.

## What not to introduce

- Real names and email addresses.
- Paths naming a person or a machine, such as `/home/<user>/…`. Use relative paths or placeholders.
- Machine, host and network names. Say "a Mac" or "a Linux workstation".
- Private or employer project names, and anything describing an employer's systems.
- Credentials of any kind, even invented ones that look real.

The copyright line and normal git authorship are expected. **Example manifests and test fixtures are where this slips:** a manifest describes a real machine, so one copied from real use carries real names. Invent them instead.

## The disclosure sweep

The pre-push hook refuses a push that would publish a term from a private denylist, kept at `${XDG_CONFIG_HOME:-~/.config}/lookout-sweep/patterns` and shared with the [lookout](https://github.com/jakewan/lookout) project, whose sweep this repository runs as a pinned Go tool. **Where that file is missing, the sweep warns and passes,** so a warning means nothing was checked.

The hook never sees text composed for GitHub. Before posting a title, description, comment, issue or squash message, write it to a file and run `just sweep-file <path>`.

A later commit cannot clear a match in an unpushed commit, because the push still publishes the earlier one: rewrite that unpushed commit. A match on a name prints the name, so keep sweep output out of anything public. The sweep finds listed words only, and not in the part of a commit email before the `@`, or in text inside a compressed file, so check the rest by eye.
