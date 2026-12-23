package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake go command requires a POSIX shell")
	}

	const goScript = `#!/bin/sh
case "$*" in
'list -json=ImportPath,Dir ./...')
	case "$LOC_TEST_FAILURE" in
	list) exit 1 ;;
	package) printf '%s' '{"Dir":42}'; exit 0 ;;
	esac
	printf '{"ImportPath":"example.com/project","Dir":"%s"}\n' "$PWD"
	printf '{"ImportPath":"example.com/project/nested","Dir":"%s/nested"}\n' "$PWD"
	;;
"tool scc --by-file --format json $PWD")
	case "$LOC_TEST_FAILURE" in
	scc) exit 1 ;;
	json) printf '%s' 'invalid JSON'; exit 0 ;;
	esac
	cat <<EOF_JSON
[
  {"Name":"Go","Files":[
    {"Location":"$PWD/main.go","Filename":"main.go","Lines":12},
    {"Location":"$PWD/main_test.go","Filename":"main_test.go","Lines":7},
    {"Location":"$PWD/nested/nested.go","Filename":"nested.go","Lines":3}
  ]},
  {"Name":"TOML","Files":[
    {"Location":"$PWD/testdata/case.toml","Lines":5},
    {"Location":"$PWD/nested/testdata/case.toml","Lines":11},
    {"Location":"$PWD/settings.toml","Lines":100}
  ]},
  {"Name":"Markdown","Files":[{"Location":"$PWD/README.md","Lines":200}]}
]
EOF_JSON
	;;
"tool scc --by-file --format json $PWD/nested")
	cat <<EOF_JSON
[
  {"Name":"Go","Files":[{"Location":"$PWD/nested/nested.go","Filename":"nested.go","Lines":3}]},
  {"Name":"TOML","Files":[{"Location":"$PWD/nested/testdata/case.toml","Lines":11}]}
]
EOF_JSON
	;;
*) exit 2 ;;
esac
`

	root := t.TempDir()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(goScript), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	tests := []struct {
		name    string
		failure string
		wantErr string
	}{
		{name: "counts by package"},
		{name: "go list fails", failure: "list", wantErr: "list Go packages:"},
		{name: "invalid package JSON", failure: "package", wantErr: "decode Go package:"},
		{name: "scc fails", failure: "scc", wantErr: "run scc for example.com/project:"},
		{name: "invalid scc JSON", failure: "json", wantErr: "decode scc output for example.com/project:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("LOC_TEST_FAILURE", tt.failure)
			var out strings.Builder
			err := report(&out)
			if tt.wantErr != "" {
				if err == nil || !strings.HasPrefix(err.Error(), tt.wantErr) {
					t.Fatalf("report error = %v, want prefix %q", err, tt.wantErr)
				}
				if out.Len() != 0 {
					t.Errorf("report output on failure = %q, want empty output", out.String())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := "Package                     Code  Test  Fixture\n" +
				"example.com/project         12    7     5\n" +
				"example.com/project/nested  3     0     11\n" +
				"Total                       15    7     16\n"
			if got := out.String(); got != want {
				t.Errorf("report output:\n%s\nwant:\n%s", got, want)
			}

			writeErr := errors.New("output unavailable")
			if err := report(failingWriter{writeErr}); !errors.Is(err, writeErr) {
				t.Errorf("report error = %v, want wrapped %v", err, writeErr)
			}
		})
	}
}

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func TestFixtureBelongsTo(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	pkg := filepath.Join(root, "config")
	dirs := map[string]bool{pkg: true, filepath.Join(pkg, "nested"): true}
	tests := []struct {
		name string
		path string
		want bool
	}{
		{name: "direct package fixtures", path: "config/tests/case.toml", want: true},
		{name: "nested testdata", path: "config/support/testdata/case.toml", want: true},
		{name: "nested package owns its fixtures", path: "config/nested/testdata/case.toml"},
		{name: "sibling fixture", path: "tests/case.toml"},
		{name: "outside repository", path: "../testdata/case.toml"},
		{name: "regular config", path: "config/default.toml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			location := filepath.Join(root, tt.path)
			if got := fixtureBelongsTo(location, pkg, root, dirs); got != tt.want {
				t.Errorf("fixtureBelongsTo(%q) = %t, want %t", tt.path, got, tt.want)
			}
		})
	}
}

func TestIsFixture(t *testing.T) {
	t.Parallel()

	tests := []struct {
		path string
		want bool
	}{
		{path: "testing/example.toml", want: true},
		{path: "tests/case.toml", want: true},
		{path: "config/tests/case.toml", want: true},
		{path: "examples/case.toml", want: true},
		{path: "testdata/case.toml", want: true},
		{path: "pkg/testdata/nested/case.toml", want: true},
		{path: "testing/other.toml"},
		{path: "examples/case.json"},
		{path: "pkg/mytestdata/case.toml"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			t.Parallel()
			if got := isFixture(tt.path); got != tt.want {
				t.Errorf("isFixture(%q) = %t, want %t", tt.path, got, tt.want)
			}
		})
	}
}
