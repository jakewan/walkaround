package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
)

// Parse reads a manifest. Its error is always an *Error.
//
// It walks the YAML itself rather than decoding into a struct, because the
// library's own errors quote the value they refuse.
func Parse(data []byte) (Manifest, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var document yaml.Node
	if err := decoder.Decode(&document); errors.Is(err, io.EOF) {
		return Manifest{}, &Error{Problem: "it is empty"}
	} else if err != nil {
		return Manifest{}, &Error{Line: lineIn(err), Problem: "here or just below, this is not valid YAML"}
	}
	var second yaml.Node
	if err := decoder.Decode(&second); !errors.Is(err, io.EOF) {
		line := second.Line
		if err != nil {
			line = lineIn(err)
		}
		return Manifest{}, &Error{Line: line, Problem: "it must hold one YAML document and nothing after it"}
	}
	if err := refuseReferences(&document); err != nil {
		return Manifest{}, err
	}
	return parseManifest(document.Content[0])
}

// lineIn finds the line number in a message from the YAML library, which gives
// it no other way and can give the one above. Nothing else in it is used.
func lineIn(err error) int {
	_, after, _ := strings.Cut(err.Error(), "yaml: line ")
	number, _, _ := strings.Cut(after, ":")
	line, convErr := strconv.Atoi(number)
	if convErr != nil {
		return 0
	}
	return line
}

func refuse(node *yaml.Node, format string, args ...any) error {
	return &Error{Line: node.Line, Problem: fmt.Sprintf(format, args...)}
}

// refuseReferences refuses what lets one part of a manifest stand for another,
// so that a check reads the same as it runs.
func refuseReferences(node *yaml.Node) error {
	if node.Anchor != "" || node.Kind == yaml.AliasNode || node.Tag == "!!merge" {
		return refuse(node, "anchors, aliases and merges are not supported")
	}
	for _, child := range node.Content {
		if err := refuseReferences(child); err != nil {
			return err
		}
	}
	return nil
}

func parseManifest(node *yaml.Node) (Manifest, error) {
	f, err := fieldsOf(node, "the manifest", "checks")
	if err != nil {
		return Manifest{}, err
	}
	list, err := f.list("checks")
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	names, groups := map[string]bool{}, map[string]bool{}
	for _, entry := range list {
		check, err := parseCheck(entry)
		if err != nil {
			return Manifest{}, err
		}
		if names[check.Name] {
			return Manifest{}, refuse(entry, "two checks have this name")
		}
		names[check.Name] = true
		if check.Group != "" {
			groups[check.Group] = true
		}
		if groups[check.Name] || names[check.Group] {
			return Manifest{}, refuse(entry, "a check and a group have the same name")
		}
		m.Checks = append(m.Checks, check)
	}
	return m, nil
}

func parseCheck(node *yaml.Node) (Check, error) {
	f, err := fieldsOf(node, "a check", "name", "kind", "group", "when", "items", "severity", "remedy")
	if err != nil {
		return Check{}, err
	}
	var c Check
	if c.Name, err = f.name("name"); err != nil {
		return Check{}, err
	}
	if f.has("group") {
		if c.Group, err = f.name("group"); err != nil {
			return Check{}, err
		}
	}
	if _, err = choice(f, "kind", "path"); err != nil {
		return Check{}, err
	}
	if f.has("when") {
		if c.When, err = parseCondition(f.values["when"]); err != nil {
			return Check{}, err
		}
	}
	list, err := f.list("items")
	if err != nil {
		return Check{}, err
	}
	// Checked before the items use them, so that a misspelled code is what is
	// reported, not the one that then seems to be missing.
	if err = f.refuseImpossible(nil); err != nil {
		return Check{}, err
	}
	if err = f.refuseUnreadable(); err != nil {
		return Check{}, err
	}
	possible := map[Code]bool{}
	for _, entry := range list {
		item, err := parseItem(entry, f)
		if err != nil {
			return Check{}, err
		}
		for _, code := range item.codes() {
			possible[code] = true
		}
		c.Items = append(c.Items, item)
	}
	return c, f.refuseImpossible(possible)
}

func parseCondition(node *yaml.Node) (*Condition, error) {
	f, err := fieldsOf(node, "a condition", "path", "label", "target")
	if err != nil {
		return nil, err
	}
	var c Condition
	if c.Path, c.Label, err = f.labeledPath(); err != nil {
		return nil, err
	}
	if f.has("target") {
		if c.Target, err = f.path("target"); err != nil {
			return nil, err
		}
	}
	return &c, nil
}

func parseItem(node *yaml.Node, check fields) (Item, error) {
	f, err := fieldsOf(node, "an item", "path", "label", "absent", "type", "not-a-link", "target", "executable", "mode", "not-empty", "links-stay-in", "severity", "remedy")
	if err != nil {
		return Item{}, err
	}
	var i Item
	if i.Path, i.Label, err = f.labeledPath(); err != nil {
		return Item{}, err
	}
	if i.Absent, err = f.flag("absent"); err != nil {
		return Item{}, err
	}
	if i.Absent {
		for _, field := range []string{"type", "not-a-link", "target", "executable", "mode", "not-empty", "links-stay-in"} {
			if f.has(field) {
				return Item{}, refuse(f.values[field], "absent cannot be combined with %s", field)
			}
		}
	}
	if f.has("type") {
		if i.Type, err = choice(f, "type", File, Directory, Link); err != nil {
			return Item{}, err
		}
	}
	if i.NotALink, err = f.flag("not-a-link"); err != nil {
		return Item{}, err
	}
	if f.has("target") {
		if i.Target, err = f.path("target"); err != nil {
			return Item{}, err
		}
	}
	if i.Executable, err = f.flag("executable"); err != nil {
		return Item{}, err
	}
	if f.has("mode") {
		if i.Mode, err = f.mode("mode"); err != nil {
			return Item{}, err
		}
	}
	if i.NotEmpty, err = f.flag("not-empty"); err != nil {
		return Item{}, err
	}
	if f.has("links-stay-in") {
		if i.LinksStayIn, err = f.path("links-stay-in"); err != nil {
			return Item{}, err
		}
		if i.LinksStayIn == "/" {
			return Item{}, refuse(f.values["links-stay-in"], "nothing can leave /, so links-stay-in needs another folder")
		}
		if i.Path != i.LinksStayIn && !strings.HasPrefix(i.Path, i.LinksStayIn+"/") {
			return Item{}, refuse(f.values["links-stay-in"], "links-stay-in must be the path itself or a folder above it, written the same way")
		}
	}
	for _, implied := range []struct {
		field string
		asked bool
		by    Type
	}{{"target", i.Target != "", Link}, {"executable", i.Executable, File}, {"not-empty", i.NotEmpty, Directory}, {"links-stay-in", i.LinksStayIn != "", Directory}} {
		if !implied.asked {
			continue
		}
		if i.Type != AnyType && i.Type != implied.by {
			return Item{}, refuse(f.values[implied.field], "%s is only for a %s", implied.field, implied.by)
		}
		i.Type = implied.by
	}
	if i.Type == Link {
		for _, field := range []string{"not-a-link", "mode"} {
			if f.has(field) {
				return Item{}, refuse(f.values[field], "%s is not for a link", field)
			}
		}
	}

	possible := map[Code]bool{}
	for _, code := range i.codes() {
		possible[code] = true
	}
	if err = f.refuseImpossible(possible); err != nil {
		return Item{}, err
	}
	i.Outcomes, err = parseOutcomes(node, f, check, i.codes())
	return i, err
}

// parseOutcomes takes severity and remedy from the item where it has them, and
// otherwise from its check.
func parseOutcomes(item *yaml.Node, own, check fields, codes []Code) (map[Code]Outcome, error) {
	from := func(field string) (fields, error) {
		if own.has(field) {
			return own, nil
		}
		if check.has(field) {
			return check, nil
		}
		return fields{}, refuse(item, "this item and its check have no %s", field)
	}
	severityFrom, err := from("severity")
	if err != nil {
		return nil, err
	}
	remedyFrom, err := from("remedy")
	if err != nil {
		return nil, err
	}

	outcomes := make(map[Code]Outcome, len(codes))
	var first Severity
	differ := false
	for _, code := range codes {
		var outcome Outcome
		source := severityFrom.forCode("severity", code)
		switch {
		case source.has("severity"):
			if outcome.Severity, err = choice(source, "severity", severities...); err != nil {
				return nil, err
			}
		case code == CouldNotTell && !differ:
			outcome.Severity = first
		case code == CouldNotTell:
			return nil, refuse(item, "the severities differ, so could-not-tell needs its own")
		default:
			return nil, refuse(item, "%s has no severity", code)
		}
		if first == "" {
			first = outcome.Severity
		}
		differ = differ || outcome.Severity != first

		source = remedyFrom.forCode("remedy", code)
		if !source.has("remedy") {
			return nil, refuse(item, "%s has no remedy", code)
		}
		if outcome.Remedy, err = source.text("remedy"); err != nil {
			return nil, err
		}
		outcomes[code] = outcome
	}
	return outcomes, nil
}

// fields are the entries of one YAML mapping.
type fields struct {
	node   *yaml.Node
	values map[string]*yaml.Node
}

func fieldsOf(node *yaml.Node, what string, known ...string) (fields, error) {
	if node.Kind != yaml.MappingNode {
		return fields{}, refuse(node, "%s must be a set of fields", what)
	}
	f := fields{node: node, values: map[string]*yaml.Node{}}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if !slices.Contains(known, key.Value) {
			return fields{}, refuse(key, "%s has no such field; it can have %s", what, strings.Join(known, ", "))
		}
		if f.has(key.Value) {
			return fields{}, refuse(key, "this field is given twice")
		}
		f.values[key.Value] = value
	}
	return f, nil
}

func (f fields) has(field string) bool { return f.values[field] != nil }

func (f fields) list(field string) ([]*yaml.Node, error) {
	if !f.has(field) {
		return nil, refuse(f.node, "%s is missing", field)
	}
	value := f.values[field]
	if value.Kind != yaml.SequenceNode || len(value.Content) == 0 {
		return nil, refuse(value, "%s must be a list with something in it", field)
	}
	return value.Content, nil
}

// text reads something that can be shown, so it refuses what could move a
// cursor or hide part of a line.
func (f fields) text(field string) (string, error) {
	if !f.has(field) {
		return "", refuse(f.node, "%s is missing", field)
	}
	value := f.values[field]
	if value.Kind != yaml.ScalarNode || value.Tag != "!!str" {
		return "", refuse(value, "%s must be text; put quotes around it if it looks like something else", field)
	}
	text := value.Value
	if field == "remedy" && value.Style&(yaml.FoldedStyle|yaml.LiteralStyle) != 0 {
		// A block ends with a line break nobody typed. Anywhere else it was
		// meant, and a path with one names another file.
		text = strings.TrimSuffix(text, "\n")
	}
	if strings.TrimSpace(text) == "" {
		return "", refuse(value, "%s is empty", field)
	}
	if strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return "", refuse(value, "%s must be one line of printable text", field)
	}
	return text, nil
}

func (f fields) labeledPath() (path, label string, err error) {
	if path, err = f.path("path"); err != nil {
		return "", "", err
	}
	if f.has("label") {
		label, err = f.text("label")
	}
	return path, label, err
}

func (f fields) path(field string) (string, error) {
	path, err := f.text(field)
	if err != nil {
		return "", err
	}
	if !isPath(path) {
		return "", refuse(f.values[field], `%s must start with / or ~/ and have no empty, "." or ".." part`, field)
	}
	return path, nil
}

// mode reads permissions. Without quotes YAML takes them for a number, so the
// refusal shows how to write them.
func (f fields) mode(field string) (string, error) {
	value := f.values[field]
	notOctal := func(r rune) bool { return r < '0' || r > '7' }
	if value.Kind != yaml.ScalarNode || value.Tag != "!!str" || len(value.Value) != 4 || strings.ContainsFunc(value.Value, notOctal) {
		return "", refuse(value, `%s must be four octal digits in quotes, such as "0600"`, field)
	}
	return value.Value, nil
}

// name reads something that can be typed as an argument.
func (f fields) name(field string) (string, error) {
	text, err := f.text(field)
	if err != nil {
		return "", err
	}
	for i, r := range text {
		letterOrDigit := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !letterOrDigit && (i == 0 || !strings.ContainsRune("-_.", r)) {
			return "", refuse(f.values[field], `%s must be letters, digits, "-", "_" and ".", starting with a letter or digit`, field)
		}
	}
	return text, nil
}

func (f fields) flag(field string) (bool, error) {
	if !f.has(field) {
		return false, nil
	}
	value := f.values[field]
	if value.Kind != yaml.ScalarNode || value.Value != "true" || value.Tag != "!!bool" {
		return false, refuse(value, "%s can only be true; leave it out otherwise", field)
	}
	return true, nil
}

func choice[T ~string](f fields, field string, choices ...T) (T, error) {
	if !f.has(field) {
		return "", refuse(f.node, "%s is missing", field)
	}
	value := f.values[field]
	if value.Kind == yaml.ScalarNode && slices.Contains(choices, T(value.Value)) {
		return T(value.Value), nil
	}
	names := make([]string, len(choices))
	for i, c := range choices {
		names[i] = string(c)
	}
	return "", refuse(value, "%s must be %s", field, strings.Join(names, " or "))
}

// forCode returns the fields to read code's own value of field from: a value
// can be given once for every code, or for each.
func (f fields) forCode(field string, code Code) fields {
	value := f.values[field]
	if value.Kind != yaml.MappingNode {
		return f
	}
	one := fields{node: value, values: map[string]*yaml.Node{}}
	for i := 0; i+1 < len(value.Content); i += 2 {
		if value.Content[i].Value == string(code) {
			one.values[field] = value.Content[i+1]
		}
	}
	return one
}

// refuseImpossible refuses a severity or remedy for something that cannot be
// found, which is more likely a mistake than a spare. A nil map refuses only
// what is no code at all.
func (f fields) refuseImpossible(possible map[Code]bool) error {
	known := make([]string, len(codes))
	for i, code := range codes {
		known[i] = string(code)
	}
	for _, field := range []string{"severity", "remedy"} {
		if !f.has(field) || f.values[field].Kind != yaml.MappingNode {
			continue
		}
		each, err := fieldsOf(f.values[field], field, known...)
		if err != nil {
			return err
		}
		for _, code := range codes {
			if each.has(string(code)) && possible != nil && !possible[code] {
				return refuse(each.values[string(code)], "nothing here can be found %s", code)
			}
		}
	}
	return nil
}

// refuseUnreadable refuses a severity or remedy with a value that means
// nothing, even where every item has its own and so none would read it.
func (f fields) refuseUnreadable() error {
	for _, code := range codes {
		if f.has("severity") {
			if source := f.forCode("severity", code); source.has("severity") {
				if _, err := choice(source, "severity", severities...); err != nil {
					return err
				}
			}
		}
		if f.has("remedy") {
			if source := f.forCode("remedy", code); source.has("remedy") {
				if _, err := source.text("remedy"); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func isPath(path string) bool {
	rest, fromHome := strings.CutPrefix(path, "~/")
	if !fromHome {
		if path == "/" {
			return true
		}
		var fromRoot bool
		if rest, fromRoot = strings.CutPrefix(path, "/"); !fromRoot {
			return false
		}
	}
	return !slices.ContainsFunc(strings.Split(rest, "/"), func(part string) bool {
		return part == "" || part == "." || part == ".."
	})
}
