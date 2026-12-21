<script setup lang="ts">
import {
  Chart,
  Filler,
  LineController,
  LineElement,
  LinearScale,
  PointElement,
  Tooltip,
} from 'chart.js'
import { useData } from 'vitepress'
import { computed, ref, watch } from 'vue'

Chart.register(
  Filler,
  LineController,
  LineElement,
  LinearScale,
  PointElement,
  Tooltip,
)

type Benchmark = {
  name: string
  nsPerOp: number
  bytesPerOp: number
  allocsPerOp: number
}

type Snapshot = {
  recordedAt: string
  commitHash?: string
  goos: string
  goarch: string
  cpu: string
  benchmarks: Benchmark[]
}

const metrics = {
  nsPerOp: { label: 'Time per operation', unit: 'ns/op' },
  bytesPerOp: { label: 'Bytes per operation', unit: 'B/op' },
  allocsPerOp: { label: 'Allocations per operation', unit: 'allocs/op' },
} as const

const props = defineProps<{ snapshots: Snapshot[] }>()
const { isDark } = useData()
const canvas = ref<HTMLCanvasElement | null>(null)
const selectedEnvironment = ref('')
const selectedBenchmark = ref('')
const selectedMetric = ref<keyof typeof metrics>('nsPerOp')
const metric = computed(() => metrics[selectedMetric.value])

const environmentLabel = ({ goos, goarch, cpu }: Snapshot) =>
  `${goos}/${goarch} · ${cpu}`
const snapshots = computed(() =>
  [...props.snapshots].sort((a, b) => a.recordedAt.localeCompare(b.recordedAt)),
)
const environments = computed(() => [
  ...new Set(snapshots.value.map(environmentLabel)),
])
const environment = computed(() => {
  const latest = snapshots.value.at(-1)
  return (
    environments.value.find((name) => name === selectedEnvironment.value) ??
    (latest ? environmentLabel(latest) : '')
  )
})
const runs = computed(() =>
  snapshots.value.filter(
    (snapshot) => environmentLabel(snapshot) === environment.value,
  ),
)
const benchmarks = computed(() =>
  [
    ...new Set(
      runs.value.flatMap((run) => run.benchmarks.map(({ name }) => name)),
    ),
  ].sort(),
)
const benchmark = computed(() =>
  benchmarks.value.includes(selectedBenchmark.value)
    ? selectedBenchmark.value
    : '',
)
const benchmarkLabel = (name: string) =>
  name.replace(/^BenchmarkBehavior\//, '')
const rows = computed(() =>
  runs.value.map(({ recordedAt, commitHash, benchmarks }) => {
    const results = new Map(benchmarks.map((result) => [result.name, result]))
    const result = benchmark.value
      ? results.get(benchmark.value)
      : benchmarks.reduce(
          (total, entry) => ({
            nsPerOp: total.nsPerOp + entry.nsPerOp,
            bytesPerOp: total.bytesPerOp + entry.bytesPerOp,
            allocsPerOp: total.allocsPerOp + entry.allocsPerOp,
          }),
          { nsPerOp: 0, bytesPerOp: 0, allocsPerOp: 0 },
        )
    return { recordedAt, commitHash, results, result }
  }),
)

const number = new Intl.NumberFormat('en', { maximumFractionDigits: 3 })
const date = new Intl.DateTimeFormat('en', {
  dateStyle: 'medium',
  timeStyle: 'medium',
  timeZone: 'UTC',
})

watch(
  [canvas, rows, benchmark, benchmarks, selectedMetric, isDark],
  ([target, records, name, names, key], _, onCleanup) => {
    if (!target || !records.length) return

    const style = getComputedStyle(target)
    const textColor = style.getPropertyValue('--vp-c-text-2').trim()
    const gridColor = style.getPropertyValue('--vp-c-divider').trim()
    const timestamps = records.map(({ recordedAt }) => Date.parse(recordedAt))
    const commits = new Map(
      records.map(({ commitHash }, index) => [timestamps[index], commitHash]),
    )
    const first = timestamps[0]
    const last = timestamps[timestamps.length - 1]
    const minute = 60_000
    const span = last - first
    const axisDate = new Intl.DateTimeFormat('en', {
      timeZone: 'UTC',
      month: 'short',
      day: 'numeric',
      ...(span < 7 * 24 * 60 * minute
        ? {
            hour: '2-digit',
            minute: '2-digit',
            second: span < 5 * minute ? '2-digit' : undefined,
          }
        : { year: 'numeric' }),
    })
    const { unit } = metrics[key]
    const seriesNames = name ? [name] : names
    const chart = new Chart<'line', { x: number; y: number | null }[]>(target, {
      type: 'line',
      data: {
        datasets: seriesNames.map((series, index) => {
          const hue = (234 + names.indexOf(series) * 137.508) % 360
          const color = `hsl(${hue} 65% 55%)`
          return {
            label: benchmarkLabel(series),
            data: records.map(({ results }, recordIndex) => ({
              x: timestamps[recordIndex],
              y: results.get(series)?.[key] ?? (name ? null : 0),
            })),
            fill: index === 0 ? 'origin' : '-1',
            backgroundColor: `hsl(${hue} 65% 55% / 55%)`,
            borderColor: color,
            borderWidth: 0,
            pointRadius: name || records.length === 1 ? 2 : 0,
            pointHoverRadius: name ? 4 : 0,
            pointBackgroundColor: color,
          }
        }),
      },
      options: {
        animation: false,
        maintainAspectRatio: false,
        interaction: { mode: 'index', axis: 'x', intersect: false },
        scales: {
          x: {
            type: 'linear',
            suggestedMin: span ? undefined : first - 2 * minute,
            suggestedMax: span ? undefined : last + 2 * minute,
            grid: { color: gridColor },
            afterBuildTicks: (scale) => {
              const axisSpan = scale.max - scale.min
              const minSpacing = (128 * axisSpan) / Math.max(scale.width, 1)
              const ticks: { value: number }[] = []
              let next = Infinity
              for (const value of [...commits.keys()].reverse()) {
                if (next - value >= minSpacing) {
                  ticks.push({ value })
                  next = value
                }
              }
              scale.ticks = ticks.reverse()
            },
            ticks: {
              color: textColor,
              maxTicksLimit: 5,
              maxRotation: 0,
              callback: (tick) => {
                const timestamp = Number(tick)
                const commitHash = commits.get(timestamp)
                return [
                  commitHash?.slice(0, 7) ?? '',
                  axisDate.format(timestamp),
                ]
              },
            },
            title: {
              display: true,
              text: 'Recorded at (UTC)',
              color: textColor,
            },
          },
          y: {
            type: 'linear',
            stacked: !name,
            beginAtZero: true,
            grid: { color: gridColor },
            ticks: {
              color: textColor,
              precision: key === 'nsPerOp' ? undefined : 0,
            },
            title: { display: true, text: unit, color: textColor },
          },
        },
        plugins: {
          tooltip: {
            filter: ({ dataIndex, datasetIndex }) =>
              records[dataIndex].results.has(seriesNames[datasetIndex]),
            callbacks: {
              title: ([point]) => `${date.format(point.parsed.x)} UTC`,
              label: (point) =>
                `${point.dataset.label}: ${number.format(point.parsed.y)} ${unit}`,
            },
          },
        },
      },
    })
    onCleanup(() => chart.destroy())
  },
  { flush: 'post' },
)
</script>

<template>
  <div v-if="rows.length">
    <div class="benchmark-filters">
      <label>
        Benchmark
        <select
          :value="benchmark"
          @change="
            selectedBenchmark = ($event.target as HTMLSelectElement).value
          "
        >
          <option value="">All benchmarks</option>
          <option v-for="name in benchmarks" :key="name" :value="name">
            {{ benchmarkLabel(name) }}
          </option>
        </select>
      </label>
      <label>
        Metric
        <select v-model="selectedMetric">
          <option v-for="(option, key) in metrics" :key="key" :value="key">
            {{ option.label }}
          </option>
        </select>
      </label>
      <label v-if="environments.length > 1">
        Environment
        <select
          :value="environment"
          @change="
            selectedEnvironment = ($event.target as HTMLSelectElement).value
          "
        >
          <option v-for="name in environments" :key="name">{{ name }}</option>
        </select>
      </label>
      <span v-else>{{ environment }}</span>
    </div>
    <div class="benchmark-plot">
      <canvas
        ref="canvas"
        role="img"
        :aria-label="
          benchmark
            ? `${benchmarkLabel(benchmark)}: ${metric.label} over time`
            : `All benchmarks stacked by ${metric.unit} over time`
        "
      />
    </div>
    <details>
      <summary>
        {{ benchmark ? 'Benchmark records' : 'Benchmark totals' }}
      </summary>
      <table>
        <thead>
          <tr>
            <th scope="col">Recorded at (UTC)</th>
            <th scope="col">Commit</th>
            <th v-for="option in metrics" :key="option.unit" scope="col">
              {{ option.unit }}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="{ recordedAt, commitHash, result } in rows"
            :key="recordedAt"
          >
            <td>
              <time :datetime="recordedAt">{{
                date.format(new Date(recordedAt))
              }}</time>
            </td>
            <td>
              <code v-if="commitHash" :title="commitHash">{{
                commitHash.slice(0, 7)
              }}</code>
              <span v-else>—</span>
            </td>
            <template v-if="result">
              <td v-for="(option, key) in metrics" :key="option.unit">
                {{ number.format(result[key]) }}
              </td>
            </template>
            <td v-else colspan="3">Benchmark absent from this record</td>
          </tr>
        </tbody>
      </table>
    </details>
  </div>
  <p v-else>No benchmark results recorded yet.</p>
</template>

<style scoped>
.benchmark-filters,
.benchmark-filters label {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.5rem;
}

.benchmark-filters {
  gap: 0.75rem 1rem;
}

.benchmark-filters label {
  max-width: 100%;
}

.benchmark-filters select {
  max-width: 100%;
  border: 1px solid var(--vp-c-divider);
  border-radius: 0.3rem;
  padding: 0.3rem 0.6rem;
  background: var(--vp-c-bg-soft);
}

.benchmark-plot {
  position: relative;
  height: clamp(280px, 52vw, 390px);
}

summary {
  cursor: pointer;
}
</style>
