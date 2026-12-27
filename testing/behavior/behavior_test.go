package behavior

import (
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/testing/env"
)

func TestMutateEvents(t *testing.T) {
	for _, input := range []string{"# comment only", "a # comment", "a:down", "9", `clip:"hello # \"world\""`} {
		t.Run(input, func(t *testing.T) {
			got := mutateEvents(input, rand.New(rand.NewPCG(1, 2)))
			require.Regexp(t, "^[a-z0-9]$", got)
			require.NotEqual(t, strings.Fields(input)[0], got)
			require.Equal(t, got, mutateEvents(input, rand.New(rand.NewPCG(1, 2))))
		})
	}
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

type fatalRecorder struct {
	*testing.T
}

func (recorder fatalRecorder) Fatalf(format string, args ...any) {
	panic(fmt.Sprintf(format, args...))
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
		{
			name: "parses env section",
			text: "[global.remaps.\"env:MODE=1\"]\na = 'b'\n\n# Env:\n\n# MODE=1\n\n# Input:\n# a\n\n# Output:\n# b\n",
			want: "[global.remaps.\"env:MODE=1\"]\na = 'b'\n\na\n\nb\n\n",
		},
		{
			name: "parses env section with blank lines",
			text: "[global]\n# Env:\n   \n# MODE=1\n# Input:\n# a\n# Output:\n# a\n",
			want: "[global]\na\na\n\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config, envVars, input, output, err := parseFixture(tt.text, ".toml")
			if err != nil {
				t.Fatal(err)
			}
			if got := config + input + output; got != tt.want {
				t.Errorf("parseFixture() = %q, want %q", got, tt.want)
			}
			if tt.name == "parses env section" && envVars["MODE"] != "1" {
				t.Errorf("envVars = %#v", envVars)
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
		{
			name: "duplicate input marker",
			text: "# Input:\n# Input:\n# Output:\n",
		},
		{
			name: "unexpected env marker",
			text: "# Input:\n# Env:\n# Output:\n",
		},
		{
			name: "duplicate env marker",
			text: "# Env:\n# A=1\n# Env:\n# Input:\n# Output:\n",
		},
		{
			name: "uncommented env line",
			text: "# Env:\nA=1\n# Input:\n# Output:\n",
		},
		{
			name: "invalid env line format",
			text: "# Env:\n# A\n# Input:\n# Output:\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, _, _, err := parseFixture(tt.text, ".toml"); err == nil {
				t.Fatal("parseFixture accepted invalid fixture")
			}
		})
	}
}

func TestRunMutationRetriesMatchingOutput(t *testing.T) {
	attempts := 0
	runMutation(t, "sample.toml", "[global]\nremaps = { b = \"a\" }", nil, func() (string, string) {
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
		runMutation(t, "sample.toml", "[global]\nremaps = { b = \"a\" }", nil, func() (string, string) {
			return "b", "a"
		})
		return
	}

	require.Contains(t, runFailingTest(t, child), "all 5 mutations matched expected output")
}

func TestRunFixtureReportsConfigDiagnostics(t *testing.T) {
	const config = `[global]
hotkeys = []
remaps = { a = 2 }
`
	const want = `
[invalid.toml:2, 1]: unsupported global field "hotkeys"
   2 | hotkeys = []
     | ^^^^^^^
[invalid.toml:3, 16]: invalid remap destination: expected string, table, or array, got number
   3 | remaps = { a = 2 }
     |                ^`

	require.PanicsWithValue(t, want, func() {
		runFixture(env.New(fatalRecorder{t}).DisableColor(), "invalid.toml", config, nil, "a", "b")
	})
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
