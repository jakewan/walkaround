package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/jakewan/walkaround"

// anything lets a package's every name be used: none of them can touch a file,
// a network, a program or the environment.
var anything = []string{"*"}

// allowedEverywhere and allowedIn are what this module's own source may use. A
// list of what is allowed fails on a call nobody thought of, where a list of
// what is refused would let it through. It is a guard against mistakes, not
// against someone hiding a call, and it says nothing about a dependency. It
// reads names, so it can't see a flag written as a number, or what a method does
// to an open file it was handed.
//
// Widening either is a change to the safety promise in docs/vision.md.
var allowedEverywhere = map[string][]string{
	"bytes":   anything,
	"context": anything,
	"errors":  anything,
	"fmt":     anything,
	"io":      anything,
	"slices":  anything,
	"strconv": anything,
	"strings": anything,
	// time can also open a time zone file.
	"time":    {"Duration", "Second"},
	"unicode": anything,
}

var allowedIn = map[string]map[string][]string{
	"cmd/walkaround": {
		"os":            {"Args", "Exit", "Getenv", "Stderr", "Stdout"},
		"runtime/debug": {"BuildInfo", "ReadBuildInfo"},
		"time":          {"Local", "UTC"},
	},
	"internal/manifest": {
		"go.yaml.in/yaml/v3": {
			"NewDecoder", "Node",
			"FoldedStyle", "LiteralStyle",
			"AliasNode", "MappingNode", "ScalarNode", "SequenceNode",
		},
	},
	"internal/report": {
		"encoding/json": {"NewEncoder"},
	},
	"internal/localpath": {
		"golang.org/x/sys/unix": {
			"Close", "Faccessat2", "Fstatfs", "Getcwd", "Openat2", "ParseDirent", "Read", "ReadDirent", "Readlinkat", "Statx",
			"OpenHow", "Statfs_t", "Statx_t",
			"AT_EACCESS", "AT_EMPTY_PATH", "AT_FDCWD", "AT_NO_AUTOMOUNT",
			"EACCES", "EINTR", "ENOENT", "ENOSYS", "ENOTDIR", "EPERM", "EXDEV",
			"O_CLOEXEC", "O_DIRECTORY", "O_NOCTTY", "O_NOFOLLOW", "O_NONBLOCK", "O_PATH", "O_RDONLY",
			"PROC_SUPER_MAGIC", "PathMax",
			"RESOLVE_NO_MAGICLINKS", "RESOLVE_NO_XDEV",
			"STATX_BASIC_STATS", "STATX_MNT_ID",
			"S_IFDIR", "S_IFLNK", "S_IFMT", "S_IFREG", "X_OK",
		},
	},
}

// allowedVariables are the only environment variables that may be read. They
// say where the home directory and the default manifest are.
var allowedVariables = []string{"HOME", "XDG_CONFIG_HOME"}

func TestSourceUsesOnlyWhatIsAllowed(t *testing.T) {
	root := filepath.Join("..", "..")
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name := entry.Name(); path != root && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		dir, relErr := filepath.Rel(root, filepath.Dir(path))
		if relErr != nil {
			return relErr
		}
		dir = filepath.ToSlash(dir)
		switch filepath.Ext(path) {
		case ".s", ".S", ".c", ".syso":
			t.Errorf("%s: only Go source can be read by this guard", path)
		case ".go":
			if strings.HasSuffix(path, "_test.go") {
				return nil
			}
			seen[dir] = true
			for _, problem := range refusedUses(t, dir, path, nil) {
				t.Error(problem)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Without this, a walk that found nothing would pass.
	for dir := range allowedIn {
		if !seen[dir] {
			t.Errorf("no source was read in %s", dir)
		}
	}
}

func TestSourceGuardRefuses(t *testing.T) {
	const cmd, lookup, other = "cmd/walkaround", "internal/localpath", "internal/other"
	tests := []struct {
		name    string
		dir     string
		imports string
		body    string
		want    string
	}{
		{name: "opening a file outside localpath", dir: cmd, imports: `"os"`, body: `os.Open("x")`, want: "os.Open"},
		{name: "a renamed import", dir: cmd, imports: `sys "os"`, body: `sys.ReadFile("x")`, want: "os.ReadFile"},
		{name: "a function passed along rather than called", dir: cmd, imports: `"os"`, body: `use(os.Stat)`, want: "os.Stat"},
		{name: "a dot import", dir: cmd, imports: `. "os"`, body: `Open("x")`, want: "dot"},
		{name: "a blank import", dir: cmd, imports: `_ "os"`, want: "blank"},
		{name: "a package not on the list", dir: other, imports: `"path/filepath"`, body: `filepath.Glob("x")`, want: "path/filepath"},
		{name: "os in a package that has no need of it", dir: other, imports: `"os"`, body: `os.Exit(1)`, want: "os"},
		{name: "a system call outside localpath", dir: other, imports: `"golang.org/x/sys/unix"`, body: `unix.Close(1)`, want: "golang.org/x/sys/unix"},
		{name: "writing from localpath", dir: lookup, imports: `"golang.org/x/sys/unix"`, body: `unix.Unlink("x")`, want: "unix.Unlink"},
		{name: "opening for writing", dir: lookup, imports: `"golang.org/x/sys/unix"`, body: `use(unix.O_RDWR)`, want: "unix.O_RDWR"},
		{name: "changing a file already open", dir: cmd, imports: `"os"`, body: `os.Stdout.Chmod(0)`, want: "os.Stdout.Chmod"},
		{name: "a file whose methods can change it", dir: lookup, imports: `"os"`, body: `os.NewFile(1, "").Chmod(0)`, want: "os"},
		{name: "another variable", dir: cmd, imports: `"os"`, body: `os.Getenv("TOKEN")`, want: "os.Getenv"},
		{name: "a variable named elsewhere", dir: cmd, imports: `"os"`, body: `os.Getenv(name)`, want: "os.Getenv"},
		{name: "reading variables through another name", dir: cmd, imports: `"os"`, body: `use(os.Getenv)`, want: "os.Getenv"},
		{name: "every variable", dir: cmd, imports: `"os"`, body: `os.Environ()`, want: "os.Environ"},
		{name: "what is allowed", dir: cmd, imports: `"os"`, body: `os.Exit(len(os.Getenv("HOME")))`},
		{name: "this module's own packages", dir: cmd, imports: `"` + module + `/internal/localpath"`, body: `localpath.Hold(nil, "x")`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := fmt.Sprintf("package p\nimport %s\nfunc f() { %s }\n", tt.imports, tt.body)
			got := refusedUses(t, tt.dir, "planted.go", source)
			if tt.want == "" && len(got) > 0 {
				t.Errorf("refused %q", got)
			}
			if tt.want != "" && !strings.Contains(strings.Join(got, "\n"), tt.want) {
				t.Errorf("found %q, want a mention of %q", got, tt.want)
			}
		})
	}
}

// refusedUses reports what one file in dir uses that it may not. A nil source
// is read from path.
func refusedUses(t *testing.T, dir, path string, source any) []string {
	t.Helper()
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, path, source, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var problems []string
	refuse := func(at ast.Node, what string) {
		problems = append(problems, fmt.Sprintf("%s: %s is not allowed in %s", files.Position(at.Pos()), what, dir))
	}

	packages := map[string]string{}
	for _, spec := range file.Imports {
		imported, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		name := imported[strings.LastIndex(imported, "/")+1:]
		if imported == "go.yaml.in/yaml/v3" {
			name = "yaml"
		}
		if spec.Name != nil {
			name = spec.Name.Name
		}
		switch {
		case strings.HasPrefix(imported, module+"/internal/"):
			continue
		case name == ".":
			refuse(spec, "a dot import, which hides where a name comes from,")
		case name == "_":
			refuse(spec, "a blank import")
		case allowedNames(dir, imported) == nil:
			refuse(spec, imported)
		default:
			packages[name] = imported
		}
	}

	knownVariable := map[ast.Node]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.CallExpr:
			if len(node.Args) == 1 {
				if arg, ok := node.Args[0].(*ast.BasicLit); ok && slices.ContainsFunc(allowedVariables, func(name string) bool {
					return arg.Value == strconv.Quote(name)
				}) {
					knownVariable[node.Fun] = true
				}
			}
		case *ast.SelectorExpr:
			if inner, ok := node.X.(*ast.SelectorExpr); ok {
				if from, ok := inner.X.(*ast.Ident); ok && packages[from.Name] == "os" {
					refuse(node, "os."+inner.Sel.Name+"."+node.Sel.Name)
				}
			}
			from, ok := node.X.(*ast.Ident)
			if !ok || packages[from.Name] == "" {
				return true
			}
			imported := packages[from.Name]
			allowed := allowedNames(dir, imported)
			if !slices.Equal(allowed, anything) && !slices.Contains(allowed, node.Sel.Name) {
				refuse(node, imported+"."+node.Sel.Name)
			}
			if imported == "os" && node.Sel.Name == "Getenv" && !knownVariable[node] {
				refuse(node, "os.Getenv of anything but "+strings.Join(allowedVariables, " or "))
			}
		}
		return true
	})
	return problems
}

func allowedNames(dir, imported string) []string {
	if names := allowedIn[dir][imported]; names != nil {
		return names
	}
	return allowedEverywhere[imported]
}
