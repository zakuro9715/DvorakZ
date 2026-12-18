import { execFileSync } from 'node:child_process'
import { copyFileSync, existsSync, mkdirSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const websiteDir = dirname(fileURLToPath(import.meta.url))
const repoDir = dirname(websiteDir)
const outDir = join(websiteDir, 'public', 'simulator')

mkdirSync(outDir, { recursive: true })

const goRoot = execFileSync('go', ['env', 'GOROOT'], {
  cwd: repoDir,
  encoding: 'utf8',
}).trim()

const wasmExecCandidates = [
  join(goRoot, 'lib', 'wasm', 'wasm_exec.js'),
  join(goRoot, 'misc', 'wasm', 'wasm_exec.js'),
]
const wasmExecSrc = wasmExecCandidates.find((path) => existsSync(path))
if (!wasmExecSrc) {
  throw new Error(`Could not find wasm_exec.js under GOROOT (${goRoot})`)
}

copyFileSync(wasmExecSrc, join(outDir, 'wasm_exec.js'))

execFileSync(
  'go',
  ['build', '-o', resolve(outDir, 'dvorakz.wasm'), './cmd/simulator'],
  {
    cwd: repoDir,
    stdio: 'inherit',
    env: {
      ...process.env,
      GOOS: 'js',
      GOARCH: 'wasm',
    },
  },
)
