import { execFile } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { promisify } from 'node:util'

const run = promisify(execFile)
const repoDir = fileURLToPath(new URL('..', import.meta.url))

export async function runHostGo(args) {
  const wslPath = /^\\\\(?:wsl\.localhost|wsl\$)\\([^\\]+)\\(.*)$/i.exec(
    repoDir,
  )
  if (process.platform === 'win32' && wslPath) {
    const [, distribution, path] = wslPath
    return run(
      'wsl.exe',
      [
        '--distribution',
        distribution,
        '--cd',
        '/' + path.replaceAll('\\', '/'),
        '--exec',
        'sh',
        '-lc',
        'arch=$(go env GOHOSTARCH) && GOOS=linux GOARCH="$arch" exec go "$@"',
        'go',
        ...args,
      ],
      { encoding: 'utf8' },
    )
  }

  const { stdout: host } = await run('go', ['env', 'GOHOSTOS', 'GOHOSTARCH'], {
    cwd: repoDir,
    encoding: 'utf8',
  })
  const [GOOS, GOARCH] = host.trim().split(/\r?\n/)
  return run('go', args, {
    cwd: repoDir,
    encoding: 'utf8',
    env: { ...process.env, GOOS, GOARCH },
  })
}
