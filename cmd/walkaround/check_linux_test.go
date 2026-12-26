package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// home is a temporary home directory to check.
type home struct {
	t   *testing.T
	dir string
}

func newHome(t *testing.T) home {
	t.Helper()
	return home{t: t, dir: t.TempDir()}
}

func (h home) file(name, content string, mode os.FileMode) string {
	h.t.Helper()
	path := filepath.Join(h.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		h.t.Fatal(err)
	}
	return path
}

func (h home) manifest(content string) {
	h.t.Helper()
	h.file(".config/walkaround/manifest.yml", content, 0o644)
}

func (h home) check(args ...string) (code int, stdout, stderr string) {
	h.t.Helper()
	var out, errOut bytes.Buffer
	code = run(h.t.Context(), append([]string{"check"}, args...), environment{home: h.dir}, nil, &out, &errOut)
	return code, out.String(), errOut.String()
}

const twoChecks = `
checks:
  - name: shell
    group: terminal
    kind: path
    items:
      - path: ~/.zshrc
    severity: fail
    remedy: Restore the shell settings.
  - name: tools
    kind: path
    items:
      - path: ~/bin/tool
        executable: true
    severity: warn
    remedy: Install the tool.
`

func TestCheckShowsOnlyWhatNeedsAttention(t *testing.T) {
	h := newHome(t)
	h.manifest(twoChecks)
	h.file("bin/tool", "", 0o755)

	code, stdout, stderr := h.check()
	const want = `FAIL  shell
      ~/.zshrc is missing
      → Restore the shell settings.

1 of 2 checks needs attention. 1 passed.
`
	if code != 1 || stdout != want || stderr != "" {
		t.Errorf("status %d, stdout:\n%s\nstderr: %s", code, stdout, stderr)
	}
}

func TestCheckStatusFollowsSeverity(t *testing.T) {
	h := newHome(t)
	h.manifest(twoChecks)
	h.file(".zshrc", "", 0o644)
	h.file("bin/tool", "", 0o644)

	code, stdout, _ := h.check()
	if code != 0 || !strings.Contains(stdout, "WARN  tools\n      ~/bin/tool is not executable\n") {
		t.Errorf("a warning: status %d, stdout:\n%s", code, stdout)
	}
	h.file("bin/tool", "", 0o755)
	if err := os.Chmod(filepath.Join(h.dir, "bin/tool"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, stdout, _ = h.check(); code != 0 || stdout != "All 2 checks passed.\n" {
		t.Errorf("healthy: status %d, stdout:\n%s", code, stdout)
	}
	if code, stdout, _ = h.check("--all"); code != 0 || stdout != "OK    shell\nOK    tools\n\nAll 2 checks passed.\n" {
		t.Errorf("healthy, with --all: status %d, stdout:\n%s", code, stdout)
	}
}

func TestCheckRunsWhatItIsAsked(t *testing.T) {
	h := newHome(t)
	h.manifest(twoChecks)
	tests := []struct {
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{args: []string{"tools"}, wantStdout: "WARN  tools\n"},
		{args: []string{"terminal"}, wantCode: 1, wantStdout: "1 of 1 check needs attention"},
		{args: []string{"shell", "terminal", "tools"}, wantCode: 1, wantStdout: "2 of 2 checks need attention"},
		{args: []string{"--", "tools"}, wantStdout: "WARN  tools\n"},
		{args: []string{"shel"}, wantCode: 2, wantStderr: `no check or group is named "shel"`},
		{args: []string{"--help"}, wantStdout: "changes nothing on the machine"},
		{args: []string{"--json", "tools", "--help"}, wantStdout: "changes nothing on the machine"},
		{args: []string{"--", "--help"}, wantCode: 2, wantStderr: `no check or group is named "--help"`},
		{args: []string{"--al"}, wantCode: 2, wantStderr: `"--al"`},
		{args: []string{"--manifest"}, wantCode: 2, wantStderr: "--manifest needs a file"},
		{args: []string{"--manifest", filepath.Join(h.dir, "nope")}, wantCode: 2, wantStderr: "the manifest could not be read: nothing is there"},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			code, stdout, stderr := h.check(tt.args...)
			if code != tt.wantCode {
				t.Errorf("status %d, want %d", code, tt.wantCode)
			}
			expectOutput(t, "stdout", stdout, tt.wantStdout)
			expectOutput(t, "stderr", stderr, tt.wantStderr)
		})
	}
}

func TestCheckFindsItsManifest(t *testing.T) {
	h := newHome(t)
	elsewhere := h.file("elsewhere/walkaround/manifest.yml", twoChecks, 0o644)
	checkIn := func(env environment, args ...string) (int, string) {
		var out, errOut bytes.Buffer
		return run(t.Context(), append([]string{"check"}, args...), env, nil, &out, &errOut), errOut.String()
	}

	if code, stderr := checkIn(environment{home: h.dir}); code != 2 || !strings.Contains(stderr, "the default manifest could not be read") {
		t.Errorf("no default: status %d, %s", code, stderr)
	}
	if code, stderr := checkIn(environment{home: h.dir, config: filepath.Join(h.dir, "elsewhere")}); code != 1 {
		t.Errorf("named by XDG_CONFIG_HOME: status %d, %s", code, stderr)
	}
	// The base directory specification says to ignore a relative one.
	if code, stderr := checkIn(environment{home: h.dir, config: "elsewhere"}); code != 2 {
		t.Errorf("a relative XDG_CONFIG_HOME: status %d, %s", code, stderr)
	}
	if code, stderr := checkIn(environment{}); code != 2 || !strings.Contains(stderr, "HOME") {
		t.Errorf("no home: status %d, %s", code, stderr)
	}
	for _, args := range [][]string{{"--manifest", elsewhere}, {"--manifest=" + elsewhere}} {
		if code, stderr := checkIn(environment{home: h.dir}, args...); code != 1 {
			t.Errorf("%v: status %d, %s", args, code, stderr)
		}
	}
	t.Chdir(filepath.Join(h.dir, "elsewhere"))
	if code, stderr := checkIn(environment{home: h.dir}, "--manifest", "walkaround/manifest.yml"); code != 1 {
		t.Errorf("a relative file: status %d, %s", code, stderr)
	}
	if code, stdout := checkIn(environment{}, "--manifest", elsewhere); code != 1 {
		t.Errorf("no home, manifest given: status %d, %s", code, stdout)
	}
}

func TestCheckJSON(t *testing.T) {
	h := newHome(t)
	h.manifest(strings.Replace(twoChecks, "- path: ~/.zshrc", "- path: ~/.zshrc\n        label: the shell settings", 1))
	h.file("bin/tool", "", 0o755)

	code, stdout, stderr := h.check("--json")
	if code != 1 || stderr != "" {
		t.Fatalf("status %d, stderr %s", code, stderr)
	}
	var got any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	compact, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"checks":[` +
		`{"findings":[{"code":"missing","remedy":"Restore the shell settings.","says":"is missing","severity":"fail","subject":"the shell settings"}],` +
		`"group":"terminal","name":"shell","severity":"fail","state":"problem"},` +
		`{"findings":[],"name":"tools","state":"ok"}],` +
		`"summary":{"checks":2,"could-not-tell":0,"not-run":0,"ok":1,"problem":1},"version":2}`
	if string(compact) != want {
		t.Errorf("got\n%s\nwant\n%s", compact, want)
	}
}

func (h home) dirs(names ...string) {
	h.t.Helper()
	for _, name := range names {
		if err := os.MkdirAll(filepath.Join(h.dir, name), 0o755); err != nil {
			h.t.Fatal(err)
		}
	}
}

// link makes a link holding target, where ~/ stands for this home.
func (h home) link(target, name string) {
	h.t.Helper()
	path := filepath.Join(h.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if rest, fromHome := strings.CutPrefix(target, "~/"); fromHome {
		target = filepath.Join(h.dir, rest)
	}
	if err := os.Symlink(target, path); err != nil {
		h.t.Fatal(err)
	}
}

// oneItem is a manifest with a single item, where every finding is a failure.
func oneItem(fields string) string {
	return "checks:\n  - name: one\n    kind: path\n    severity: fail\n    remedy: Fix it.\n    items:\n      - " + fields + "\n"
}

// codes has the code that goes with each thing an item can be found to be, by
// words that only it uses.
var codes = map[string]string{
	"is missing":                        "missing",
	"is there but should not be":        "present",
	"is a link":                         "is-link",
	"is not a ":                         "wrong-type",
	"does not hold the expected target": "wrong-target",
	"is not executable":                 "not-executable",
	"has mode ":                         "wrong-mode",
	"outside the folder":                "link-leaves",
	"could not be checked":              "could-not-tell",
}

// expectCodes wants the JSON to give each finding the code its words go with. The
// code is what picks its severity and remedy.
func expectCodes(t *testing.T, h home) {
	t.Helper()
	_, stdout, _ := h.check("--json")
	var got struct {
		Checks []struct {
			Findings []struct{ Code, Says string }
		}
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	for _, c := range got.Checks {
		for _, f := range c.Findings {
			var want []string
			for words, code := range codes {
				if strings.Contains(f.Says, words) {
					want = append(want, code)
				}
			}
			if len(want) != 1 || f.Code != want[0] {
				t.Errorf("%q has the code %s, want %q", f.Says, f.Code, want)
			}
		}
	}
}

// expectItem wants the item to be found with each of want, in order, or to pass
// where there are none.
func expectItem(t *testing.T, h home, fields string, want ...string) {
	t.Helper()
	h.t = t
	h.manifest(oneItem(fields))
	code, stdout, stderr := h.check()
	wantCode, shown := 0, "The check passed.\n"
	if len(want) > 0 {
		wantCode = 1
		shown = "FAIL  one\n"
		for _, line := range want {
			shown += "      " + line + "\n"
		}
		shown += "      → Fix it.\n\n1 of 1 check needs attention.\n"
	}
	if code != wantCode || stdout != shown {
		t.Errorf("%s: status %d, %s\ngot:\n%s\nwant:\n%s", fields, code, stderr, stdout, shown)
		return
	}
	expectCodes(t, h)
}

func TestCheckAsksAboutTheNameItself(t *testing.T) {
	h := newHome(t)
	h.file("file", "", 0o644)
	h.dirs("folder")
	h.link("~/file", "to-file")
	h.link("~/folder", "to-folder")
	h.link("file", "relative")
	h.link("~/gone", "broken")
	h.link("~/to-file", "to-link")
	h.link("/proc/version", "elsewhere")

	const elsewhere = "could not be checked: it is not on a filesystem known to be local"
	tests := []struct {
		fields string
		want   string
	}{
		{fields: "{path: ~/gone, absent: true}"},
		{fields: "{path: ~/gone/deeper, absent: true}"},
		{fields: "{path: ~/file, absent: true}", want: "~/file is there but should not be"},
		{fields: "{path: ~/broken, absent: true}", want: "~/broken is there but should not be"},
		{fields: "{path: ~/elsewhere, absent: true}", want: "~/elsewhere is there but should not be"},

		{fields: "{path: ~/folder, type: directory, not-a-link: true}"},
		{fields: "{path: ~/file, not-a-link: true}"},
		{fields: "{path: ~/to-folder, type: directory}"},
		{fields: "{path: ~/to-folder, type: directory, not-a-link: true}", want: "~/to-folder is a link"},
		{fields: "{path: ~/broken, not-a-link: true}", want: "~/broken is a link"},
		{fields: "{path: ~/elsewhere, not-a-link: true}", want: "~/elsewhere is a link"},
		{fields: "{path: ~/file, type: directory, not-a-link: true}", want: "~/file is not a directory"},
		{fields: "{path: ~/gone, not-a-link: true}", want: "~/gone is missing"},

		{fields: "{path: ~/to-file, type: link}"},
		{fields: "{path: ~/file, type: link}", want: "~/file is not a link"},
		{fields: "{path: ~/broken, type: link}", want: "~/broken is missing"},
		{fields: "{path: ~/gone, type: link}", want: "~/gone is missing"},
		{fields: "{path: ~/elsewhere, type: link}", want: "~/elsewhere " + elsewhere},

		{fields: "{path: ~/to-file, target: ~/file}"},
		{fields: "{path: ~/to-link, target: ~/to-file}"},
		{fields: "{path: ~/to-link, target: ~/file}", want: "~/to-link does not hold the expected target"},
		{fields: "{path: ~/relative, target: ~/file}", want: "~/relative does not hold the expected target"},
		{fields: "{path: ~/file, target: ~/file}", want: "~/file is not a link"},
		{fields: "{path: ~/broken, target: ~/gone}", want: "~/broken is missing"},
		{fields: "{path: ~/broken, target: ~/file}", want: "~/broken does not hold the expected target"},
		{fields: "{path: ~/elsewhere, target: ~/file}", want: "~/elsewhere does not hold the expected target"},
		{fields: "{path: ~/elsewhere, target: /proc/version}", want: "~/elsewhere " + elsewhere},
	}
	for _, tt := range tests {
		t.Run(tt.fields, func(t *testing.T) {
			if tt.want == "" {
				expectItem(t, h, tt.fields)
				return
			}
			expectItem(t, h, tt.fields, tt.want)
		})
	}

	// The home directory is compared as text here, not only walked.
	h.dir += "/"
	t.Run("a home written with a slash at the end", func(t *testing.T) {
		expectItem(t, h, "{path: ~/to-file, target: ~/file}")
	})
}

func TestCheckAsksForAMode(t *testing.T) {
	h := newHome(t)
	set := func(name string, mode uint32) {
		h.file(name, "", 0o600)
		// os.Chmod has its own spelling for the sticky bit.
		if err := syscall.Chmod(filepath.Join(h.dir, name), mode); err != nil {
			t.Fatal(err)
		}
	}
	set("key", 0o600)
	set("open", 0o644)
	set("sticky", 0o1600)
	set("none", 0)
	h.link("~/key", "to-key")

	expectItem(t, h, `{path: ~/key, mode: "0600"}`)
	expectItem(t, h, `{path: ~/to-key, mode: "0600"}`)
	expectItem(t, h, `{path: ~/none, mode: "0000"}`)
	expectItem(t, h, `{path: ~/open, mode: "0600"}`, "~/open has mode 0644, not 0600")
	expectItem(t, h, `{path: ~/sticky, mode: "0600"}`, "~/sticky has mode 1600, not 0600")
	expectItem(t, h, `{path: ~/key, executable: true, mode: "0700"}`, "~/key is not executable", "~/key has mode 0600, not 0700")
}

// A mild finding must not hide a severe one about the same path.
func TestCheckAnswersEveryQuestion(t *testing.T) {
	h := newHome(t)
	h.file("tool", "", 0o644)
	h.manifest(oneItem(`{path: ~/tool, executable: true, mode: "0755", severity: {missing: warn, wrong-type: warn, not-executable: warn, wrong-mode: fail, could-not-tell: warn}}`))
	code, stdout, _ := h.check()
	const want = "FAIL  one\n      ~/tool is not executable (warn)\n      ~/tool has mode 0644, not 0755\n"
	if code != 1 || !strings.HasPrefix(stdout, want) {
		t.Errorf("status %d, stdout:\n%s", code, stdout)
	}
}

const (
	oneLeaves = "has 1 link that leads outside the folder it must stay in"
	twoLeave  = "has 2 links that lead outside the folder they must stay in"
)

func TestCheckFindsLinksThatLeave(t *testing.T) {
	tests := []struct {
		name  string
		links map[string]string
		want  string
	}{
		{name: "no links"},
		{name: "a link within the tree", links: map[string]string{"repo/tree/a": "sub/file"}},
		{name: "a link to elsewhere in the repository", links: map[string]string{"repo/tree/sub/a": "../../shared"}},
		{name: "an absolute link back in", links: map[string]string{"repo/tree/a": "~/repo/shared"}},
		{name: "a relative link out and back in", links: map[string]string{"repo/tree/a": "../../repo/shared"}},
		{name: "a link to the repository itself", links: map[string]string{"repo/tree/a": "../"}},
		{name: "a broken link within", links: map[string]string{"repo/tree/a": "gone"}},
		{name: "a link up and out", links: map[string]string{"repo/tree/a": "../../outside"}, want: oneLeaves},
		{name: "a link to the folder above the repository", links: map[string]string{"repo/tree/a": "../.."}, want: oneLeaves},
		{name: "a link to the root", links: map[string]string{"repo/tree/a": "/"}, want: oneLeaves},
		{name: "a broken link out", links: map[string]string{"repo/tree/a": "~/gone"}, want: oneLeaves},
		{name: "a name that only starts the same", links: map[string]string{"repo/tree/a": "~/repository"}, want: oneLeaves},
		{name: "out and back in by another way", links: map[string]string{"side": "~/repo", "repo/tree/a": "~/side/shared"}, want: oneLeaves},
		{name: "a link through one that leaves", links: map[string]string{"repo/hop": "~/outside", "repo/tree/a": "../hop"}, want: oneLeaves},
		{name: "two in different folders", links: map[string]string{"repo/tree/a": "~/outside", "repo/tree/sub/deep/b": "/etc"}, want: twoLeave},
		{name: "a link out that is hidden", links: map[string]string{"repo/tree/.a": "~/outside"}, want: oneLeaves},
		// Both go up and down again from the same folder, so one that disturbed
		// what the walk holds would send the other astray.
		{name: "links beside each other", links: map[string]string{"repo/tree/sub/a": "../../shared", "repo/tree/sub/b": "../sub/file", "repo/tree/sub/c": "../../tree/sub/deep"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHome(t)
			h.file("repo/tree/sub/file", "", 0o644)
			h.dirs("repo/tree/sub/deep", "repo/shared", "outside", "repository")
			for name, target := range tt.links {
				h.link(target, name)
			}
			const fields = "{path: ~/repo/tree, links-stay-in: ~/repo}"
			if tt.want == "" {
				expectItem(t, h, fields)
				return
			}
			expectItem(t, h, fields, "~/repo/tree "+tt.want)
		})
	}
}

// What leads to the repository, or to the tree in it, can be a link too.
func TestCheckFollowsItsOwnPathToATree(t *testing.T) {
	const fields = "{path: ~/repo/tree, links-stay-in: ~/repo}"
	start := func(t *testing.T) home {
		h := newHome(t)
		h.dirs("real/tree", "real/shared", "outside")
		h.link("~/real", "repo")
		return h
	}
	t.Run("the repository is a link", func(t *testing.T) {
		h := start(t)
		h.link("~/repo/shared", "real/tree/by-its-link")
		h.link("~/real/shared", "real/tree/by-its-place")
		expectItem(t, h, fields)
		h.link("~/outside", "real/tree/out")
		expectItem(t, h, fields, "~/repo/tree "+oneLeaves)
	})
	t.Run("the tree is a link out, to somewhere with no links", func(t *testing.T) {
		h := start(t)
		h.link("~/outside", "real/away")
		expectItem(t, h, "{path: ~/repo/away, links-stay-in: ~/repo}", "~/repo/away "+oneLeaves)
	})
	t.Run("the tree is an absolute link back in", func(t *testing.T) {
		h := start(t)
		h.link("~/repo/tree", "real/again")
		expectItem(t, h, "{path: ~/repo/again, links-stay-in: ~/repo}")
		h.link("~/outside", "real/tree/out")
		expectItem(t, h, "{path: ~/repo/again, links-stay-in: ~/repo}", "~/repo/again "+oneLeaves)
	})
	t.Run("the repository is the tree", func(t *testing.T) {
		h := start(t)
		h.link("~/repo/shared", "real/tree/in")
		expectItem(t, h, "{path: ~/repo, links-stay-in: ~/repo}")
		expectItem(t, h, "{path: ~/repo, links-stay-in: ~/repo, not-a-link: true}", "~/repo is a link")
	})
	t.Run("the tree is a file", func(t *testing.T) {
		h := start(t)
		h.file("real/file", "", 0o644)
		expectItem(t, h, "{path: ~/repo/file, links-stay-in: ~/repo}", "~/repo/file is not a directory")
	})
	t.Run("there is no repository", func(t *testing.T) {
		expectItem(t, newHome(t), fields, "~/repo/tree is missing")
	})
}

// Part of a tree that can't be read can hide a link that leaves.
func TestCheckNeverPassesATreeItCouldNotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may look anywhere")
	}
	const fields = "{path: ~/repo/tree, links-stay-in: ~/repo}"
	const denied = "~/repo/tree could not be checked in full: permission was denied"
	h := newHome(t)
	h.dirs("repo/tree/closed", "outside")
	closed := filepath.Join(h.dir, "repo/tree/closed")
	t.Cleanup(func() {
		if err := os.Chmod(closed, 0o755); err != nil {
			t.Error(err)
		}
	})
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	expectItem(t, h, fields, denied)
	h.link("~/outside", "repo/tree/z")
	expectItem(t, h, fields, "~/repo/tree has at least 1 link that leads outside the folder it must stay in", denied)

	h = newHome(t)
	h.link("loop", "repo/tree/loop")
	expectItem(t, h, fields, "~/repo/tree could not be checked in full: too many links lead to it")
}

// conditional is a manifest whose one check would fail if it ran.
func conditional(when string) string {
	return strings.Replace(oneItem("{path: ~/helper, executable: true}"), "    kind: path\n", "    kind: path\n    when: "+when+"\n", 1)
}

func TestCheckRunsOnlyWhereItsConditionIsMet(t *testing.T) {
	h := newHome(t)
	h.file("helper", "", 0o644)
	h.dirs("there")
	h.link("~/there", "link")
	h.link("there", "relative")
	h.link("~/gone", "broken")
	h.link("/proc/version", "elsewhere")

	const (
		ran    = "FAIL  one\n      ~/helper is not executable\n      → Fix it.\n\n1 of 1 check needs attention.\n"
		notRun = "The check was not run, because its condition is not met.\n"
		denied = "FAIL  one\n      %s decides whether this check runs, and could not be checked: it is not on a filesystem known to be local\n      → Fix it.\n\n1 of 1 check needs attention.\n"
	)
	tests := []struct {
		when string
		want string
	}{
		{when: "{path: ~/there}", want: ran},
		{when: "{path: ~/link}", want: ran},
		{when: "{path: ~/gone}", want: notRun},
		{when: "{path: ~/broken}", want: notRun},
		{when: "{path: ~/elsewhere}", want: strings.Replace(denied, "%s", "~/elsewhere", 1)},
		{when: "{path: ~/elsewhere, label: the marker}", want: strings.Replace(denied, "%s", "the marker", 1)},
		{when: "{path: ~/link, target: ~/there}", want: ran},
		{when: "{path: ~/broken, target: ~/gone}", want: ran},
		{when: "{path: ~/elsewhere, target: /proc/version}", want: ran},
		{when: "{path: ~/link, target: ~/gone}", want: notRun},
		{when: "{path: ~/relative, target: ~/there}", want: notRun},
		{when: "{path: ~/there, target: ~/there}", want: notRun},
		{when: "{path: ~/gone, target: ~/there}", want: notRun},
	}
	for _, tt := range tests {
		t.Run(tt.when, func(t *testing.T) {
			h := h
			h.t = t
			h.manifest(conditional(tt.when))
			wantCode := 1
			if tt.want == notRun {
				wantCode = 0
			}
			if code, stdout, stderr := h.check("one"); code != wantCode || stdout != tt.want {
				t.Errorf("status %d, %s\ngot:\n%s\nwant:\n%s", code, stderr, stdout, tt.want)
			}
		})
	}

	h.dir += "/"
	h.manifest(conditional("{path: ~/link, target: ~/there}"))
	if _, stdout, _ := h.check(); stdout != ran {
		t.Errorf("a home written with a slash at the end:\n%s", stdout)
	}
}

// A check that was not run says nothing about the machine, so nothing may count
// it as one that passed.
func TestCheckCountsWhatWasNotRunApart(t *testing.T) {
	h := newHome(t)
	h.file("bin/tool", "", 0o755)
	h.manifest(strings.Replace(twoChecks, "    group: terminal\n", "    group: terminal\n    when: { path: ~/gone }\n", 1))
	if code, stdout, _ := h.check(); code != 0 || stdout != "1 of 2 checks passed. 1 was not run.\n" {
		t.Errorf("status %d, stdout:\n%s", code, stdout)
	}
	if code, stdout, _ := h.check("--all"); code != 0 || stdout != "OK    tools\n-     shell (not run)\n\n1 of 2 checks passed. 1 was not run.\n" {
		t.Errorf("with --all: status %d, stdout:\n%s", code, stdout)
	}
	code, stdout, _ := h.check("--json")
	var got struct {
		Version int
		Summary map[string]int
		Checks  []map[string]any
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	if code != 0 || got.Version != 2 || got.Summary["checks"] != 2 || got.Summary["ok"] != 1 || got.Summary["not-run"] != 1 || len(got.Checks) != 2 {
		t.Fatalf("status %d, stdout:\n%s", code, stdout)
	}
	for _, c := range got.Checks {
		_, severe := c["severity"]
		if c["name"] == "shell" && (c["state"] != "not-run" || severe) {
			t.Errorf("the check that was not run is %v", c)
		}
	}
}

// Nothing the tool reads or is started with may reach its output, apart from
// what the manifest means to be shown.
func TestCheckKeepsSecrets(t *testing.T) {
	const secret = "hunter2"
	h := newHome(t)
	h.dir = filepath.Join(h.dir, secret)
	h.file("folder/"+secret, secret, 0o644)
	if err := os.Symlink("/"+secret, filepath.Join(h.dir, "link")); err != nil {
		t.Fatal(err)
	}
	h.link("/"+secret, "tree/"+secret)
	item := oneItem
	h.file("helper", "", 0o644)
	h.link("/proc/"+secret, secret)
	elsewhere := func(when string) string {
		return conditional(strings.Replace(when, "~/away", "~/"+secret, 1))
	}
	manifests := map[string]string{
		"a labeled path":           item("{path: ~/" + secret + ", label: a key}"),
		"a link's target":          item("{path: ~/link}"),
		"a wrong target":           item("{path: ~/link, target: /elsewhere}"),
		"an expected target":       item("{path: ~/link, target: /" + secret + "/x}"),
		"a target that is right":   item("{path: ~/link, target: /" + secret + "}"),
		"a target with no meaning": item("{path: ~/link, target: " + secret + "}"),
		"a link that is a problem": item("{path: ~/link, absent: true}"),
		"a folder to stay in":      item("{path: ~/folder, links-stay-in: "+h.dir+"}") + "      - {path: ~/gone}\n",
		"a tree that is left":      item("{path: " + h.dir + "/tree, label: a tree, links-stay-in: " + h.dir + "/tree}"),
		"a folder it is not in":    item("{path: ~/folder, links-stay-in: ~/" + secret + "}"),
		"a condition's path":       elsewhere("{path: ~/away, label: the marker}"),
		"a condition's target":     conditional("{path: ~/link, target: /" + secret + "}"),
		"a condition's bad target": conditional("{path: ~/link, target: " + secret + "}"),
		"a mode with no meaning":   item("{path: ~/link, mode: " + secret + "}"),
		"a name in a folder":       item("{path: ~/folder, not-empty: true}") + "      - {path: ~/gone}\n",
		"a value with no meaning":  item("{path: ~/x, type: " + secret + "}"),
		"a field with no meaning":  item("{path: ~/x, " + secret + ": 1}"),
		"text that is not YAML":    "password: \"" + secret + "\n",
		"text that is not a list":  secret,
		"an anchor":                "checks: &" + secret + " []\n",
		"an alias to nothing":      "checks: *" + secret + "\n",
		"a repeated field":         "checks: []\n" + secret + ": 1\n" + secret + ": 2\n",
		"a severity with no sense": strings.Replace(item("{path: ~/x}"), "severity: fail", "severity: "+secret, 1),
	}
	for name, content := range manifests {
		for _, args := range [][]string{{"--all"}, {"--json"}} {
			t.Run(name+" "+args[0], func(t *testing.T) {
				h := h
				h.t = t
				h.manifest(content)
				code, stdout, stderr := h.check(args...)
				if code == 0 {
					t.Error("status 0: the case found nothing wrong, so it shows nothing")
				}
				if strings.Contains(stdout+stderr, secret) {
					t.Errorf("the secret was shown:\n%s%s", stdout, stderr)
				}
			})
		}
	}
}

// Where the default manifest is, or where the tool was started, can say
// something the environment was meant to keep.
func TestCheckKeepsWhereItLookedSecret(t *testing.T) {
	const secret = "hunter2"
	dir := filepath.Join(t.TempDir(), secret)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	for _, args := range [][]string{{"check"}, {"check", "--json"}, {"check", "--manifest", "gone.yml"}} {
		var stdout, stderr bytes.Buffer
		code := run(t.Context(), args, environment{home: dir, config: dir}, nil, &stdout, &stderr)
		if code != exitUsage || stderr.Len() == 0 {
			t.Errorf("%v: status %d, stderr %q", args, code, stderr.String())
		}
		if strings.Contains(stdout.String()+stderr.String(), secret) {
			t.Errorf("%v: the secret was shown:\n%s%s", args, stdout.String(), stderr.String())
		}
	}
}

// The YAML library parses anything shaped like a date, and for one with an
// offset Go opens the time zone file $TZ names. A pipe there shows it, by never answering.
func TestCheckOpensNoTimeZone(t *testing.T) {
	h := newHome(t)
	binary := filepath.Join(h.dir, "walkaround")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	pipe := filepath.Join(h.dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	h.manifest("checks: 2001-12-14T21:59:43-05:00\n")

	cmd := exec.CommandContext(t.Context(), binary, "check")
	cmd.Env = []string{"HOME=" + h.dir, "TZ=" + pipe}
	cmd.Cancel = func() error { return cmd.Process.Kill() }
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != exitUsage {
			t.Errorf("ended with %v, want status %d", err, exitUsage)
		}
	case <-time.After(3 * time.Second):
		if err := cmd.Process.Kill(); err != nil {
			t.Error(err)
		}
		t.Errorf("it opened the file $TZ names, and ended only when killed: %v", <-done)
	}
}

// The first thing a reader copies has to work.
func TestReadmeExampleIsWhatHappens(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(readme), "```yaml\n")
	example, rest, _ := strings.Cut(rest, "```\n")
	_, rest, _ = strings.Cut(rest, "$ walkaround check\n")
	shown, _, _ := strings.Cut(rest, "```\n")

	h := newHome(t)
	h.manifest(example)
	h.file("bin/sort-scans", "", 0o755)
	code, stdout, stderr := h.check()
	if shown == "" || code != exitFailed || stdout != shown {
		t.Errorf("status %d, %s\ngot:\n%s\nthe README shows:\n%s", code, stderr, stdout, shown)
	}
}
