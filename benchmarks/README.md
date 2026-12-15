# Benchmarks

This directory contains representative benchmarks for DvorakZ configuration parsing and input processing.

## Running Benchmarks

```sh
task bench
```

Or run directly with `go test`:

```sh
go test -bench=. -benchmem -run='^$' ./benchmarks/...
```

Filter to a specific stage or fixture:

```sh
go test -bench=/config$ -benchmem -run='^$' ./benchmarks/...
go test -bench=/dvorak.toml -benchmem -run='^$' ./benchmarks/...
```

## Benchmark Suite

| Fixture | What It Measures |
| --- | --- |
| [/benchmarks/empty.toml](/benchmarks/empty.toml) | Baseline cost with an empty configuration and passthrough key handling. |
| [/benchmarks/simple-remap.toml](/benchmarks/simple-remap.toml) | Minimal single-stage 1:1 key remaps in `[global.remaps]` alongside unmapped passthrough keys. |
| [/benchmarks/dvorak.toml](/benchmarks/dvorak.toml) | Parsing a 60-key ANSI `[src]` and multiline `[dvorak]` layout definition, and continuous typing throughput over full-layout bindings. |
| [/benchmarks/modifiers.toml](/benchmarks/modifiers.toml) | Modifier key remapping (`caps = "ctrl"`), single- and multi-modifier chord matching (`M-a`, `C-h`, `C-S-a`), and modifier suppression/restoration. |
| [/benchmarks/layers.toml](/benchmarks/layers.toml) | Multi-layer resolution across four layers (`base`, `nav`, `sym`, `fn`), stacked `layer-toggle` holds, and `layer-switch` base transitions. |
| [/benchmarks/actions.toml](/benchmarks/actions.toml) | Action execution paths: `keys`, `send-keys`, nested `multi` macro expansion, `delay` scheduling with simulated clock advancement, `noop`, and `passthrough`. |
| [/benchmarks/include.toml](/benchmarks/include.toml) | Resolving and merging multiple `include` files from [/benchmarks/includes](/benchmarks/includes) combined with a realistic Dvorak, navigation-layer, and chord workload. |
| [/benchmarks/complex.toml](/benchmarks/complex.toml) | Single-file high-load stress case (without `include`): 4-stage full-chain mapping, six 60-key layers, array-of-tables remap merges, high-fanout modifier chords with suppression and rollover, 3-deep stacked `layer-toggle` with repeat reprioritization and out-of-order release, `layer-switch`, high-fan-in (8x per level) compact mesh diamond-DAG `multi` actions hitting the parser limits (4,096 referenced steps per action and ~65k total expanded cost across the config, executing 28,000+ steps per iteration), chord-triggered `multi` with modifier unsuppression and `releasePending`, delayed `multi` repeat with `passthrough` + `layer-toggle`, concurrent in-flight delayed `multi` timers, and key repeats. |
