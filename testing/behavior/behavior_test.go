package behavior

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"os/exec"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/testing/env"
)

func TestRun(t *testing.T) {
	fixtures := fstest.MapFS{
		"remap.toml": &fstest.MapFile{Data: []byte(`
[global]
remaps = { a = "c" }

# Input:
# a

# Output:
# c
`)},
		"nested/ignored.toml": &fstest.MapFile{Data: []byte{}},
	}

	if err := Run(t, fixtures); err != nil {
		t.Fatal(err)
	}
}

func runBench(t *testing.T, fn func(*testing.B)) bool {
	t.Helper()
	var failed bool
	testing.Benchmark(func(b *testing.B) {
		b.Helper()
		defer func() {
			failed = b.Failed()
		}()
		fn(b)
	})
	return failed
}

func TestBench(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		fixtures fstest.MapFS
	}{
		{
			name: "remap",
			fixtures: fstest.MapFS{
				"remap.toml": &fstest.MapFile{Data: []byte(`
[global]
remaps = { a = "c" }

# Input:
# a

# Output:
# c
`)},
				"nested/ignored.toml": &fstest.MapFile{Data: []byte{}},
			},
		},
		{
			name: "delay",
			fixtures: fstest.MapFS{
				"delay.toml": &fstest.MapFile{Data: []byte(`
[global.actions]
delayed = [{ send-keys = "a" }, { delay = "10ms" }, { send-keys = "b" }]

[global.remaps]
1 = "@delayed"

# Input:
# 1 10ms

# Output:
# a b
`)},
			},
		},
		{
			name: "layer-switch",
			fixtures: fstest.MapFS{
				"layer.toml": &fstest.MapFile{Data: []byte(`
[meta]
default = "first"

[global.actions]
to-second = { layer-switch = "second" }

[global.remaps]
1 = "@to-second"

[first.remaps]
a = "b"

[second.remaps]
a = "c"

# Input:
# 1 a

# Output:
# c
`)},
			},
		},
		{
			name: "empty-input",
			fixtures: fstest.MapFS{
				"empty.toml": &fstest.MapFile{Data: []byte("# Input:\n# Output:\n")},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var benchErr error
			failed := runBench(t, func(b *testing.B) {
				b.Helper()
				benchErr = Bench(b, tt.fixtures)
			})
			require.NoError(t, benchErr)
			require.False(t, failed)
		})
	}
}

func TestBenchRejectsInvalidConfig(t *testing.T) {
	t.Parallel()

	fixtures := fstest.MapFS{
		"invalid.toml": &fstest.MapFile{Data: []byte("[global]\nremaps = { a = 2 }\n# Input:\n# a\n# Output:\n# a\n")},
	}
	var benchErr error
	failed := runBench(t, func(b *testing.B) {
		b.Helper()
		benchErr = Bench(b, fixtures)
	})
	require.NoError(t, benchErr)
	require.True(t, failed)
}

func TestBenchRejectsInvalidFixturesAndFSErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		fixtures fs.FS
		want     string
	}{
		{
			name:     "empty",
			fixtures: fstest.MapFS{},
			want:     "no TOML fixtures found",
		},
		{
			name: "invalid fixture",
			fixtures: fstest.MapFS{
				"invalid.toml": &fstest.MapFile{Data: []byte("# Input:\n")},
			},
			want: `invalid.toml: expected "# Input:" followed by "# Output:"`,
		},
		{
			name: "find fixtures",
			fixtures: errorFS{
				readDirErr: errTest,
			},
			want: "find behavior fixtures: read fixtures",
		},
		{
			name: "read fixture",
			fixtures: errorFS{
				entries: []string{"case.toml"},
				openErr: errTest,
			},
			want: `read behavior fixture "case.toml": read fixtures`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var benchErr error
			failed := runBench(t, func(b *testing.B) {
				b.Helper()
				benchErr = Bench(b, tt.fixtures)
			})
			require.False(t, failed)
			require.EqualError(t, benchErr, tt.want)
		})
	}
}

func TestMutateEvents(t *testing.T) {
	for _, input := range []string{"# comment only", "a # comment", "a:down", "9"} {
		t.Run(input, func(t *testing.T) {
			got := mutateEvents(input, rand.New(rand.NewPCG(1, 2)))
			require.Regexp(t, "^[a-z0-9]$", got)
			require.NotEqual(t, strings.Fields(input)[0], got)
			require.Equal(t, got, mutateEvents(input, rand.New(rand.NewPCG(1, 2))))
		})
	}
}

func TestRunMutationRetriesMatchingOutput(t *testing.T) {
	attempts := 0
	runMutation(t, "sample.toml", "[global]\nremaps = { b = \"a\" }", func() (string, string) {
		attempts++
		if attempts == 1 {
			return "b", "a"
		}
		return "c", "a"
	})
	require.Equal(t, 2, attempts)
}

func TestRunMutationRejectsMatchingOutput(t *testing.T) {
	const child = "DVORAKZ_TEST_MATCHING_MUTATION"
	if os.Getenv(child) == "1" {
		runMutation(t, "sample.toml", "[global]\nremaps = { b = \"a\" }", func() (string, string) {
			return "b", "a"
		})
		return
	}

	require.Contains(t, runFailingTest(t, child), "all 5 mutations matched expected output")
}

func TestRunSkipsMutationsAfterFixtureMismatch(t *testing.T) {
	const child = "DVORAKZ_TEST_FIXTURE_MISMATCH"
	if os.Getenv(child) == "1" {
		fixtures := fstest.MapFS{
			"mismatch.toml": &fstest.MapFile{Data: []byte(`
[global]
remaps = { a = "b" }

# Input:
# a

# Output:
# c
`)},
		}
		require.NoError(t, Run(t, fixtures))
		return
	}

	output := runFailingTest(t, child)
	require.Contains(t, output, "output events mismatch")
	require.NotContains(t, output, "/mutate-")
}

func runFailingTest(t *testing.T, child string) string {
	t.Helper()
	executable, err := os.Executable()
	require.NoError(t, err)

	args := []string{"-test.run=^" + t.Name() + "$", "-test.v"}
	// Let go test collect the child process's counters with its own.
	if dir := flag.Lookup("test.gocoverdir"); dir != nil && dir.Value.String() != "" {
		args = append(args, "-test.gocoverdir="+dir.Value.String())
	}
	command := exec.CommandContext(t.Context(), executable, args...)
	command.Env = append(os.Environ(), child+"=1")
	output, err := command.CombinedOutput()
	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr)
	return string(output)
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
[invalid.toml:3, 16]: invalid remap destination: expected string, table, or array, got number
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
