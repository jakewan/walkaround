package main

import (
	"bytes"
	"runtime/debug"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	build := &debug.BuildInfo{
		Main:     debug.Module{Version: "v0.1.0"},
		Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc123"}, {Key: "vcs.modified", Value: "false"}},
	}
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "version", args: []string{"--version"}, wantStdout: "walkaround v0.1.0 (commit abc123)\n"},
		{name: "help says it checks nothing yet", args: []string{"--help"}, wantStdout: "checks nothing yet"},
		{name: "no arguments never looks healthy", wantCode: 2, wantStderr: "no checks yet"},
		{name: "unknown argument is named", args: []string{"--bogus"}, wantCode: 2, wantStderr: `"--bogus"`},
		{name: "-h is not an alias", args: []string{"-h"}, wantCode: 2, wantStderr: `"-h"`},
		{name: "extra argument is named", args: []string{"--version", "extra"}, wantCode: 2, wantStderr: `"extra"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, build, &stdout, &stderr); code != tt.wantCode {
				t.Errorf("exit status %d, want %d", code, tt.wantCode)
			}
			expectOutput(t, "stdout", stdout.String(), tt.wantStdout)
			expectOutput(t, "stderr", stderr.String(), tt.wantStderr)
		})
	}
}

// expectOutput wants a stream to hold want, or to be empty where want is.
func expectOutput(t *testing.T, stream, got, want string) {
	t.Helper()
	if want == "" && got != "" {
		t.Errorf("%s = %q, want nothing", stream, got)
	}
	if !strings.Contains(got, want) {
		t.Errorf("%s = %q, want it to contain %q", stream, got, want)
	}
}

func TestVersion(t *testing.T) {
	tests := []struct {
		name  string
		build *debug.BuildInfo
		want  string
	}{
		{name: "no build information", want: "unknown"},
		{
			name:  "installed as a module, which records no commit of its own",
			build: &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}},
			want:  "v0.1.0",
		},
		{
			name: "built from a checkout with uncommitted changes",
			build: &debug.BuildInfo{
				Main:     debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc123"}, {Key: "vcs.modified", Value: "true"}},
			},
			want: "(devel) (commit abc123, with uncommitted changes)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := version(tt.build); got != tt.want {
				t.Errorf("version = %q, want %q", got, tt.want)
			}
		})
	}
}
