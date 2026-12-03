# Testing

## Testing library

### Example

[testing/example_test.go](../testing/example_test.go)

### API

```
go doc -all testing/env
```

#### DSL

Shared DSL to describe key event for Methods.

```
# comment
a:down # down key
a:up   # up key
a      # same as `key:down key:up`
0x30   # scan code in hex

a b c  # events are separated by space
```

## Config and Behavior Tests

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

Create one `.toml` file in the fixture directory for each test case. The
keyboard behavior fixtures are in [`tests`](../tests).
Start with the DvorakZ configuration for the test, then write the input and expected output as TOML comments.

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

Run these fixtures with `go test ./tests`.

## Config Error Tests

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
