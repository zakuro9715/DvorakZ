<script setup>
import { data as benchmarks } from './benchmark.data.ts'
import { data as lines } from './loc.data.ts'
import BenchmarkChart from './BenchmarkChart.vue'
import LocChart from './LocChart.vue'
</script>

# Dashboard

## Lines of code over time

<LocChart :snapshots="lines" />

## Benchmarks over time

<BenchmarkChart :snapshots="benchmarks" />
