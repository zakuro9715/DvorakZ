# Testing

## Strategy

### Coverage

- Aim for at least 80% overall Go statement coverage.
- Aim for at least 90% Go statement coverage on added or modified code in each pull requesat.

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
0x30   # scan code in hex

a b c  # events are separated by space
```

## Integration Tests

- `/examples` contains testable examples. It's just a example.
- `/tests` contains integration tests for the keyboard behavior with config. Cover as many cases as possible includes edge cases.
- `/internal/config/tests` contains integration tests for config parsing and validation. Cover as many cases as possible includes edge cases.

### Behavior Tests

The reusable behavior test runner is provided by
[`testing/behavior`](../testing/behavior/behavior.go). Pass it an `fs.FS`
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


### Config Error Tests

Add a `.toml` file to [`internal/config/tests`](../internal/config/tests).
Place the exact CLI output after `# Output:`, with each line
prefixed by `# `. Preserve the output's indentation.

```toml
[global]
remaps = { "1" = 2 }

# Output:
# [sample.toml:2, 18]: invalid remap destination: expected string, got number
#    2 | remaps = { "1" = 2 }
#      |                  ^
```

## HTML Coverage

```
make test.cov
make open-cov
```

## E2E Test

```sh
go test -tags=e2e ./e2e/...
```
