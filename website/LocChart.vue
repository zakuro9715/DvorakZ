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

type PackageLines = {
  packagePath: string
  code: number
  test: number
  fixture: number
}

type Snapshot = {
  recordedAt: string
  commitHash?: string
  packages: PackageLines[]
}

const props = defineProps<{ snapshots: Snapshot[] }>()
const selectedPackage = ref('')
const canvas = ref<HTMLCanvasElement | null>(null)
const { isDark } = useData()
const packagePaths = computed(() =>
  [
    ...new Set(
      props.snapshots.flatMap(({ packages }) =>
        packages.map(({ packagePath }) => packagePath),
      ),
    ),
  ].sort(),
)
const categories = [
  { key: 'code', label: 'Code', color: '#626ee2' },
  { key: 'test', label: 'Tests', color: '#198770' },
  { key: 'fixture', label: 'Fixtures', color: '#bd7827' },
] as const

const rows = computed(() => {
  let previousTotal: number | null = null
  return [...props.snapshots]
    .sort((a, b) => a.recordedAt.localeCompare(b.recordedAt))
    .map(({ recordedAt, commitHash, packages }) => {
      const counts = selectedPackage.value
        ? packages.find(
            ({ packagePath }) => packagePath === selectedPackage.value,
          )
        : packages.reduce(
            (sum, pkg) => ({
              code: sum.code + pkg.code,
              test: sum.test + pkg.test,
              fixture: sum.fixture + pkg.fixture,
            }),
            { code: 0, test: 0, fixture: 0 },
          )
      const total = counts ? counts.code + counts.test + counts.fixture : null
      const change =
        total === null || previousTotal === null ? null : total - previousTotal
      previousTotal = total
      return { recordedAt, commitHash, counts, total, change }
    })
})
const number = new Intl.NumberFormat('en')
const signed = new Intl.NumberFormat('en', { signDisplay: 'exceptZero' })
const date = new Intl.DateTimeFormat('en', {
  dateStyle: 'medium',
  timeStyle: 'medium',
  timeZone: 'UTC',
})

watch(
  [canvas, rows, isDark],
  ([target, records], _, onCleanup) => {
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
    const showTime = span < 7 * 24 * 60 * minute
    const axisDate = new Intl.DateTimeFormat('en', {
      timeZone: 'UTC',
      month: '2-digit',
      day: '2-digit',
      ...(showTime
        ? {
            hour: '2-digit',
            minute: '2-digit',
            second: span < 5 * minute && span > 0 ? '2-digit' : undefined,
            fractionalSecondDigits: span > 0 && span < 2000 ? 3 : undefined,
          }
        : { year: 'numeric' }),
    })

    const chart = new Chart<'line', { x: number; y: number | null }[]>(target, {
      type: 'line',
      data: {
        datasets: categories.map(({ key, label, color }, index) => ({
          label,
          borderWidth: 0,
          pointRadius: 0,
          pointHoverRadius: 0,
          backgroundColor: `${color}66`,
          fill: index === 0 ? 'origin' : '-1',
          stack: 'lines',
          data: records.map(({ counts }, index) => ({
            x: timestamps[index],
            y: counts?.[key] ?? null,
          })),
        })),
      },
      options: {
        animation: false,
        maintainAspectRatio: false,
        interaction: { mode: 'index', axis: 'x', intersect: false },
        scales: {
          x: {
            type: 'linear',
            stacked: false,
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
              precision: 0,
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
            stacked: true,
            beginAtZero: true,
            grid: { color: gridColor },
            ticks: { precision: 0, color: textColor },
            title: { display: true, text: 'Lines', color: textColor },
          },
        },
        plugins: {
          tooltip: {
            callbacks: {
              title: ([point]) => `${date.format(point.parsed.x)} UTC`,
              label: (point) =>
                `${point.dataset.label} ${number.format(point.parsed.y)} lines`,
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
    <label class="loc-filter">
      Package
      <select v-model="selectedPackage">
        <option value="">All packages</option>
        <option v-for="path in packagePaths" :key="path" :value="path">
          {{ path }}
        </option>
      </select>
    </label>
    <ul class="loc-legend">
      <li v-for="category in categories" :key="category.key">
        <span
          class="loc-swatch"
          :style="{ backgroundColor: category.color }"
          aria-hidden="true"
        />
        {{ category.label }}
      </li>
    </ul>
    <div class="loc-plot">
      <canvas
        ref="canvas"
        role="img"
        aria-label="Stacked area chart of lines by recording time"
      />
    </div>
    <details>
      <summary>Record details</summary>
      <ol class="loc-chart" aria-label="Line counts in chronological order">
        <li v-for="row in rows" :key="row.recordedAt">
          <div class="loc-label">
            <time :datetime="row.recordedAt">
              {{ date.format(new Date(row.recordedAt)) }} UTC
            </time>
            <code v-if="row.commitHash" :title="row.commitHash">{{
              row.commitHash.slice(0, 7)
            }}</code>
            <strong v-if="row.total !== null"
              >{{ number.format(row.total) }} lines</strong
            >
          </div>
          <template v-if="row.counts && row.total !== null">
            <div class="loc-breakdown">
              <span v-for="category in categories" :key="category.key">
                {{ category.label }}
                {{ number.format(row.counts[category.key]) }}
              </span>
              <span v-if="row.change !== null">
                Change from previous record
                {{ signed.format(row.change) }} lines
              </span>
            </div>
          </template>
          <div v-else class="loc-breakdown">
            Package absent from this record
          </div>
        </li>
      </ol>
    </details>
  </div>
  <p v-else>No line counts recorded yet.</p>
</template>

<style scoped>
.loc-legend,
.loc-chart {
  list-style: none;
  padding: 0;
}

.loc-legend,
.loc-label,
.loc-breakdown {
  display: flex;
  flex-wrap: wrap;
  gap: 0.25rem 1rem;
  align-items: baseline;
}

.loc-legend > li,
.loc-chart > li {
  margin: 0;
}

.loc-legend > li {
  display: flex;
  align-items: center;
  gap: 0.4rem;
}

.loc-chart {
  display: grid;
  gap: 1.15rem;
}

.loc-label {
  justify-content: space-between;
}

.loc-filter {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem;
  align-items: center;
}

.loc-filter select {
  max-width: 100%;
  border: 1px solid var(--vp-c-divider);
  border-radius: 0.3rem;
  padding: 0.3rem 0.6rem;
  background: var(--vp-c-bg-soft);
}

.loc-plot {
  position: relative;
  height: clamp(280px, 52vw, 390px);
}

summary {
  cursor: pointer;
}

.loc-swatch {
  width: 0.75rem;
  height: 0.75rem;
  border-radius: 0.15rem;
}

.loc-breakdown {
  color: var(--vp-c-text-2);
  font-size: 0.8rem;
  font-variant-numeric: tabular-nums;
}
</style>
