export type ConfigFormat = 'toml' | 'dvk'

export type EventSource = 'input' | 'synthetic' | 'passthrough' | 'control'

export interface LogEvent {
  seq: number
  source: EventSource
  key?: string
  kind: string
  text?: string
  disposition?: string
  repeat?: boolean
  message?: string
}

export interface StateSnapshot {
  defaultLayer: string
  baseLayer: string
  activeLayer: string
  toggledLayers: string[]
  layers: string[]
  paused: boolean
  exited: boolean
  activeModifiers: string[]
}

export type BindingKind =
  | 'passthrough'
  | 'remap'
  | 'layer-toggle'
  | 'layer-switch'
  | 'action'
  | 'control'
  | 'noop'

export interface BindingInfo {
  kind: BindingKind
  label: string
  detail?: string
}

export interface Update {
  state: StateSnapshot
  bindings: Record<string, BindingInfo>
  physicalPressed: string[]
  outputPressed: string[]
  events: LogEvent[]
}

export interface Diagnostic {
  path?: string
  line: number
  column: number
  length: number
  lineText?: string
  message: string
  field?: string
}

export interface ConfigResult {
  ok: boolean
  error?: string
  diagnostics?: Diagnostic[]
  update?: Update
}

export interface SimulatorBridge {
  setPreviewKeys(keys: string[]): Update
  loadConfig(source: string, format: ConfigFormat): ConfigResult
  handleKey(keyName: string, pressed: boolean): Update
  releaseAll(): Update
  reset(): Update
  snapshot(): Update
  setOnUpdate(handler: ((update: Update) => void) | null): void
}
