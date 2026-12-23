# Tools

There are tools in the `cmd/tools` directory.

## gocov2lcov

Converts a Go test coverage profile to LCOV line coverage.

```sh
go run ./cmd/tools/gocov2lcov coverage.out lcov.info
```

## loc

Reports implementation, test, and fixture line counts for each Go package.
The final row shows the total for each column.

```sh
go run ./cmd/tools/loc
```

Run `task loc.record` from the repository root to append a timestamped
snapshot to [/website/loc-history.jsonl](/website/loc-history.jsonl). The
website's line-count page plots the committed snapshots.
Each new snapshot includes the full Git `HEAD` commit hash captured before counting.

## Benchmark history

Run `task bench.record` from the repository root to run the dashboard benchmark
suite and append a timestamped snapshot to
[/website/benchmark-history.jsonl](/website/benchmark-history.jsonl).
Each new snapshot includes the full Git `HEAD` commit hash captured before benchmarking.
The dashboard plots time, bytes, and allocations per operation. It stacks all
benchmarks by default and lets you select a single benchmark. Record on the
same machine and Go toolchain for comparable results.
