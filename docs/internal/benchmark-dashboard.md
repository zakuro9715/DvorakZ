# Benchmark Dashboard

`task bench.record` runs the fixtures in [/benchmarks](/benchmarks) with Go's
benchmark memory metrics enabled. The recorder appends one JSON Lines entry
after a successful run. Each new entry contains the UTC timestamp, the full Git
`HEAD` commit hash captured before the run, operating system, architecture, CPU,
and per-benchmark values for `ns/op`, `B/op`, and `allocs/op`.
Benchmark names retain Go's parallelism suffix.

VitePress watches [/website/benchmark-history.jsonl](/website/benchmark-history.jsonl).
The dashboard groups snapshots by operating system, architecture, and CPU.
Within the selected group, the chart stacks all benchmarks by default and the
record table shows their totals. Missing benchmarks contribute nothing to the
stack. When a single benchmark is selected, a snapshot without that benchmark
produces a gap in the series.
