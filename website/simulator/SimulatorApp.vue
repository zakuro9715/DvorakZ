<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import VirtualKeyboard from './VirtualKeyboard.vue'
import {
  ALL_PREVIEW_KEYS,
  applyOutputKeyToText,
  codeToKeyName,
  insertText,
  type TextBufferState,
} from './keymap'
import { PRESETS } from './presets'
import type {
  BindingInfo,
  ConfigFormat,
  Diagnostic,
  LogEvent,
  SimulatorBridge,
  StateSnapshot,
  Update,
} from './types'
import { loadSimulator } from './wasm'
import { highlightDvk } from './dvkHighlight'
import { highlightToml } from './tomlHighlight'

const MAX_LOG_ENTRIES = 300

const bridge = ref<SimulatorBridge | null>(null)
const loadError = ref('')
const loading = ref(true)

const selectedPresetId = ref(PRESETS[0].id)
const configFormat = ref<ConfigFormat>('dvk')
const configSource = ref(PRESETS[0].sources.dvk)
const configOpen = ref(false)
const configValid = ref(true)
const configError = ref('')
const configDiagnostics = ref<Diagnostic[]>([])
const editorHighlight = ref<HTMLElement | null>(null)
const highlightedConfig = computed(() =>
  configFormat.value === 'dvk'
    ? highlightDvk(configSource.value)
    : highlightToml(configSource.value),
)

const state = ref<StateSnapshot>({
  defaultLayer: '',
  baseLayer: '',
  activeLayer: '',
  toggledLayers: [],
  layers: [],
  paused: false,
  exited: false,
  activeModifiers: [],
})
const bindings = ref<Record<string, BindingInfo>>({})
const physicalPressed = ref<Set<string>>(new Set())
const outputPressed = ref<Set<string>>(new Set())
// Keys held on the real keyboard, highlighted regardless of focus or engine state.
const typedKeys = ref<Set<string>>(new Set())
const highlightedKeys = computed(
  () => new Set([...physicalPressed.value, ...typedKeys.value]),
)
const latchedKeys = ref<Set<string>>(new Set())

const events = ref<LogEvent[]>([])
const logFilter = ref<'all' | 'output'>('all')
const logContainer = ref<HTMLElement | null>(null)

const captureFocused = ref(false)
const textBuffer = ref<TextBufferState>({
  text: '',
  cursor: 0,
  capsLock: false,
})

const selectedPreset = computed(() =>
  PRESETS.find((preset) => preset.id === selectedPresetId.value),
)

const filteredEvents = computed(() => {
  if (logFilter.value === 'output') {
    return events.value.filter(
      (ev) =>
        ev.source === 'synthetic' ||
        ev.source === 'passthrough' ||
        ev.source === 'control',
    )
  }
  return events.value
})

let configTimer: ReturnType<typeof setTimeout> | null = null

function applyUpdate(update: Update) {
  const replayOutput = new Set(outputPressed.value)
  state.value = update.state
  bindings.value = update.bindings
  physicalPressed.value = new Set(update.physicalPressed)
  outputPressed.value = new Set(update.outputPressed)

  if (update.state.exited && latchedKeys.value.size > 0) {
    latchedKeys.value = new Set()
  }

  let nextBuffer = textBuffer.value
  for (const ev of update.events) {
    if (ev.text) {
      nextBuffer = insertText(nextBuffer, ev.text)
    } else if (
      (ev.source === 'synthetic' || ev.source === 'passthrough') &&
      ev.key
    ) {
      if (ev.kind === 'press') {
        replayOutput.add(ev.key)
        nextBuffer = applyOutputKeyToText(nextBuffer, ev.key, replayOutput)
      } else if (ev.kind === 'release') {
        replayOutput.delete(ev.key)
      }
    }
  }
  textBuffer.value = nextBuffer

  if (update.events.length > 0) {
    const merged = [...events.value, ...update.events]
    events.value =
      merged.length > MAX_LOG_ENTRIES
        ? merged.slice(merged.length - MAX_LOG_ENTRIES)
        : merged
    void nextTick(() => {
      if (logContainer.value) {
        logContainer.value.scrollTop = logContainer.value.scrollHeight
      }
    })
  }
}

function applyConfig(source: string) {
  if (!bridge.value) return
  const result = bridge.value.loadConfig(source, configFormat.value)
  configValid.value = result.ok
  configError.value = result.error ?? ''
  configDiagnostics.value = result.diagnostics ?? []
  if (result.ok && result.update) {
    applyUpdate(result.update)
  }
}

watch(configSource, (nextSource) => {
  if (!bridge.value) return
  if (configTimer) {
    clearTimeout(configTimer)
  }
  configTimer = setTimeout(() => {
    applyConfig(nextSource)
  }, 200)
})

function selectPreset(id: string) {
  selectedPresetId.value = id
  const preset = PRESETS.find((item) => item.id === id)
  if (!preset) return
  if (configTimer) {
    clearTimeout(configTimer)
    configTimer = null
  }
  const source = preset.sources[configFormat.value]
  configSource.value = source
  if (bridge.value) {
    latchedKeys.value = new Set()
    applyUpdate(bridge.value.reset())
    applyConfig(source)
    events.value = []
  }
}

function selectFormat(format: ConfigFormat) {
  const previous = configFormat.value
  configFormat.value = format
  // Keep edited text, which the user may be replacing with the other format.
  if (configSource.value === selectedPreset.value?.sources[previous]) {
    configSource.value = selectedPreset.value.sources[format]
  }
  if (configTimer) {
    clearTimeout(configTimer)
    configTimer = null
  }
  applyConfig(configSource.value)
}

function toggleFormat() {
  selectFormat(configFormat.value === 'dvk' ? 'toml' : 'dvk')
}

function toggleLogFilter() {
  logFilter.value = logFilter.value === 'all' ? 'output' : 'all'
}

function handleKeyTransition(keyName: string, pressed: boolean) {
  if (!bridge.value) return
  applyUpdate(bridge.value.handleKey(keyName, pressed))
}

function toggleLatch(keyName: string) {
  if (!bridge.value) return
  const next = new Set(latchedKeys.value)
  if (next.has(keyName)) {
    next.delete(keyName)
    latchedKeys.value = next
    applyUpdate(bridge.value.handleKey(keyName, false))
  } else {
    next.add(keyName)
    latchedKeys.value = next
    if (!physicalPressed.value.has(keyName)) {
      applyUpdate(bridge.value.handleKey(keyName, true))
    }
  }
}

function releaseAllKeys() {
  if (!bridge.value) return
  latchedKeys.value = new Set()
  applyUpdate(bridge.value.releaseAll())
}

function resetEngine() {
  if (!bridge.value) return
  latchedKeys.value = new Set()
  applyUpdate(bridge.value.reset())
}

function clearTextBuffer() {
  textBuffer.value = {
    text: '',
    cursor: 0,
    capsLock: textBuffer.value.capsLock,
  }
}

function clearLog() {
  events.value = []
}

function syncEditorScroll(event: Event) {
  const target = event.target as HTMLTextAreaElement | null
  if (!target || !editorHighlight.value) return
  editorHighlight.value.scrollTop = target.scrollTop
  editorHighlight.value.scrollLeft = target.scrollLeft
}

function onCaptureKeyDown(event: KeyboardEvent) {
  const keyName = codeToKeyName(event.code)
  if (!keyName) return
  event.preventDefault()
  event.stopPropagation()
  handleKeyTransition(keyName, true)
}

function onCaptureKeyUp(event: KeyboardEvent) {
  const keyName = codeToKeyName(event.code)
  if (!keyName) return
  event.preventDefault()
  event.stopPropagation()
  if (latchedKeys.value.has(keyName)) {
    return
  }
  handleKeyTransition(keyName, false)
}

function onWindowKeyDown(event: KeyboardEvent) {
  const keyName = codeToKeyName(event.code)
  if (!keyName) return
  typedKeys.value.add(keyName)
  // Keep the virtual keyboard in view instead of scrolling the page.
  if (event.code === 'Space' && event.target === document.body) {
    event.preventDefault()
  }
}

function onWindowKeyUp(event: KeyboardEvent) {
  // macOS does not send keyup for keys released while Command is held.
  if (event.key === 'Meta') {
    typedKeys.value.clear()
    return
  }
  const keyName = codeToKeyName(event.code)
  if (keyName) typedKeys.value.delete(keyName)
}

function onWindowBlur() {
  typedKeys.value.clear()
  captureFocused.value = false
  if (physicalPressed.value.size > 0 || latchedKeys.value.size > 0) {
    releaseAllKeys()
  }
}

onMounted(async () => {
  window.addEventListener('keydown', onWindowKeyDown, true)
  window.addEventListener('keyup', onWindowKeyUp, true)
  window.addEventListener('blur', onWindowBlur)
  try {
    const sim = await loadSimulator()
    bridge.value = sim
    sim.setOnUpdate((update) => {
      applyUpdate(update)
    })
    applyUpdate(sim.setPreviewKeys(ALL_PREVIEW_KEYS))
    applyConfig(configSource.value)
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : String(err)
  } finally {
    loading.value = false
  }
})

onUnmounted(() => {
  window.removeEventListener('keydown', onWindowKeyDown, true)
  window.removeEventListener('keyup', onWindowKeyUp, true)
  window.removeEventListener('blur', onWindowBlur)
  if (configTimer) {
    clearTimeout(configTimer)
  }
  if (bridge.value) {
    bridge.value.setOnUpdate(null)
    bridge.value.releaseAll()
  }
})

function sourceBadgeLabel(ev: LogEvent): string {
  switch (ev.source) {
    case 'input':
      return 'IN'
    case 'synthetic':
      return 'OUT'
    case 'passthrough':
      return 'PASS'
    case 'control':
      return 'CTRL'
  }
}
</script>

<template>
  <div class="sim-page">
    <div class="sim-header">
      <h1>DvorakZ Simulator</h1>

      <div class="sim-actions">
        <button
          type="button"
          class="sim-btn"
          :disabled="!bridge"
          @click="releaseAllKeys"
        >
          Release All
        </button>
        <button
          type="button"
          class="sim-btn sim-btn-primary"
          :disabled="!bridge"
          @click="resetEngine"
        >
          Reset
        </button>
      </div>
    </div>

    <div v-if="loading" class="sim-banner sim-banner-info">
      Loading Go WebAssembly keyboard engine...
    </div>
    <div v-else-if="loadError" class="sim-banner sim-banner-error">
      Failed to initialize simulator WASM: {{ loadError }}
    </div>

    <div class="sim-status-section">
      <div class="sim-toolbar">
        <label class="sim-preset-label">
          <span>Preset</span>
          <select
            :value="selectedPresetId"
            :disabled="loading || Boolean(loadError)"
            @change="selectPreset(($event.target as HTMLSelectElement).value)"
          >
            <option
              v-for="preset in PRESETS"
              :key="preset.id"
              :value="preset.id"
            >
              {{ preset.name }}
            </option>
          </select>
        </label>
        <button
          type="button"
          class="sim-btn"
          :disabled="!bridge"
          @click="toggleFormat"
        >
          Format: {{ configFormat.toUpperCase() }}
        </button>
        <button
          type="button"
          class="sim-btn"
          :class="{ 'sim-btn-active': configOpen }"
          :aria-expanded="configOpen"
          @click="configOpen = !configOpen"
        >
          Edit
        </button>
        <span class="sim-mini-tag" :class="configValid ? 'tag-ok' : 'tag-err'">
          {{
            configValid ? 'Valid' : `${configDiagnostics.length || 1} error(s)`
          }}
        </span>
      </div>

      <p v-if="selectedPreset" class="sim-preset-desc">
        {{ selectedPreset.description }}
      </p>

      <div class="sim-status-bar">
        <span class="sim-badge">
          <strong>Active:</strong>
          {{ state.activeLayer || '(default)' }}
        </span>
        <span class="sim-badge">
          <strong>Base:</strong>
          {{ state.baseLayer || '(default)' }}
        </span>
        <span
          v-if="state.toggledLayers.length > 0"
          class="sim-badge sim-badge-green"
        >
          <strong>Toggled:</strong>
          {{ state.toggledLayers.join(' → ') }}
        </span>
        <span
          v-if="state.activeModifiers.length > 0"
          class="sim-badge sim-badge-blue"
        >
          <strong>Mods:</strong>
          {{ state.activeModifiers.join(' + ') }}
        </span>
        <span v-if="state.paused" class="sim-badge sim-badge-warn">PAUSED</span>
        <span v-if="state.exited" class="sim-badge sim-badge-error">
          EXITED (click Reset)
        </span>
      </div>

      <pre
        v-if="!configOpen && !configValid && configError"
        class="sim-error-box"
        >{{ configError }}</pre>
    </div>

    <section v-if="configOpen" class="sim-panel sim-panel-focused">
      <div class="sim-panel-header">
        <h2>Edit Configuration ({{ configFormat.toUpperCase() }})</h2>
        <div class="sim-panel-tools">
          <span
            class="sim-mini-tag"
            :class="configValid ? 'tag-ok' : 'tag-err'"
          >
            {{
              configValid
                ? 'Valid'
                : `${configDiagnostics.length || 1} error(s)`
            }}
          </span>
          <button type="button" class="sim-btn-sm" @click="configOpen = false">
            Close
          </button>
        </div>
      </div>

      <div class="sim-editor-wrap">
        <pre
          ref="editorHighlight"
          class="sim-editor-highlight"
          aria-hidden="true"
        ><code v-html="highlightedConfig" /></pre>
        <textarea
          v-model="configSource"
          class="sim-editor"
          spellcheck="false"
          autocomplete="off"
          autocapitalize="off"
          aria-label="DvorakZ configuration"
          @scroll="syncEditorScroll"
        />
      </div>

      <pre v-if="!configValid && configError" class="sim-error-box">{{
        configError
      }}</pre>
    </section>

    <section class="sim-panel">
      <VirtualKeyboard
        :bindings="bindings"
        :physical-pressed="highlightedKeys"
        :output-pressed="outputPressed"
        :latched-keys="latchedKeys"
        @key-down="handleKeyTransition($event, true)"
        @key-up="handleKeyTransition($event, false)"
        @toggle-latch="toggleLatch($event)"
      />
    </section>

    <section class="sim-panel">
      <div class="sim-panel-header">
        <div class="sim-panel-title-group">
          <h2>Event Log</h2>
          <button type="button" class="sim-btn-sm" @click="toggleLogFilter">
            {{
              logFilter === 'all' ? 'Filter: All' : 'Filter: Output & Control'
            }}
          </button>
        </div>
        <button type="button" class="sim-btn-sm" @click="clearLog">
          Clear
        </button>
      </div>

      <div ref="logContainer" class="sim-log">
        <div v-if="filteredEvents.length === 0" class="sim-log-empty">
          No events recorded yet.
        </div>
        <div
          v-for="ev in filteredEvents"
          :key="ev.seq"
          class="sim-log-row"
          :class="`src-${ev.source}`"
        >
          <span class="sim-log-seq">#{{ ev.seq }}</span>
          <span class="sim-log-badge">{{ sourceBadgeLabel(ev) }}</span>
          <span v-if="ev.key" class="sim-log-key">{{ ev.key }}</span>
          <span v-if="ev.text" class="sim-log-key">{{ ev.text }}</span>
          <span class="sim-log-kind">{{ ev.kind }}</span>
          <span v-if="ev.disposition" class="sim-log-disp">
            ({{ ev.disposition }})
          </span>
          <span v-if="ev.repeat" class="sim-log-repeat">repeat</span>
          <span v-if="ev.message" class="sim-log-msg">{{ ev.message }}</span>
        </div>
      </div>
    </section>

    <section
      class="sim-panel sim-capture-panel"
      :class="{ 'is-focused': captureFocused }"
    >
      <div class="sim-panel-header">
        <div class="sim-panel-title-group">
          <h2>Output Text Preview &amp; Keyboard Capture</h2>
          <span v-if="textBuffer.capsLock" class="sim-mini-tag">CAPS</span>
        </div>
        <button type="button" class="sim-btn-sm" @click="clearTextBuffer">
          Clear
        </button>
      </div>

      <div class="sim-capture-hint">
        {{
          captureFocused
            ? 'Capturing physical keyboard input (click outside to edit the configuration).'
            : 'Click below to capture physical keyboard input, or click / right-click keys above.'
        }}
      </div>

      <div
        class="sim-capture-box"
        :class="{ 'is-focused': captureFocused }"
        tabindex="0"
        role="textbox"
        aria-label="Keyboard input capture and output text preview"
        @focus="captureFocused = true"
        @blur="captureFocused = false"
        @keydown="onCaptureKeyDown"
        @keyup="onCaptureKeyUp"
      >
        <pre
          class="sim-output-text">{{ textBuffer.text.slice(0, textBuffer.cursor) }}<span class="sim-caret" />{{ textBuffer.text.slice(textBuffer.cursor) }}</pre>
      </div>
    </section>
  </div>
</template>

<style scoped>
.sim-page {
  max-width: 1140px;
  margin: 0 auto;
  padding: 1rem 1.25rem 2rem;
  display: flex;
  flex-direction: column;
  gap: 0.75rem;
}

.sim-header {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: center;
  gap: 0.75rem;
}

.sim-header h1 {
  margin: 0;
  font-size: 1.5rem;
  line-height: 1.2;
}

.sim-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.5rem;
}

.sim-status-section {
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}

.sim-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.5rem;
}

.sim-preset-desc {
  margin: 0;
  color: var(--vp-c-text-2);
  font-size: 0.85rem;
}

.sim-preset-label {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  font-size: 0.85rem;
  color: var(--vp-c-text-2);
}

.sim-preset-label select {
  border: 1px solid var(--vp-c-divider);
  border-radius: 6px;
  padding: 0.3rem 0.55rem;
  background: var(--vp-c-bg-soft);
  color: var(--vp-c-text-1);
  font-size: 0.85rem;
}

.sim-btn,
.sim-btn-sm {
  border: 1px solid var(--vp-c-divider);
  border-radius: 6px;
  background: var(--vp-c-bg-soft);
  color: var(--vp-c-text-1);
  cursor: pointer;
  font-weight: 500;
}

.sim-btn {
  padding: 0.35rem 0.75rem;
  font-size: 0.85rem;
}

.sim-btn-sm {
  padding: 0.2rem 0.55rem;
  font-size: 0.8rem;
}

.sim-btn-primary {
  background: var(--vp-c-brand-1);
  border-color: var(--vp-c-brand-1);
  color: var(--vp-c-white);
}

.sim-btn-active {
  border-color: var(--vp-c-brand-1);
  background: var(--vp-c-brand-soft);
  color: var(--vp-c-brand-1);
}

.sim-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.sim-banner {
  padding: 0.65rem 0.9rem;
  border-radius: 8px;
  font-size: 0.9rem;
}

.sim-banner-info {
  background: var(--vp-c-brand-soft);
  color: var(--vp-c-brand-1);
}

.sim-banner-error {
  background: rgba(239, 68, 68, 0.14);
  color: #dc2626;
}

.dark .sim-banner-error {
  color: #f87171;
}

.sim-status-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 0.45rem;
}

.sim-badge {
  display: inline-flex;
  align-items: center;
  gap: 0.35rem;
  padding: 0.2rem 0.6rem;
  border-radius: 999px;
  border: 1px solid var(--vp-c-divider);
  background: var(--vp-c-bg-soft);
  font-size: 0.8rem;
}

.sim-badge-green {
  border-color: rgba(16, 185, 129, 0.5);
  background: rgba(16, 185, 129, 0.12);
}

.sim-badge-blue {
  border-color: rgba(37, 99, 235, 0.5);
  background: rgba(37, 99, 235, 0.12);
}

.sim-badge-warn {
  border-color: rgba(245, 158, 11, 0.6);
  background: rgba(245, 158, 11, 0.16);
  font-weight: 700;
}

.sim-badge-error {
  border-color: rgba(239, 68, 68, 0.6);
  background: rgba(239, 68, 68, 0.16);
  font-weight: 700;
}

.sim-panel {
  border: 1px solid var(--vp-c-divider);
  border-radius: 10px;
  padding: 0.75rem 0.95rem;
  background: var(--vp-c-bg);
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}

.sim-panel-focused,
.sim-capture-panel.is-focused {
  border-color: var(--vp-c-brand-1);
}

.sim-panel-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 0.5rem;
}

.sim-panel-title-group {
  display: flex;
  align-items: center;
  gap: 0.6rem;
  flex-wrap: wrap;
}

.sim-panel-header h2 {
  margin: 0;
  font-size: 0.98rem;
  font-weight: 600;
}

.sim-panel-tools {
  display: flex;
  align-items: center;
  gap: 0.5rem;
}

.sim-mini-tag {
  font-size: 0.75rem;
  font-weight: 600;
  padding: 0.15rem 0.5rem;
  border-radius: 999px;
  background: var(--vp-c-bg-soft);
  border: 1px solid var(--vp-c-divider);
}

.tag-ok {
  color: #059669;
  border-color: rgba(16, 185, 129, 0.5);
}

.dark .tag-ok {
  color: #34d399;
}

.tag-err {
  color: #dc2626;
  border-color: rgba(239, 68, 68, 0.5);
}

.dark .tag-err {
  color: #f87171;
}

.sim-capture-box {
  border: 1px solid var(--vp-c-divider);
  border-radius: 6px;
  padding: 0.55rem 0.75rem;
  background: var(--vp-c-bg-soft);
  cursor: text;
  outline: none;
  min-height: 64px;
  max-height: 112px;
  overflow-y: auto;
}

.sim-capture-box.is-focused {
  border-color: var(--vp-c-brand-1);
}

.sim-capture-hint {
  font-size: 0.78rem;
  color: var(--vp-c-text-2);
}

.sim-output-text {
  margin: 0;
  min-height: 1.5rem;
  font-family: var(--vp-font-family-mono);
  font-size: 0.9rem;
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-word;
}

.sim-caret {
  display: inline-block;
  width: 2px;
  height: 1.1em;
  vertical-align: text-bottom;
  background: var(--vp-c-brand-1);
  animation: sim-blink 1.1s steps(1) infinite;
}

@keyframes sim-blink {
  50% {
    opacity: 0;
  }
}

.sim-editor-wrap {
  --tok-comment: #6b7280;
  --tok-table: #0369a1;
  --tok-key: #b45309;
  --tok-string: #047857;
  --tok-number: #7c3aed;
  --tok-punct: var(--vp-c-text-2);
  position: relative;
  width: 100%;
  height: 240px;
  min-height: 160px;
  resize: vertical;
  overflow: hidden;
  border-radius: 8px;
  border: 1px solid var(--vp-c-divider);
  background: var(--vp-c-bg-soft);
}

.dark .sim-editor-wrap {
  --tok-comment: #9ca3af;
  --tok-table: #38bdf8;
  --tok-key: #fbbf24;
  --tok-string: #34d399;
  --tok-number: #c084fc;
}

.sim-editor-wrap:focus-within {
  border-color: var(--vp-c-brand-1);
}

.sim-editor-highlight,
.sim-editor {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  margin: 0;
  padding: 0.75rem;
  border: 0;
  box-sizing: border-box;
  font-family: var(--vp-font-family-mono);
  font-size: 0.84rem;
  line-height: 1.5;
  tab-size: 2;
  white-space: pre;
  overflow: auto;
}

.sim-editor-highlight {
  pointer-events: none;
  color: var(--vp-c-text-1);
  scrollbar-width: none;
}

.sim-editor-highlight::-webkit-scrollbar {
  display: none;
}

.sim-editor-highlight code {
  font: inherit;
  background: transparent;
  padding: 0;
  color: inherit;
}

.sim-editor {
  background: transparent;
  color: transparent;
  caret-color: var(--vp-c-text-1);
  resize: none;
  outline: none;
}

.sim-editor::selection {
  background: rgba(99, 102, 241, 0.28);
}

.sim-editor-highlight :deep(.tok-comment) {
  color: var(--tok-comment);
  font-style: italic;
}

.sim-editor-highlight :deep(.tok-table) {
  color: var(--tok-table);
  font-weight: 600;
}

.sim-editor-highlight :deep(.tok-key) {
  color: var(--tok-key);
}

.sim-editor-highlight :deep(.tok-string) {
  color: var(--tok-string);
}

.sim-editor-highlight :deep(.tok-number) {
  color: var(--tok-number);
}

.sim-editor-highlight :deep(.tok-punct) {
  color: var(--tok-punct);
}

.sim-error-box {
  margin: 0;
  padding: 0.75rem;
  border-radius: 8px;
  border: 1px solid rgba(239, 68, 68, 0.5);
  background: rgba(239, 68, 68, 0.1);
  color: #dc2626;
  font-family: var(--vp-font-family-mono);
  font-size: 0.8rem;
  line-height: 1.45;
  overflow-x: auto;
}

.dark .sim-error-box {
  color: #fca5a5;
}

.sim-log {
  height: 190px;
  min-height: 120px;
  resize: vertical;
  overflow-y: auto;
  border-radius: 8px;
  border: 1px solid var(--vp-c-divider);
  background: var(--vp-c-bg-soft);
  padding: 0.5rem;
  font-family: var(--vp-font-family-mono);
  font-size: 0.8rem;
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
}

.sim-log-empty {
  color: var(--vp-c-text-2);
  padding: 0.5rem;
}

.sim-log-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.4rem;
  padding: 0.2rem 0.4rem;
  border-radius: 4px;
}

.sim-log-seq {
  color: var(--vp-c-text-3);
  min-width: 2.5rem;
}

.sim-log-badge {
  font-weight: 700;
  font-size: 0.72rem;
  padding: 0.05rem 0.35rem;
  border-radius: 4px;
  background: var(--vp-c-bg);
  border: 1px solid var(--vp-c-divider);
}

.src-input .sim-log-badge {
  color: #2563eb;
}

.src-synthetic .sim-log-badge {
  color: #059669;
}

.dark .src-synthetic .sim-log-badge {
  color: #34d399;
}

.src-passthrough .sim-log-badge {
  color: var(--vp-c-text-2);
}

.src-control .sim-log-badge {
  color: #d97706;
}

.sim-log-key {
  font-weight: 600;
}

.sim-log-disp,
.sim-log-repeat {
  color: var(--vp-c-text-2);
}

.sim-log-msg {
  color: #dc2626;
}

.dark .sim-log-msg {
  color: #fca5a5;
}
</style>
