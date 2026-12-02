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

Create one `.toml` file in `internal/keyboard/tests` for each test case.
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

Run these fixtures with `go test ./internal/keyboard/tests`.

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
