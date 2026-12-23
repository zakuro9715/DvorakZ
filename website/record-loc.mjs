import { execFile } from 'node:child_process'
import { appendFile } from 'node:fs/promises'
import { promisify } from 'node:util'

const modulePrefix = 'github.com/zakuro9715/DvorakZ/'
const run = promisify(execFile)
const options = { cwd: new URL('..', import.meta.url), encoding: 'utf8' }
const { stdout: revision } = await run('git', ['rev-parse', 'HEAD'], options)
const commitHash = revision.trim()

const { stdout } = await run('task', ['--silent', 'loc'], options)
const [header, ...rows] = stdout.trim().split(/\r?\n/)
if (!/^Package\s+Code\s+Test\s+Fixture$/.test(header)) {
  throw new Error('Unexpected loc report header')
}

if (/^Total\s+\d+\s+\d+\s+\d+$/.test(rows.at(-1))) rows.pop()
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
  JSON.stringify({ recordedAt, commitHash, packages }) + '\n',
)
console.log(`Recorded ${packages.length} packages at ${recordedAt}`)
