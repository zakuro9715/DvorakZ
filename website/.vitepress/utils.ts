import { globSync, readFileSync } from 'node:fs'
import { basename, dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import type { MermaidConfig } from 'mermaid'
import type { MarkdownRenderer } from 'vitepress'

const websiteDir = dirname(dirname(fileURLToPath(import.meta.url)))
export function createSidebar(directory: string) {
  return globSync(`${directory}/*.md`, {
    cwd: websiteDir,
    follow: true,
  })
    .sort()
    .map((file) => {
      const source = readFileSync(join(websiteDir, file), 'utf8')
      const title = source.match(/^#\s+(.+)$/m)?.[1] ?? basename(file, '.md')
      const link = file.endsWith('/index.md')
        ? `/${file.slice(0, -'/index.md'.length)}`
        : `/${file.replace(/\.md$/, '')}`

      return {
        text: title,
        link,
      }
    })
}

/** Registers Mermaid code fences with the selected diagram theme. */
export function configureMermaid(
  md: MarkdownRenderer,
  theme: NonNullable<MermaidConfig['theme']> = 'default',
) {
  const renderFence = md.renderer.rules.fence!
  md.renderer.rules.fence = (tokens, index, options, env, renderer) => {
    const token = tokens[index]
    if (token.info.trim().split(/\s+/, 1)[0] === 'mermaid') {
      const source = encodeURIComponent(token.content)
      return `<MermaidDiagram key="mermaid-${index}-${source}" source="${source}" theme="${theme}" />\n`
    }
    return renderFence(tokens, index, options, env, renderer)
  }
}
