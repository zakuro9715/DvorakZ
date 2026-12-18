# Tools

There are tools in the `cmd/tools` directory.

## gocov2lcov

Converts a Go test coverage profile to LCOV line coverage.

```sh
go run ./cmd/tools/gocov2lcov coverage.out lcov.info
```

## loc

Reports implementation, test, and fixture line counts for each Go package.

```sh
go run ./cmd/tools/loc
```

Run `task loc.record` from the repository root to append a timestamped
snapshot to [/website/loc-history.jsonl](/website/loc-history.jsonl). The
website's line-count page plots the committed snapshots.
