import { execFile } from 'node:child_process'
import { appendFile } from 'node:fs/promises'
import { promisify } from 'node:util'

const run = promisify(execFile)
const options = { cwd: new URL('..', import.meta.url), encoding: 'utf8' }
const { stdout: revision } = await run('git', ['rev-parse', 'HEAD'], options)
const commitHash = revision.trim()

const { stdout } = await run(
  'task',
  ['--silent', 'bench', '--', '-count=1'],
  options,
)

const lines = stdout.split(/\r?\n/)
const headers = Object.fromEntries(
  [...stdout.matchAll(/^(goos|goarch|cpu): (.+)$/gm)].map(([, key, value]) => [
    key,
    value,
  ]),
)
const { goos, goarch, cpu = 'Unknown CPU' } = headers
if (!goos || !goarch) throw new Error('Missing benchmark platform')

const benchmarks = lines
  .filter((line) => /^Benchmark\S+\s+\d+\s/.test(line))
  .map((line) => {
    const [name, , ...fields] = line.trim().split(/\s+/)
    const metrics = {}
    for (let i = 0; i + 1 < fields.length; i += 2) {
      metrics[fields[i + 1]] = Number(fields[i])
    }
    const nsPerOp = metrics['ns/op']
    const bytesPerOp = metrics['B/op']
    const allocsPerOp = metrics['allocs/op']
    if (![nsPerOp, bytesPerOp, allocsPerOp].every(Number.isFinite)) {
      throw new Error(`Missing benchmark metrics for ${name}`)
    }
    return { name, nsPerOp, bytesPerOp, allocsPerOp }
  })

if (!benchmarks.length) throw new Error('The report contains no benchmarks')

const recordedAt = new Date().toISOString()
await appendFile(
  new URL('./benchmark-history.jsonl', import.meta.url),
  JSON.stringify({ recordedAt, commitHash, goos, goarch, cpu, benchmarks }) +
    '\n',
)
console.log(`Recorded ${benchmarks.length} benchmarks at ${recordedAt}`)
