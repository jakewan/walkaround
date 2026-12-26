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
		`"summary":{"checks":2,"could-not-tell":0,"ok":1,"problem":1},"version":1}`
	if string(compact) != want {
		t.Errorf("got\n%s\nwant\n%s", compact, want)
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
	item := func(fields string) string {
		return "checks:\n  - name: one\n    kind: path\n    severity: fail\n    remedy: Fix it.\n    items:\n      - " + fields + "\n"
	}
	manifests := map[string]string{
		"a labeled path":           item("{path: ~/" + secret + ", label: a key}"),
		"a link's target":          item("{path: ~/link}"),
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
