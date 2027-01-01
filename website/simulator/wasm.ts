import { withBase } from 'vitepress'
import type {
  ConfigFormat,
  ConfigResult,
  KeyboardLayoutData,
  SimulatorBridge,
  TextBufferState,
  Update,
} from './types'

interface RawSimulatorAPI {
  keyboardLayout(): string
  loadConfig(source: string, format: ConfigFormat): string
  handleKey(keyName: string, pressed: boolean): string
  releaseAll(): string
  reset(): string
  snapshot(): string
  clearText(): string
  setOnUpdate(callback: ((updateJSON: string) => void) | null): void
}

interface GoConstructor {
  new (): {
    importObject: WebAssembly.Imports
    run(instance: WebAssembly.Instance): Promise<void>
  }
}

declare global {
  interface Window {
    Go?: GoConstructor
    __dvorakzSimulator?: RawSimulatorAPI
    __dvorakzSimulatorReady?: () => void
  }
}

let bridgePromise: Promise<SimulatorBridge> | null = null

function loadScript(src: string): Promise<void> {
  return new Promise((resolve, reject) => {
    if (window.Go) {
      resolve()
      return
    }
    const existing = document.querySelector<HTMLScriptElement>(
      `script[data-dvorakz-wasm-exec="true"]`,
    )
    if (existing) {
      existing.addEventListener('load', () => resolve(), { once: true })
      existing.addEventListener(
        'error',
        () => reject(new Error(`Failed to load ${src}`)),
        { once: true },
      )
      return
    }
    const script = document.createElement('script')
    script.src = src
    script.dataset.dvorakzWasmExec = 'true'
    script.onload = () => resolve()
    script.onerror = () => reject(new Error(`Failed to load ${src}`))
    document.head.appendChild(script)
  })
}

async function instantiateWasm(
  url: string,
  importObject: WebAssembly.Imports,
): Promise<WebAssembly.WebAssemblyInstantiatedSource> {
  const response = await fetch(url)
  if (!response.ok) {
    throw new Error(
      `Failed to fetch ${url}: ${response.status} ${response.statusText}`,
    )
  }
  if (typeof WebAssembly.instantiateStreaming === 'function') {
    try {
      return await WebAssembly.instantiateStreaming(
        response.clone(),
        importObject,
      )
    } catch {
      // Fall back to ArrayBuffer instantiation if MIME type is not application/wasm.
    }
  }
  const bytes = await response.arrayBuffer()
  return WebAssembly.instantiate(bytes, importObject)
}

function parseOrThrow<T>(raw: string): T {
  const parsed = JSON.parse(raw) as T & { error?: string }
  if (
    parsed &&
    typeof parsed === 'object' &&
    'error' in parsed &&
    !('ok' in parsed) &&
    typeof parsed.error === 'string'
  ) {
    throw new Error(parsed.error)
  }
  return parsed
}

function wrapBridge(api: RawSimulatorAPI): SimulatorBridge {
  return {
    keyboardLayout() {
      return parseOrThrow<KeyboardLayoutData>(api.keyboardLayout())
    },
    loadConfig(source, format) {
      return JSON.parse(api.loadConfig(source, format)) as ConfigResult
    },
    handleKey(keyName, pressed) {
      return parseOrThrow<Update>(api.handleKey(keyName, pressed))
    },
    releaseAll() {
      return parseOrThrow<Update>(api.releaseAll())
    },
    reset() {
      return parseOrThrow<Update>(api.reset())
    },
    snapshot() {
      return parseOrThrow<Update>(api.snapshot())
    },
    clearText() {
      return parseOrThrow<TextBufferState>(api.clearText())
    },
    setOnUpdate(handler) {
      if (!handler) {
        api.setOnUpdate(null)
        return
      }
      api.setOnUpdate((updateJSON) => {
        handler(parseOrThrow<Update>(updateJSON))
      })
    },
  }
}

export function loadSimulator(): Promise<SimulatorBridge> {
  if (typeof window === 'undefined') {
    return Promise.reject(
      new Error('Simulator WASM can only run in the browser'),
    )
  }
  if (bridgePromise) {
    return bridgePromise
  }

  bridgePromise = (async () => {
    const wasmExecUrl = withBase('/simulator/wasm_exec.js')
    const wasmUrl = withBase('/simulator/dvorakz.wasm')
    await loadScript(wasmExecUrl)

    const GoCtor = window.Go
    if (!GoCtor) {
      throw new Error('Go WebAssembly runtime (wasm_exec.js) did not register')
    }
    const go = new GoCtor()

    const readyPromise = new Promise<void>((resolve) => {
      if (window.__dvorakzSimulator) {
        resolve()
        return
      }
      window.__dvorakzSimulatorReady = () => {
        window.__dvorakzSimulatorReady = undefined
        resolve()
      }
    })

    const { instance } = await instantiateWasm(wasmUrl, go.importObject)
    void go.run(instance)
    await readyPromise

    if (!window.__dvorakzSimulator) {
      throw new Error('Simulator WASM bridge failed to initialize')
    }
    return wrapBridge(window.__dvorakzSimulator)
  })().catch((err) => {
    bridgePromise = null
    throw err
  })

  return bridgePromise
}
