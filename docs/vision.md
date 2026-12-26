# walkaround — Vision

What walkaround is for, the decisions already made about it, and the questions still open. Read it before changing what walkaround reads, runs, accepts or prints. A change that departs from it updates it in the same pull request.

**This describes what walkaround is to become.** The [README](../README.md) says what it does today. A method that needs a trial before code relies on it says so.

## Purpose

Anyone can declare what a healthy machine looks like and get a short, trustworthy answer about whether theirs is.

A health check usually starts as a shell script, and a script that grows tends to go wrong in the same ways:

- **It is all-or-nothing.** There is no way to ask about one thing.
- **Its output buries the problem.** Every passing check prints, so a failure is one line among many.
- **Its safety cannot be seen.** Whether it changes the machine or prints a secret is answered only by reading all of it, and an AI agent that guesses can get it wrong.
- **It is written again for each platform.**

## Settled decisions

- **Configured by a manifest.** Nothing about any particular machine is built into the tool.
- **Built-in checks plus result files.** The manifest chooses from checks built into the tool. Anything those cannot cover is checked by another program, which writes a [result file](#result-files) the tool reads.
- **Selectable.** One check, or one group, can be run by name.
- **Problems first.** The default output does not make the reader search for what is wrong.
- **Plainly safe for people and agents.** The [safety promise](#the-safety-promise) is a property of the tool, not of the manifest it is given.
- **It judges the machine, not the shell that started it.** Which tools are installed, at which version and from where, must not change with the caller's `PATH`, working directory, activated virtual environment or version manager settings. Only a check or condition that names an environment variable or `PATH` itself answers for the one it was started in. The caller's environment still says where the home directory and the default manifest are.
- **A pinned tool counts as installed only at its pinned version.** Where a version manager pins a version that is not installed, the tool is missing, even if another copy runs. The result says which installer that copy came from, where the tool can tell.
- **"Could not tell" counts as much as the check does.** It takes the severity the check's failure would have, so an important check cannot stop working unnoticed, and a minor one raises no false alarm.

## The safety promise

> Running it changes nothing on the machine, uses no network, and never prints environment values or file contents.

It has two limits:

- **"Changes nothing" leaves out last-read times.** Reading a file, listing a folder or following a link can update the one the system keeps for it.
- **"Uses no network" cannot cover everything.** One gap is a local filesystem on a disk that is itself remote. The system lists it as local, so the tool cannot tell. The other is a network mount placed on top of a listed local one in the instant before the tool crosses into it: the tool notices, but only once it is there.

`--help` makes this promise, and states each part only once something in this repository holds it. What makes it true, or will as the parts it speaks of are built:

- **A manifest can never name a program to run.** Otherwise the tool is only as safe as whoever wrote the manifest.
- **Built-in checks read files and metadata where they can.** Where they cannot, they start only programs on a list compiled into the tool. The form of each command is fixed in the tool too, and changes nothing and reaches no network.
- **Only named values in a command can vary,** such as a service name or a repository path. They come from the manifest or from what the tool reads on the machine, and the tool refuses one that the program could read as an option.
- **Those programs start from trusted paths, with a minimal environment.** A bare name looked up on `PATH` could be a wrapper. Where one reads a repository, as `git` does, that repository's own settings must not be able to make it run something else. How to hold it to that needs a trial.
- **Finding a path stays on the machine, not only reading it.** Looking up a file or following a link can already contact a remote filesystem or trigger an automatic mount. This covers every path: the manifest itself, the paths it names, result files, and whatever a started program reads. [Staying on this machine](#staying-on-this-machine) describes how for the tool's own lookups. For a started program it is an [open question](#what-can-a-started-program-reach).
- **Only ordinary files are read, up to a size limit.** A pipe or a device can hang or react when opened, so the tool holds on to a file and checks it before opening it, as [Staying on this machine](#staying-on-this-machine) describes, and opens it without waiting. Anything else, or a file over the limit, is "could not tell". A systemd drop-in linked to `/dev/null`, the documented way to turn one off, counts as empty and is not opened.
- **A check prints only the fact it is built to report,** such as a version number, never a passage from the file it read. A settings check says whether a value matches, never what it found, since some settings files hold secrets.
- **A parser's message is never passed on.** It can quote the line it failed on, and that line can hold a secret. The tool gives a line number at most, for the manifest too, since it can be pointed at any file. A crash inside a check is caught, and its message is not shown either.
- **Every error is in the tool's own words.** A system's error can carry a path, and the default manifest's path is built from an environment variable. So the tool says "the default manifest could not be read", never where it looked. This and every other rule about what may be shown holds for text, JSON and error output alike.
- **No check runs a program through a version manager's shim.** Asking a tool for its version means running it, and a shim can respond by installing the version that is missing.
- **An environment check reports whether a variable is set,** never its value.
- **A name found on the machine is counted, never shown,** unless the manifest gives it in a field that is shown. A file's name can be private, or written to mislead an agent. So a check can say that two links in a folder point outside it, and the remedy can give the command that lists them.
- **No text from a result file is ever shown.** The manifest supplies every word around its status, counts and times.
- **The tool's own source is held to a list of what it may use:** which packages, which file and system calls, and which environment variables. A list of what is refused would let through a call nobody thought of. It cannot speak for a dependency, so a run is also traced when one is added or moved. That is how it was found that the YAML library parses anything shaped like a date, and that for one with an offset Go opens the time zone file `$TZ` names, which the tool now prevents.
- **The promise is stated in `--help` and held by tests,** so nobody has to read the source to rely on it. The help also says that the output is the tool's own findings plus wording from the manifest, and that the manifest's author is responsible for that wording being safe to share.

### Staying on this machine

**The Linux method has been tried, and the macOS one has not.** With a network share whose server had stopped answering, a plain lookup hung until the server came back, and walkaround answered at once without reaching it. An automatic mount nothing had used yet was still waiting afterwards. macOS needs the same trials before a check relies on its method, and they also have to settle which name a mount is listed under when a directory has two, as `/Users` and `/System/Volumes/Data/Users` do, and whether two encodings of one accented name can hide a match. Until they do, a network mount could go unrecognized there.

The tool reads the list of mounted filesystems first, then walks the path one part at a time, following links itself. Before touching each part, it finds the mounts that part is on. Only filesystem types on a fixed list of local ones pass. A network, FUSE, automatic or unlisted type stops the walk: the check reports that it could not tell, and nothing past that point is looked up.

**It holds on to what it has checked.** Looking a name up a second time can find something else: a filesystem mounted since the list was read, or a device put where a file was. So the tool keeps hold of each folder, looks up the next part only from there, and opens the very file it checked.

- **On Linux,** the list comes from `/proc/self/mountinfo`. `O_PATH` holds a file or folder without opening it, and `openat2` with `RESOLVE_NO_XDEV` refuses to cross into another mount, so the tool crosses only where the list shows a local one, and then reads the list again to check that what it reached is still a local mount. The number the kernel gives a mount is not enough for that, because a new mount can take the number of one that has gone. On a kernel without these, a run refuses the manifest and checks nothing. `O_DIRECTORY` is never added while walking: in the trial `O_PATH` alone left an automatic mount waiting, and the two together set it off.
- **On macOS,** it comes from `getfsstat`, in the mode that does not wait for each filesystem to answer. Whether macOS has an equally safe way to hold a file or folder is for its trial to settle. Until the trial finds one, no file is opened there, the manifest included, so a run refuses the manifest and checks nothing.
- **Mount names are compared ignoring case,** since a filesystem can treat two spellings as one name. Where several mounts match, or are stacked at one place, any that is not local stops the walk.
- **On macOS, a file's contents or a folder's listing can be offloaded to iCloud or another sync provider,** and [Apple documents](https://developer.apple.com/documentation/technotes/tn3150-getting-ready-for-data-less-files) that looking up a file fetches any offloaded folder on the way to it. So each folder is checked for that mark before anything inside it is looked up, and the file itself before it is opened. An offloaded one is "could not tell". Apple also documents a setting that makes a process refuse such downloads, which the tool should use if it can.

Two lookups come before any of this. The tool has to open `/proc` to read the list, and it confirms that what it reached is the kernel's own. And Go's runtime reads a few kernel files under `/proc` and `/sys` as any Go program starts.

**A link has left a folder once following it needs anything outside.** The way that was taken to the folder is known already, so a link may go out and come back by that way, as an absolute link into a repository does. Any other name outside means it has left, and is not looked up, even where it would have led back in.

This has costs:

- A local disk that mounts itself on demand always reads as "could not tell".
- A machine whose home directory is on a network or FUSE filesystem is not supported.
- **A locked encrypted folder can pass as one whose links all stay in.** Without the key, Linux [gives a link's target in encrypted form](https://docs.kernel.org/filesystems/fscrypt.html#without-the-key), which reads as a link that leads nowhere. That breaks the rule that "could not tell" is never shown as healthy. The mark for an encrypted file does not say whether it is locked, so treating every broken link that has it as unreadable would raise false alarms in an unlocked folder. Lifting this needs a way to tell the two apart, tried on a locked folder.
- **overlay is not on the list of local types,** because its layers can be on any other filesystem. The root is checked before any path, so on a system whose root is an overlay, as in most containers, a run refuses the manifest and checks nothing. Looking at where the layers are could lift this, once someone needs it.

## Manifests

A manifest is one YAML file holding everything checked on one machine. By default it is `walkaround/manifest.yml` under `$XDG_CONFIG_HOME`, or under `~/.config` where that is not set.

- **Part of a manifest cannot stand for another part.** YAML's anchors, aliases and merges are refused, so a check reads the same as it runs.
- **It is refused whole or used whole.** A field, kind or value the tool does not know is an error, so an old build refuses a newer manifest instead of ignoring part of it. So is using one name twice, whether for two checks or for a check and a group.
- **Each check has a name, a kind, a severity and a remedy,** and may belong to a group. The kind decides which other fields are allowed.
- **Severity is one of three.** `fail` makes the run fail. `warn` and `info` are shown and do not.
- **Findings can differ.** Where a check can fail in more than one way, each way can have its own severity and remedy. If the severities differ, the manifest must say which one "could not tell" takes.
- **A check can have a condition,** such as a path existing or a program being installed. Where it is not met, the check is not run. Where it cannot be determined, the check is "could not tell", so an unreadable condition never switches a check off unnoticed. A check has at most one until something needs more. A condition that a program is installed looks where installers put programs, not at the caller's `PATH`.

**Everything in a manifest must be safe to paste anywhere, with three exceptions,** because the output can show any of it and output travels.

- **A path can carry a label.** Some real paths hold a name that should stay private, such as a key file named after its machine. The output then shows the label in place of the path, in text and in JSON.
- **A link's expected target is never shown,** and neither is where the link really points.
- **The output never says which folder links must stay in,** only that some lead outside it. The folder is the item's own path or one above it, so a path without a label shows it.

The manifest itself still holds those names, so it belongs somewhere they are acceptable. Names, labels, remedies and other wording are shown as written. Private names outside paths are an [open question](#how-does-a-manifest-name-a-private-service-or-variable).

**Nothing is shared between manifests for now.** Files that include other files can be added later without changing the ones that exist. If they are, each names the files it includes, a missing file or a repeated name is an error, and nothing merges. goss, the closest existing tool, let a later file replace an earlier check of the same name in silence, which its maintainer called a footgun ([goss#743](https://github.com/goss-org/goss/issues/743)), and refused deep merging as hard to debug ([goss#392](https://github.com/goss-org/goss/issues/392)). Ansible tells new projects to avoid its own [merge setting](https://docs.ansible.com/projects/ansible/latest/reference_appendices/config.html).

Other ways to cover several machines were weighed and set aside:

- **One file with conditions on declared labels** is the shortest, but a reader has to filter it by hand, and no part of it can live in another repository.
- **A shared base with overrides** needs merging, and a way to remove a check.
- **A directory of fragments** cannot tell that one is missing.
- **Combining files in another program** leaves everyone else needing that program.

## Output

```
walkaround check [--manifest FILE] [--all] [--json] [NAME...]
```

- **`NAME` is a check or a group.** One the manifest does not have is an error, so a typing mistake never looks like a healthy result.
- **By default,** only what needs attention, each with its remedy, then one line counting the rest, with checks that were not run counted apart from those that passed.
- **With `--all`,** the checks that passed, or were not run, too, by name.
- **With `--json`,** the same results in a versioned format, for agents and other tools.
- **"Could not tell" and "not run" are states of their own,** never shown as healthy.
- **Severity belongs to the result,** so every reader sees the same one. Where it rises with how long a problem has existed, whatever makes the check applies that limit: the tool for a built-in, the writer for a result file. No check in the first stage needs that, so it arrives with the first one that does.
- **Checks run concurrently, each with a time limit,** so one that hangs is reported rather than waited on. A check that runs out of time or crashes is "could not tell", beside anything it had already found. One stuck inside the kernel is reported on time, but can keep the program from exiting.

| Exit status | Means                                                            |
| ----------- | ---------------------------------------------------------------- |
| 0           | Nothing at `fail` severity                                       |
| 1           | At least one check at `fail` severity, "could not tell" included |
| 2           | The command was used wrongly, or the manifest could not be used  |
| 3           | The tool could not finish                                        |

A manifest that is missing, refused, or not safe to read cannot be used.

## Result files

A small versioned format: a status from a fixed list, a short code saying what was found, any counts, how the writer's own run went, when it last succeeded and when it was last tried. The manifest says where the file is, how old it may get, what the check is called, and the wording and remedy for each code and count it may carry.

- **A missing, unreadable or too-old file is a problem, never silence.** This comes before anything the file says. Its age counts from the writer's last success, so a writer that keeps failing does not look fresh, and a time in the future is a problem too.
- **A writer's report about itself can lower a status but never raise it.** The status is what the writer measured, and how well the writer ran is a separate field. So "healthy" from a run that only partly worked is lowered.
- **The words come from the manifest, never the file.** A code or count the manifest does not list is reported as unlisted, without repeating it, and never shows as healthy. So a writer cannot put a secret, a name or an instruction to an agent into the output. The cost is detail: the output can say that two backups are stale, and running the writer itself says which.
- **The manifest needs the writer's conditions too.** The tool sees only that a file is missing, and has to report that. Those conditions never rest on an environment variable, since the writer and the tool can be started from different environments. What a writer covered because of its own environment, its result says by a code or a count.

A result file also lets the tool report on something it must not read. A program allowed to look there does its own checking and hands over only a status and counts.

The tradeoff is freshness. A result is only as recent as the last run of whatever wrote it, and something has to schedule that.

## Order of work

Each stage is planned on its own.

1. **Paths and settings in files,** with manifests, running one check or group by name, and the behavior in [Output](#output). It has three conditions: a path exists, a link has the expected target, and a directory holds at least one directory. Linux comes first, and macOS follows its own trial. Until then, a run on a Mac refuses the manifest and checks nothing.
2. **Everything else that only reads,** installed tools above all, and the condition that a program is installed.
3. **Checks that start a program,** such as `systemctl`.
4. **Result files,** once something writes them.

The number of kinds of check is what to watch. The tool is worth building only while a few kinds cover many checks.

## Alternatives considered

Read against each project's own pages in December 2026, pyinfra's no further than its release page. None was found to offer a manifest that cannot run commands together with severity, remedies and result ages.

- **osquery** is closest on the facts it can gather: files, systemd units, launchd, sysctl and packages, with JSON output. It does not make the safety promise by default. Its [`process_envs`](https://raw.githubusercontent.com/osquery/osquery/master/specs/posix/process_envs.table) table returns environment variables' values and its [`curl`](https://raw.githubusercontent.com/osquery/osquery/master/specs/curl.table) table makes HTTP requests, though [`--enable_tables`](https://osquery.readthedocs.io/en/stable/installation/cli-flags/) can limit it to named tables. Its checks would be SQL, and severity, remedies, problems-first output and result files would all have to be built around it.
- **Cinc Auditor,** the free distribution of Chef InSpec, has the closest report model: an [impact on each check](https://docs.chef.io/inspec/7.3/profiles/controls/), a description that can hold the fix, single checks by name, and JSON. Its checks are Ruby code, and its `command` resource runs anything, with no documented way to turn that off.
- **goss** has YAML checks and runs them concurrently. Its `command` resource has no documented off switch either, its docs show no severity, remedy or result age, and it calls its [macOS build alpha](https://goss.readthedocs.io/en/stable/platforms/).
- **mise doctor** is the model for a declared read-only effect, a suggested fix on each problem and [`--json`](https://mise.jdx.dev/cli/doctor.html). It covers only mise.
- **Set aside:** Ansible's check mode, which a task can opt out of; pytest-testinfra, whose checks are Python; `chezmoi verify`, which checks only its own files; Comtrya, whose README documents no audit mode; and pyinfra, whose deployments are Python.

**What would reopen this:** goss gaining a way to refuse commands along with supported macOS.

## Open questions

### What counts as a trusted path on macOS?

Homebrew's directory usually belongs to the user, so a program there is not at a path only the system can change. Whether macOS's own `git` counts as trusted has not been checked.

**What would settle it:** the first check that needs such a program, and whether its fact can be read another way.

### What can a started program reach?

A program such as `git` can follow paths of its own choosing, through an include in its settings for example, and walkaround cannot check those first.

**What would settle it:** for each program on the list, its documentation and a trial with a repository built to mislead it.

### How does a manifest name a private service or variable?

A label covers a path. A service's name can hold an account name, and a variable's can hold an organization's, and both are shown as written.

**What would settle it:** the first check of either kind. Letting any field that identifies something carry a label is the likely answer.

### What runs the programs that write result files?

Something has to run them often enough, and this tool does not.

**What would settle it:** the first writer.

### What draws the results?

The JSON could feed a dashboard. walkaround does not have to be the thing that draws it.

### Are expressions or plugins ever needed?

Small expressions could judge facts the built-in checks gather. Sandboxed plugins could gather new ones without breaking the safety promise. Plugins that are ordinary programs could not.

**What would settle it:** a real check that fits neither a built-in nor a result file.
