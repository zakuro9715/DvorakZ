package behavior

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/testing/env"
)

func TestRun(t *testing.T) {
	fixtures := fstest.MapFS{
		"remap.toml": &fstest.MapFile{Data: []byte(`
[global]
remaps = { a = "b" }

# Input:
# a

# Output:
# b
`)},
		"nested/ignored.toml": &fstest.MapFile{Data: []byte{}},
	}

	if err := Run(t, fixtures); err != nil {
		t.Fatal(err)
	}
}

func TestRunFixtureReportsConfigDiagnostics(t *testing.T) {
	const config = `[global]
hotkeys = []
remaps = { a = 2 }
`
	const want = `
[invalid.toml:2, 1]: unsupported [global] field "hotkeys"
   2 | hotkeys = []
     | ^^^^^^^
[invalid.toml:3, 16]: invalid remap destination: expected string, got number
   3 | remaps = { a = 2 }
     |                ^`

	require.PanicsWithValue(t, want, func() {
		runFixture(env.New(fatalRecorder{t}).DisableColor(), "invalid.toml", config, "a", "b")
	})
}

type fatalRecorder struct {
	*testing.T
}

func (recorder fatalRecorder) Fatalf(format string, args ...any) {
	panic(fmt.Sprintf(format, args...))
}

func TestRunRejectsInvalidFixtures(t *testing.T) {
	tests := []struct {
		name     string
		fixtures fstest.MapFS
		want     string
	}{
		{
			name: "empty",
			want: "no TOML fixtures found",
		},
		{
			name: "invalid fixture",
			fixtures: fstest.MapFS{
				"invalid.toml": &fstest.MapFile{Data: []byte("# Input:\n")},
			},
			want: `invalid.toml: expected "# Input:" followed by "# Output:"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Run(t, tt.fixtures)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("Run() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestRunReportsFilesystemErrors(t *testing.T) {
	tests := []struct {
		name string
		fs   errorFS
		want string
	}{
		{
			name: "find fixtures",
			fs:   errorFS{readDirErr: errTest},
			want: "find behavior fixtures: read fixtures",
		},
		{
			name: "read fixture",
			fs:   errorFS{entries: []string{"case.toml"}, openErr: errTest},
			want: `read behavior fixture "case.toml": read fixtures`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Run(t, tt.fs)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("Run() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestParseFixture(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
	}{
		{
			name: "normalizes line endings",
			text: "[global]\r\n\r\n# Input:\r\n# a\r\n\r\n# Output:\r\n# b\r\n",
			want: "[global]\n\na\n\nb\n\n",
		},
		{
			name: "allows empty sections",
			text: "# Input:\n# Output:\n",
			want: "\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config, input, output, err := parseFixture(tt.text)
			if err != nil {
				t.Fatal(err)
			}
			if got := config + input + output; got != tt.want {
				t.Errorf("parseFixture() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseFixtureRejectsInvalidLayout(t *testing.T) {
	tests := []struct {
		name string
		text string
	}{
		{
			name: "missing output marker",
			text: "# Input:\n",
		},
		{
			name: "uncommented input",
			text: "# Input:\na\n# Output:\n",
		},
		{
			name: "unexpected marker",
			text: "# Output:\n# Input:\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, _, err := parseFixture(tt.text); err == nil {
				t.Fatal("parseFixture accepted invalid fixture")
			}
		})
	}
}

var errTest = errors.New("read fixtures")

type errorFS struct {
	entries    []string
	readDirErr error
	openErr    error
}

func (filesystem errorFS) ReadDir(string) ([]fs.DirEntry, error) {
	if filesystem.readDirErr != nil {
		return nil, filesystem.readDirErr
	}
	entries := make([]fs.DirEntry, 0, len(filesystem.entries))
	for _, name := range filesystem.entries {
		entries = append(entries, errorDirEntry(name))
	}
	return entries, nil
}

func (filesystem errorFS) Open(string) (fs.File, error) {
	return nil, filesystem.openErr
}

type errorDirEntry string

func (entry errorDirEntry) Name() string {
	return string(entry)
}

func (errorDirEntry) IsDir() bool {
	return false
}

func (errorDirEntry) Type() fs.FileMode {
	return 0
}

func (errorDirEntry) Info() (fs.FileInfo, error) {
	return nil, errors.New("file info unavailable")
}
