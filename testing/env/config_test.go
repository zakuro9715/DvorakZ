package env

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackageHelpers(t *testing.T) {
	Config(t, `
[global]
remaps = { a = "b" }
`).Test("a", "b")

	LoadConfig(t, "testdata/config.toml").Test("a", "b")
}

func TestEnvironmentLoadsConfigRelativeToTestSource(t *testing.T) {
	New(t).LoadConfig("testdata/config.toml").Simulate("a").Expect("b")
}

func TestConfigSourceReportsNamedDiagnostic(t *testing.T) {
	tester := new(mockTestingT)
	tester.On("Helper").Maybe()
	tester.On("Fatalf", "\n%s", []any{`[case.toml:2, 16]: invalid remap destination: expected string, table, or array, got number
   2 | remaps = { a = 2 }
     |                ^`}).Once()

	New(tester).DisableColor().ConfigSource("case.toml", "[global]\nremaps = { a = 2 }\n")
	tester.AssertExpectations(t)
}

func TestLoadConfigReportsCLIDiagnostics(t *testing.T) {
	missingPath := filepath.ToSlash(filepath.Join(t.TempDir(), "missing.toml"))
	_, readErr := os.ReadFile(missingPath)
	if readErr == nil {
		t.Fatal("expected a missing file")
	}

	for _, test := range []struct {
		name string
		path string
		text string
		want string
	}{
		{
			name: "syntax error",
			path: "missing-toml-value.toml",
			text: "[global.remaps]\na =\n",
			want: `[{path}:2, 4]: unexpected character U+000A at start of value
   2 | a =
     |    ^`,
		},
		{
			name: "multiple validation errors",
			path: "multiple-validation-errors.toml",
			text: "[global]\nhotkeys = []\nremaps = [{ unknown = 'ctrl' }]\n",
			want: `[{path}:2, 1]: unsupported [global] field "hotkeys"
   2 | hotkeys = []
     | ^^^^^^^
[{path}:3, 13]: unsupported remap source key "unknown"
   3 | remaps = [{ unknown = 'ctrl' }]
     |             ^^^^^^^`,
		},
		{
			name: "missing file",
			path: missingPath,
			want: fmt.Sprintf("dvorakz: read config %q: %v", missingPath, readErr),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := test.path
			if test.text != "" {
				path = filepath.ToSlash(filepath.Join(t.TempDir(), test.path))
				if err := os.WriteFile(path, []byte(test.text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			tester := new(mockTestingT)
			tester.On("Helper").Maybe()
			want := strings.ReplaceAll(test.want, "{path}", path)
			tester.On("Fatalf", "\n%s", []any{want}).Once()

			New(tester).DisableColor().LoadConfig(path)
			tester.AssertExpectations(t)
		})
	}
}

func TestLoadConfigReportsUnavailableTestSource(t *testing.T) {
	tester := new(mockTestingT)
	tester.On("Helper").Maybe()
	tester.On("Fatalf", "locate test source for config %q", []any{"config.toml"}).Once()

	New(tester).loadConfig("config.toml", 1<<20)
	tester.AssertExpectations(t)
}
