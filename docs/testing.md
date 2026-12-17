# Testing

## Strategy

### Coverage

- Aim for at least 90%+ overall Go statement coverage.
- Aim for at 100% Go statement coverage on added or modified code in each pull requesat.

## Testing library

### API

```
go doc -all testing/env
```

### DSL

Shared DSL to describe key event for Methods.

```
# comment
a:down # down key
a:up   # up key
a      # same as `key:down key:up`
C-a    # same as `ctrl:down a:down a:up ctrl:up`
0x30   # scan code in hex
100ms  # advance simulated clock by duration (e.g. 100ms, 1s; input only)
exit   # expect the keyboard to exit (last token in output only)

a b c  # events are separated by space
```

Use the uppercase prefixes `C-` (Ctrl), `S-` (Shift), and `M-` (Alt)
before a key tap. For example, `C-S-a` presses Ctrl and Shift,
taps A, then releases Shift and Ctrl. Use explicit events for chords that
need to stay held across tokens.

Use `exit` at the end of an expected output to assert that the exit action
ran. The environment stops processing input at that point and releases any
synthetic keys still held. List those final releases before `exit` in
alphabetical order by canonical key name. Use a new environment for another
simulation after exit.

## Integration Tests

- `/examples` contains testable examples. It's just a example.
- `/tests` contains integration tests for the keyboard behavior with config. Cover as many cases as possible includes edge cases.
- [/config/tests](/config/tests) contains integration tests for config parsing and validation. Cover as many cases as possible includes edge cases.

### Behavior Tests

The reusable behavior test runner is provided by
[/testing/behavior/behavior.go](/testing/behavior/behavior.go). Pass it an `fs.FS`
containing TOML fixtures:

```go
import (
	"embed"
	"testing"

	"github.com/zakuro9715/DvorakZ/testing/behavior"
)

//go:embed *.toml
var fixtures embed.FS

func TestConfig(t *testing.T) {
	behavior.Run(t, fixtures)
}
```

- After `# Input:`, write the input events in the DSL.
- After `# Output:`, write the expected events in the DSL, including events that pass through unchanged.
- Prefix each DSL line with `# `. A section with no events can be left empty.

```toml
[global]
remaps = { 'a' = 'b', 'b' = 'a' }

# Input:
# a b c d

# Output:
# b a c d
```

```toml
[global.remaps]
a = [{ keys = 'b' }, '10ms', 'exit']

# Input:
# a:down 10ms

# Output:
# b:down b:up exit
```

### Config Error Tests

Add a `.toml` file to [/config/tests](/config/tests).
Place the exact CLI output after `# Output:`, with each line
prefixed by `# `. Preserve the output's indentation.

```toml
[global]
remaps = { "1" = 2 }

# Output:
# [sample.toml:2, 18]: invalid remap destination: expected string, table, or array, got number
#    2 | remaps = { "1" = 2 }
#      |                  ^
```

## HTML Coverage

```sh
task test.cov
open coverage/index.html
```

## E2E Test

```sh
task test.e2e
```
