<script lang="ts">
import type { MermaidConfig } from 'mermaid'

let nextDiagramId = 0

let renderer: Promise<typeof import('mermaid').default> | undefined

function loadRenderer(theme: MermaidConfig['theme']) {
  return (renderer ??= import('mermaid/dist/mermaid.esm.min.mjs').then(
    ({ default: mermaid }) => {
      mermaid.initialize({
        theme: theme ?? 'default',
        startOnLoad: false,
        securityLevel: 'strict',
        suppressErrorRendering: true,
      })
      return mermaid
    },
  ))
}
</script>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'

const props = defineProps<{ source: string; theme?: MermaidConfig['theme'] }>()
const svg = ref('')
const failed = ref(false)
let unmounted = false

onMounted(async () => {
  try {
    const mermaid = await loadRenderer(props.theme)
    if (unmounted) return

    const result = await mermaid.render(
      `dvorakz-mermaid-${++nextDiagramId}`,
      decodeURIComponent(props.source),
    )
    if (!unmounted) svg.value = result.svg
  } catch {
    if (!unmounted) failed.value = true
  }
})

onUnmounted(() => {
  unmounted = true
})
</script>

<template>
  <p v-if="failed" role="status">Could not render the Mermaid diagram.</p>
  <div v-else class="mermaid-diagram" v-html="svg"></div>
</template>

<style scoped>
.mermaid-diagram {
  overflow-x: auto;
}
</style>
