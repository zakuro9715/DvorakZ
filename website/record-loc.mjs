import { appendFile } from 'node:fs/promises'
import { runHostGo } from './run-host-go.mjs'

const modulePrefix = 'github.com/zakuro9715/DvorakZ/'
const { stdout } = await runHostGo(['run', './cmd/tools/loc'])
const [header, ...rows] = stdout.trim().split(/\r?\n/)
if (!/^Package\s+Code\s+Test\s+Fixture$/.test(header)) {
  throw new Error('Unexpected loc report header')
}

if (!rows.length) throw new Error('The loc report contains no packages')

const packages = rows.map((row) => {
  const match = /^(\S+)\s+(\d+)\s+(\d+)\s+(\d+)$/.exec(row)
  if (!match) {
    throw new Error(`Invalid loc report row: ${row}`)
  }

  const [, packagePath, code, test, fixture] = match
  return {
    packagePath: packagePath.startsWith(modulePrefix)
      ? packagePath.slice(modulePrefix.length)
      : packagePath,
    code: Number(code),
    test: Number(test),
    fixture: Number(fixture),
  }
})

const recordedAt = new Date().toISOString()
await appendFile(
  new URL('./loc-history.jsonl', import.meta.url),
  JSON.stringify({ recordedAt, packages }) + '\n',
)
console.log(`Recorded ${packages.length} packages at ${recordedAt}`)
