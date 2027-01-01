<script setup lang="ts">
import { ref } from 'vue'
import { MAIN_KEYBOARD_ROWS, NAV_KEYBOARD_ROWS, type KeySpec } from './keymap'
import type { BindingInfo } from './types'

const props = defineProps<{
  bindings: Record<string, BindingInfo>
  physicalPressed: ReadonlySet<string>
  outputPressed: ReadonlySet<string>
  latchedKeys: ReadonlySet<string>
}>()

const emit = defineEmits<{
  keyDown: [keyName: string]
  keyUp: [keyName: string]
  toggleLatch: [keyName: string]
}>()

const pointerHeld = ref<Set<string>>(new Set())

function bindingFor(spec: KeySpec): BindingInfo | undefined {
  if (!spec.keyName) return undefined
  return props.bindings[spec.keyName]
}

function keyClasses(spec: KeySpec) {
  const name = spec.keyName
  const binding = bindingFor(spec)
  const isPhysical = Boolean(name && props.physicalPressed.has(name))
  const isOutput = Boolean(name && props.outputPressed.has(name))
  const isLatched = Boolean(name && props.latchedKeys.has(name))

  return [
    'vk-key',
    binding && binding.kind !== 'passthrough' ? `vk-kind-${binding.kind}` : '',
    {
      'is-physical': isPhysical,
      'is-output': isOutput,
      'is-latched': isLatched,
    },
  ]
}

function keyStyle(spec: KeySpec) {
  return {
    '--key-units': String(spec.width ?? 1),
  }
}

function keyTitle(spec: KeySpec): string {
  if (!spec.keyName) return ''
  const binding = bindingFor(spec)
  const detail =
    binding && binding.kind !== 'passthrough'
      ? binding.detail || binding.label
      : `passthrough (${spec.keyName})`
  return `${spec.keyName}: ${detail}\nRight-click to latch/unlatch hold`
}

function onPointerDown(spec: KeySpec) {
  if (!spec.keyName) return
  if (props.latchedKeys.has(spec.keyName)) {
    emit('toggleLatch', spec.keyName)
    return
  }
  if (!pointerHeld.value.has(spec.keyName)) {
    pointerHeld.value.add(spec.keyName)
    emit('keyDown', spec.keyName)
  }
}

function onPointerUp(spec: KeySpec) {
  if (!spec.keyName) return
  if (pointerHeld.value.delete(spec.keyName)) {
    emit('keyUp', spec.keyName)
  }
}

function onContextMenu(spec: KeySpec) {
  if (!spec.keyName) return
  pointerHeld.value.delete(spec.keyName)
  emit('toggleLatch', spec.keyName)
}
</script>

<template>
  <div class="vk-wrapper">
    <div class="vk-scroll">
      <div class="vk-board" role="group" aria-label="Virtual ANSI TKL Keyboard">
        <div class="vk-cluster">
          <div
            v-for="(row, rowIndex) in MAIN_KEYBOARD_ROWS"
            :key="`main-${rowIndex}`"
            class="vk-row"
          >
            <template
              v-for="(spec, colIndex) in row"
              :key="`m-${rowIndex}-${colIndex}`"
            >
              <div
                v-if="spec.spacer"
                class="vk-spacer"
                :style="keyStyle(spec)"
                aria-hidden="true"
              />
              <button
                v-else
                type="button"
                :class="keyClasses(spec)"
                :style="keyStyle(spec)"
                :title="keyTitle(spec)"
                @pointerdown.left.prevent="onPointerDown(spec)"
                @pointerup.left.prevent="onPointerUp(spec)"
                @pointercancel="onPointerUp(spec)"
                @pointerleave="onPointerUp(spec)"
                @contextmenu.prevent="onContextMenu(spec)"
              >
                <span class="vk-cap-phys">{{ spec.label }}</span>
                <span
                  v-if="
                    bindingFor(spec) && bindingFor(spec)!.kind !== 'passthrough'
                  "
                  class="vk-cap-bind"
                >
                  {{ bindingFor(spec)!.label }}
                </span>
              </button>
            </template>
          </div>
        </div>

        <div class="vk-cluster">
          <div
            v-for="(row, rowIndex) in NAV_KEYBOARD_ROWS"
            :key="`nav-${rowIndex}`"
            class="vk-row"
          >
            <template
              v-for="(spec, colIndex) in row"
              :key="`n-${rowIndex}-${colIndex}`"
            >
              <div
                v-if="spec.spacer"
                class="vk-spacer"
                :style="keyStyle(spec)"
                aria-hidden="true"
              />
              <button
                v-else
                type="button"
                :class="keyClasses(spec)"
                :style="keyStyle(spec)"
                :title="keyTitle(spec)"
                @pointerdown.left.prevent="onPointerDown(spec)"
                @pointerup.left.prevent="onPointerUp(spec)"
                @pointercancel="onPointerUp(spec)"
                @pointerleave="onPointerUp(spec)"
                @contextmenu.prevent="onContextMenu(spec)"
              >
                <span class="vk-cap-phys">{{ spec.label }}</span>
                <span
                  v-if="
                    bindingFor(spec) && bindingFor(spec)!.kind !== 'passthrough'
                  "
                  class="vk-cap-bind"
                >
                  {{ bindingFor(spec)!.label }}
                </span>
              </button>
            </template>
          </div>
        </div>
      </div>
    </div>

    <div class="vk-legend">
      <span class="vk-legend-hint">
        Click: press/release Right-click: latch/unlatch
      </span>
      <span class="vk-legend-item">
        <i class="vk-swatch swatch-physical" /> Phys
      </span>
      <span class="vk-legend-item">
        <i class="vk-swatch swatch-output" /> Out
      </span>
      <span class="vk-legend-item">
        <i class="vk-swatch swatch-latched" /> Latch
      </span>
      <span class="vk-legend-item">
        <i class="vk-swatch swatch-remap" /> Remap
      </span>
      <span class="vk-legend-item">
        <i class="vk-swatch swatch-layer" /> Layer
      </span>
      <span class="vk-legend-item">
        <i class="vk-swatch swatch-action" /> Action
      </span>
    </div>
  </div>
</template>

<style scoped>
.vk-wrapper {
  --vk-unit: 42px;
  --vk-gap: 4px;
  display: flex;
  flex-direction: column;
  gap: 0.6rem;
}

.vk-scroll {
  overflow-x: auto;
  padding-bottom: 4px;
}

.vk-board {
  display: inline-flex;
  gap: 14px;
  user-select: none;
}

.vk-cluster {
  display: flex;
  flex-direction: column;
  gap: var(--vk-gap);
}

.vk-row {
  display: flex;
  gap: var(--vk-gap);
}

.vk-spacer {
  width: calc(
    var(--key-units, 1) * var(--vk-unit) + max(0, var(--key-units, 1) - 1) *
      var(--vk-gap)
  );
  height: 44px;
  flex: 0 0 auto;
}

.vk-key {
  position: relative;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  align-items: flex-start;
  width: calc(
    var(--key-units, 1) * var(--vk-unit) + max(0, var(--key-units, 1) - 1) *
      var(--vk-gap)
  );
  height: 44px;
  padding: 4px 5px;
  border-radius: 6px;
  border: 1px solid var(--vp-c-divider);
  background: var(--vp-c-bg);
  color: var(--vp-c-text-1);
  font-family: var(--vp-font-family-mono);
  cursor: pointer;
  flex: 0 0 auto;
  transition:
    transform 0.05s ease,
    border-color 0.4s ease,
    background-color 0.4s ease;
  overflow: hidden;
}

.vk-key:hover {
  border-color: var(--vp-c-brand-1);
}

.vk-cap-phys {
  font-size: 10px;
  line-height: 1;
  color: var(--vp-c-text-2);
}

.vk-cap-bind {
  width: 100%;
  font-size: 11px;
  font-weight: 600;
  line-height: 1.1;
  text-align: center;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  color: var(--vp-c-brand-1);
}

.vk-kind-remap {
  background: var(--vp-c-brand-soft);
}

.vk-kind-layer-toggle,
.vk-kind-layer-switch {
  background: rgba(16, 185, 129, 0.12);
}

.vk-kind-layer-toggle .vk-cap-bind,
.vk-kind-layer-switch .vk-cap-bind {
  color: #059669;
}

.dark .vk-kind-layer-toggle .vk-cap-bind,
.dark .vk-kind-layer-switch .vk-cap-bind {
  color: #34d399;
}

.vk-kind-action,
.vk-kind-control,
.vk-kind-noop {
  background: rgba(245, 158, 11, 0.12);
}

.vk-kind-action .vk-cap-bind,
.vk-kind-control .vk-cap-bind,
.vk-kind-noop .vk-cap-bind {
  color: #b45309;
}

.dark .vk-kind-action .vk-cap-bind,
.dark .vk-kind-control .vk-cap-bind,
.dark .vk-kind-noop .vk-cap-bind {
  color: #fbbf24;
}

.vk-key.is-output {
  background: rgba(16, 185, 129, 0.28);
  border-color: #10b981;
}

/* Light up instantly; the base transition fades out so quick taps stay visible. */
.vk-key.is-physical {
  background: #2563eb;
  border-color: #2563eb;
  box-shadow: 0 0 0 3px rgba(37, 99, 235, 0.4);
  transform: translateY(1px);
  transition: none;
}

.vk-key.is-physical .vk-cap-phys,
.vk-key.is-physical .vk-cap-bind {
  color: #fff;
}

.vk-key.is-latched {
  border-style: dashed;
  border-color: #d97706;
}

.vk-key.is-physical.is-output {
  background: rgba(16, 185, 129, 0.28);
  border-color: #10b981;
  box-shadow: 0 0 0 2px rgba(16, 185, 129, 0.45);
  transform: translateY(1px);
  transition: none;
}

.vk-key.is-physical.is-output .vk-cap-phys {
  color: var(--vp-c-text-2);
}

.vk-key.is-physical.is-output .vk-cap-bind {
  color: #059669;
}

.dark .vk-key.is-physical.is-output .vk-cap-bind {
  color: #34d399;
}

.vk-key.is-latched.is-output {
  background: rgba(16, 185, 129, 0.28);
  border-style: dashed;
  border-color: #d97706;
}

.vk-legend {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.5rem 0.9rem;
  font-size: 12px;
  color: var(--vp-c-text-2);
}

.vk-legend-hint {
  margin-right: 0.25rem;
}

.vk-legend-item {
  display: inline-flex;
  align-items: center;
  gap: 0.35rem;
}

.vk-swatch {
  display: inline-block;
  width: 12px;
  height: 12px;
  border-radius: 3px;
  border: 1px solid var(--vp-c-divider);
}

.swatch-physical {
  background: #2563eb;
  border-color: #2563eb;
}

.swatch-output {
  background: rgba(16, 185, 129, 0.28);
  border-color: #10b981;
}

.swatch-latched {
  border-style: dashed;
  border-color: #d97706;
}

.swatch-remap {
  background: var(--vp-c-brand-soft);
}

.swatch-layer {
  background: rgba(16, 185, 129, 0.16);
}

.swatch-action {
  background: rgba(245, 158, 11, 0.16);
}
</style>
