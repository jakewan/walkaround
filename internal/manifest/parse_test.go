package manifest

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	got, err := Parse([]byte(`
checks:
  - name: scripts
    group: recovery
    kind: path
    items:
      - path: ~/a
        executable: true
      - path: /b
        label: the key
        severity: { missing: warn, could-not-tell: fail }
        remedy: >
          Look
          here.
      - path: /
        not-empty: true
    severity: fail
    remedy:
      missing: Get it.
      wrong-type: Replace it.
      not-executable: Mark it.
      empty: Fill it.
      could-not-tell: Look.
`))
	if err != nil {
		t.Fatal(err)
	}
	want := Manifest{Checks: []Check{{
		Name:  "scripts",
		Group: "recovery",
		Items: []Item{
			{Path: "~/a", Type: File, Executable: true, Outcomes: map[Code]Outcome{
				Missing: {Fail, "Get it."}, WrongType: {Fail, "Replace it."}, NotExecutable: {Fail, "Mark it."}, CouldNotTell: {Fail, "Look."},
			}},
			{Path: "/b", Label: "the key", Outcomes: map[Code]Outcome{
				Missing: {Warn, "Look here."}, CouldNotTell: {Fail, "Look here."},
			}},
			{Path: "/", Type: Directory, NotEmpty: true, Outcomes: map[Code]Outcome{
				Missing: {Fail, "Get it."}, WrongType: {Fail, "Replace it."}, Empty: {Fail, "Fill it."}, CouldNotTell: {Fail, "Look."},
			}},
		},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestParseReadsACondition(t *testing.T) {
	for when, want := range map[string]Condition{
		"{ path: ~/a }": {Path: "~/a"},
		"{ path: /a, label: the link, target: ~/b }": {Path: "/a", Label: "the link", Target: "~/b"},
	} {
		m, err := Parse([]byte(manifestWith("when: " + when)))
		if err != nil {
			t.Errorf("%s: %v", when, err)
			continue
		}
		if got := m.Checks[0].When; got == nil || *got != want {
			t.Errorf("%s: got %+v, want %+v", when, got, want)
		}
	}
}

// Every question asked adds what it can find, and nothing else does.
func TestParseGivesEachItemItsCodes(t *testing.T) {
	tests := []struct {
		fields string
		want   []Code
	}{
		{"", []Code{Missing, CouldNotTell}},
		{"absent: true", []Code{Present, CouldNotTell}},
		{"not-a-link: true", []Code{Missing, IsLink, CouldNotTell}},
		{`mode: "0600"`, []Code{Missing, WrongMode, CouldNotTell}},
		{"links-stay-in: ~/a", []Code{Missing, WrongType, LinkLeaves, CouldNotTell}},
		{"type: link", []Code{Missing, WrongType, CouldNotTell}},
		{"target: ~/b", []Code{Missing, WrongType, WrongTarget, CouldNotTell}},
	}
	for _, tt := range tests {
		m, err := Parse([]byte(manifestWith("items: [{ path: ~/a, " + tt.fields + " }]")))
		if err != nil {
			t.Errorf("%s: %v", tt.fields, err)
			continue
		}
		if got := m.Checks[0].Items[0].codes(); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: codes %v, want %v", tt.fields, got, tt.want)
		}
	}
}

func TestCouldNotTellTakesTheOnlySeverityThereIs(t *testing.T) {
	m, err := Parse([]byte(manifestWith("severity: { missing: warn }")))
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Checks[0].Items[0].Outcomes[CouldNotTell].Severity; got != Warn {
		t.Errorf("severity %q, want %q", got, Warn)
	}
}

// manifestWith is a sound manifest with one line put in place of the one that
// sets the same field, or added where none does.
func manifestWith(line string) string {
	lines := []string{
		"checks:",
		"  - name: one",
		"    kind: path",
		"    severity: fail",
		"    remedy: Fix it.",
		"    items: [{ path: ~/a }]",
	}
	field, _, _ := strings.Cut(line, ":")
	for i := range lines[1:] {
		if strings.HasPrefix(lines[i+1][4:], field+":") {
			lines[i+1] = lines[i+1][:4] + line
			return strings.Join(lines, "\n") + "\n"
		}
	}
	return strings.Join(lines, "\n") + "\n    " + line + "\n"
}

// unused is manifestWith where the only item has a severity and remedy of its
// own, so nothing reads the check's.
func unused(line string) string {
	return strings.Replace(manifestWith(line), "path: ~/a", "path: ~/a, severity: warn, remedy: x", 1)
}

func TestParseRefuses(t *testing.T) {
	const second = "\n  - { name: two, kind: path, severity: fail, remedy: x, items: [{ path: /a }]"
	tests := []struct {
		name string
		yaml string
		line int
		want string
	}{
		{name: "nothing at all", want: "empty"},
		{name: "broken YAML", yaml: "checks:\n  - a\n b: [", line: 2, want: "not valid YAML"},
		{name: "a second document", yaml: manifestWith("group: g") + "---\nchecks: []\n", line: 8, want: "one YAML document"},
		{name: "a second document that is not YAML", yaml: manifestWith("group: g") + "---\na: b\nc: [\n", line: 10, want: "one YAML document"},
		{name: "a path that ends in a line break", yaml: manifestWith(`items: [{ path: "/a\n" }]`), line: 6, want: "one line"},
		{name: "a path in a block", yaml: manifestWith("items:\n      - path: |\n          /a"), line: 7, want: "one line"},
		{name: "a remedy that ends in a quoted line break", yaml: manifestWith(`remedy: "a\n"`), line: 5, want: "one line"},
		{name: "something else entirely", yaml: "- a\n", line: 1, want: "set of fields"},
		{name: "no checks", yaml: "checks: []\n", line: 1, want: "something in it"},
		{name: "no list of checks", yaml: "{}\n", line: 1, want: "checks is missing"},
		{name: "an unknown field", yaml: manifestWith("command: ls"), line: 7, want: "no such field"},
		{name: "a repeated field", yaml: manifestWith("group: a") + "    group: b\n", line: 8, want: "given twice"},
		{name: "an unknown kind", yaml: manifestWith("kind: command"), line: 3, want: "kind must be path"},
		{name: "no name", yaml: strings.Replace(manifestWith("group: g"), "name: one", "group: h", 1), want: "given twice"},
		{name: "a name that looks like an argument", yaml: manifestWith("name: --all"), line: 2, want: "starting with a letter"},
		{name: "a name that is a number", yaml: manifestWith("name: 12"), line: 2, want: "must be text"},
		{name: "a repeated name", yaml: manifestWith("group: g") + strings.Replace(second, "two", "one", 1) + " }\n", line: 9, want: "two checks"},
		{name: "a group named after an earlier check", yaml: manifestWith("group: g") + second + ", group: one }\n", line: 9, want: "same name"},
		{name: "a check named after an earlier group", yaml: manifestWith("group: two") + second + " }\n", line: 9, want: "same name"},
		{name: "a check in a group of its own name", yaml: manifestWith("group: one"), line: 2, want: "same name"},
		{name: "an anchor", yaml: manifestWith("remedy: &r Fix it."), line: 5, want: "anchors"},
		{name: "a merge", yaml: manifestWith("<<: { group: g }"), line: 7, want: "merges"},
		{name: "no items", yaml: manifestWith("items: []"), line: 6, want: "something in it"},
		{name: "a relative path", yaml: manifestWith("items: [{ path: a }]"), line: 6, want: "must start with /"},
		{name: "a path that goes back up", yaml: manifestWith("items: [{ path: ~/../a }]"), line: 6, want: `".."`},
		{name: "a path with an empty part", yaml: manifestWith("items: [{ path: /a//b }]"), line: 6, want: "empty"},
		{name: "a path that ends in a slash", yaml: manifestWith("items: [{ path: /a/ }]"), line: 6, want: "empty"},
		{name: "another user's home", yaml: manifestWith("items: [{ path: ~other/a }]"), line: 6, want: "must start with /"},
		{name: "an unknown type", yaml: manifestWith("items: [{ path: /a, type: pipe }]"), line: 6, want: "file or directory or link"},
		{name: "something absent that is also asked about", yaml: manifestWith("items: [{ path: /a, absent: true, type: file }]"), line: 6, want: "absent cannot be combined with type"},
		{name: "a link that must not be one", yaml: manifestWith("items: [{ path: /a, type: link, not-a-link: true }]"), line: 6, want: "not-a-link is not for a link"},
		{name: "a file with a target", yaml: manifestWith("items: [{ path: /a, type: file, target: /b }]"), line: 6, want: "target is only for a link"},
		{name: "a target that must not be a link", yaml: manifestWith("items: [{ path: /a, target: /b, not-a-link: true }]"), line: 6, want: "not-a-link is not for a link"},
		{name: "a link that must be executable", yaml: manifestWith("items: [{ path: /a, type: link, executable: true }]"), line: 6, want: "executable is only for a file"},
		{name: "a mode without quotes", yaml: manifestWith(`items: [{ path: /a, mode: 0600 }]`), line: 6, want: `mode must be four octal digits in quotes, such as "0600"`},
		{name: "a mode of three digits", yaml: manifestWith(`items: [{ path: /a, mode: "600" }]`), line: 6, want: `mode must be four octal digits in quotes, such as "0600"`},
		{name: "a mode that is not octal", yaml: manifestWith(`items: [{ path: /a, mode: "0800" }]`), line: 6, want: `mode must be four octal digits in quotes, such as "0600"`},
		{name: "a mode of letters", yaml: manifestWith(`items: [{ path: /a, mode: rw-- }]`), line: 6, want: `mode must be four octal digits in quotes, such as "0600"`},
		{name: "a mode for a link", yaml: manifestWith(`items: [{ path: /a, type: link, mode: "0600" }]`), line: 6, want: `mode is not for a link`},
		{name: "a mode for something absent", yaml: manifestWith(`items: [{ path: /a, absent: true, mode: "0600" }]`), line: 6, want: `absent cannot be combined with mode`},
		{name: "staying in the root", yaml: manifestWith(`items: [{ path: /a, links-stay-in: / }]`), line: 6, want: `nothing can leave /`},
		{name: "staying in another folder", yaml: manifestWith(`items: [{ path: /a/b, links-stay-in: /a/c }]`), line: 6, want: `must be the path itself or a folder above it, written the same way`},
		{name: "staying in a name that only starts the same", yaml: manifestWith(`items: [{ path: /ab, links-stay-in: /a }]`), line: 6, want: `must be the path itself`},
		{name: "staying in a home written another way", yaml: manifestWith(`items: [{ path: /home/a/b, links-stay-in: ~/a }]`), line: 6, want: `must be the path itself`},
		{name: "a file whose links stay", yaml: manifestWith(`items: [{ path: /a, type: file, links-stay-in: /a }]`), line: 6, want: `links-stay-in is only for a directory`},
		{name: "a link whose links stay", yaml: manifestWith(`items: [{ path: /a, type: link, links-stay-in: /a }]`), line: 6, want: `links-stay-in is only for a directory`},
		{name: "something absent whose links stay", yaml: manifestWith(`items: [{ path: /a, absent: true, links-stay-in: /a }]`), line: 6, want: `absent cannot be combined with links-stay-in`},
		{name: "a condition with no path", yaml: manifestWith("when: { label: x }"), line: 7, want: "path is missing"},
		{name: "a condition that is a list", yaml: manifestWith("when: [{ path: /a }]"), line: 7, want: "a condition must be a set of fields"},
		{name: "a condition nothing knows", yaml: manifestWith("when: { path: /a, type: file }"), line: 7, want: "a condition has no such field"},
		{name: "a condition with a relative path", yaml: manifestWith("when: { path: a }"), line: 7, want: "path must start with /"},
		{name: "a condition with a relative target", yaml: manifestWith("when: { path: /a, target: b }"), line: 7, want: "target must start with /"},
		{name: "a relative target", yaml: manifestWith("items: [{ path: /a, target: ../b }]"), line: 6, want: "target must start with /"},
		{name: "a remedy for finding nothing where nothing is wanted", yaml: manifestWith("items: [{ path: /a, absent: true, remedy: { missing: x } }]"), line: 6, want: "nothing here can be found missing"},
		{name: "a program that is a directory", yaml: manifestWith("items: [{ path: /a, type: directory, executable: true }]"), line: 6, want: "only for a file"},
		{name: "a file with something in it", yaml: manifestWith("items: [{ path: /a, type: file, not-empty: true }]"), line: 6, want: "only for a directory"},
		{name: "a program with something in it", yaml: manifestWith("items: [{ path: /a, executable: true, not-empty: true }]"), line: 6, want: "only for a directory"},
		{name: "a flag turned off", yaml: manifestWith("items: [{ path: /a, executable: false }]"), line: 6, want: "can only be true"},
		{name: "an unknown severity", yaml: manifestWith("severity: error"), line: 4, want: "fail or warn or info"},
		{name: "severities that differ, with none for could-not-tell", yaml: strings.Replace(manifestWith("severity: { missing: warn, wrong-type: fail }"), "path: ~/a", "path: ~/a, type: file", 1), line: 6, want: "could-not-tell needs its own"},
		{name: "a finding with no severity", yaml: manifestWith("severity: { could-not-tell: warn }"), line: 6, want: "missing has no severity"},
		{name: "a finding with no remedy", yaml: manifestWith("remedy: { missing: Get it. }"), line: 6, want: "could-not-tell has no remedy"},
		{name: "a severity for what cannot happen", yaml: manifestWith("severity: { missing: warn, empty: warn }"), line: 4, want: "nothing here can be found empty"},
		{name: "a severity for nothing known", yaml: manifestWith("severity: { misssing: warn }"), line: 4, want: "no such field"},
		{name: "a severity given twice", yaml: manifestWith("severity: { missing: warn, missing: fail }"), line: 4, want: "given twice"},
		{name: "an item's severity for what cannot happen", yaml: manifestWith("items: [{ path: /a, severity: { missing: warn, empty: warn } }]"), line: 6, want: "nothing here can be found empty"},
		{name: "a check's severity that no item uses", yaml: unused("severity: fial"), line: 4, want: "fail or warn or info"},
		{name: "a check's remedy that no item uses", yaml: unused("remedy: 5"), line: 5, want: "must be text"},
		{name: "one of a check's severities that no item uses", yaml: unused("severity: { missing: fial }"), line: 4, want: "fail or warn or info"},
		{name: "an empty remedy", yaml: manifestWith(`remedy: " "`), line: 5, want: "remedy is empty"},
		{name: "a remedy that moves the cursor", yaml: manifestWith(`remedy: "\e[2J"`), line: 5, want: "printable"},
		{name: "a remedy that reverses what follows", yaml: manifestWith(`remedy: "\u202E"`), line: 5, want: "printable"},
		{name: "a remedy of two lines", yaml: manifestWith(`remedy: "a\nb"`), line: 5, want: "one line"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.yaml))
			var refusal *Error
			if !errors.As(err, &refusal) {
				t.Fatalf("error %v, want a refusal\n%s", err, tt.yaml)
			}
			if !strings.Contains(refusal.Problem, tt.want) {
				t.Errorf("problem %q, want a mention of %q", refusal.Problem, tt.want)
			}
			if tt.line != 0 && refusal.Line != tt.line {
				t.Errorf("line %d, want %d (%s)", refusal.Line, tt.line, refusal.Problem)
			}
		})
	}
}

func TestSeverityOrder(t *testing.T) {
	if Fail.Compare(Warn) >= 0 || Warn.Compare(Info) >= 0 || Info.Compare("") >= 0 || Fail.Compare(Fail) != 0 {
		t.Error("severities are out of order")
	}
}
