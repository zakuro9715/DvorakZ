import { execFile } from 'node:child_process'
import { appendFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { promisify } from 'node:util'

const run = promisify(execFile)
const modulePrefix = 'github.com/zakuro9715/DvorakZ/'

async function loadReport(repoDir) {
  const wslPath = /^\\\\(?:wsl\.localhost|wsl\$)\\([^\\]+)\\(.*)$/i.exec(
    repoDir,
  )
  if (process.platform === 'win32' && wslPath) {
    const [, distribution, path] = wslPath
    const { stdout } = await run(
      'wsl.exe',
      [
        '--distribution',
        distribution,
        '--cd',
        '/' + path.replaceAll('\\', '/'),
        '--exec',
        'sh',
        '-lc',
        'arch=$(go env GOHOSTARCH) && GOOS=linux GOARCH="$arch" exec go run ./cmd/tools/loc',
      ],
      { encoding: 'utf8' },
    )
    return stdout
  }

  const { stdout: host } = await run('go', ['env', 'GOHOSTOS', 'GOHOSTARCH'], {
    cwd: repoDir,
    encoding: 'utf8',
  })
  const [GOOS, GOARCH] = host.trim().split(/\r?\n/)
  const { stdout } = await run('go', ['run', './cmd/tools/loc'], {
    cwd: repoDir,
    encoding: 'utf8',
    env: { ...process.env, GOOS, GOARCH },
  })
  return stdout
}

const stdout = await loadReport(fileURLToPath(new URL('..', import.meta.url)))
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
