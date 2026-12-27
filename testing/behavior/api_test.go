package behavior_test

import (
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/testing/behavior"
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

	if err := behavior.Run(t, fixtures); err != nil {
		t.Fatal(err)
	}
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
		{
			name: "env",
			fixtures: fstest.MapFS{
				"env.toml": &fstest.MapFile{Data: []byte("[global.remaps.\"env:MODE=1\"]\na = 'b'\n\n# Env:\n# MODE=1\n\n# Input:\n# a\n\n# Output:\n# b\n")},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var benchErr error
			failed := runBench(t, func(b *testing.B) {
				b.Helper()
				benchErr = behavior.Bench(b, tt.fixtures)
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
		benchErr = behavior.Bench(b, fixtures)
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
			want:     "no behavior fixtures found",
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
				benchErr = behavior.Bench(b, tt.fixtures)
			})
			require.False(t, failed)
			require.EqualError(t, benchErr, tt.want)
		})
	}
}

func TestRunRejectsInvalidFixtures(t *testing.T) {
	tests := []struct {
		name     string
		fixtures fstest.MapFS
		want     string
	}{
		{
			name: "empty",
			want: "no behavior fixtures found",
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
			err := behavior.Run(t, tt.fixtures)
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
			err := behavior.Run(t, tt.fs)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("Run() error = %v, want %q", err, tt.want)
			}
		})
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

func (errorDirEntry) Info() (fs.FileInfo, error) {
	return nil, errors.New("file info unavailable")
}

func (errorDirEntry) IsDir() bool {
	return false
}

func (errorDirEntry) Type() fs.FileMode {
	return 0
}

func (entry errorDirEntry) Name() string {
	return string(entry)
}
