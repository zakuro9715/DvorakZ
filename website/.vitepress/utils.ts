import { globSync, readFileSync, realpathSync, statSync } from 'node:fs'
import {
  basename,
  dirname,
  isAbsolute,
  join,
  relative,
  resolve,
  sep,
} from 'node:path'
import { fileURLToPath } from 'node:url'
import type { MermaidConfig } from 'mermaid'
import type { MarkdownRenderer } from 'vitepress'

const websiteDir = dirname(dirname(fileURLToPath(import.meta.url)))
const repoDir = dirname(websiteDir)

/** Rewrites repository links before VitePress renders them. */
export function configureGitHubFileLinks(md: MarkdownRenderer) {
  const renderLink = md.renderer.rules.link_open!
  md.renderer.rules.link_open = (tokens, index, options, env, renderer) => {
    const token = tokens[index]
    const href = token.attrGet('href')
    if (href && typeof env.path === 'string') {
      const githubUrl = githubFileUrl(href, env.path)
      if (githubUrl) token.attrSet('href', githubUrl)
    }
    return renderLink(tokens, index, options, env, renderer)
  }
}

function githubFileUrl(href: string, pagePath: string) {
  const suffixStart = href.search(/[?#]/)
  const pathname = suffixStart < 0 ? href : href.slice(0, suffixStart)
  const suffix = href.slice(pathname.length)
  if (!pathname || /^(?:\/\/|[\w+.-]+:)/.test(pathname)) return

  const fromRoot = pathname.startsWith('/')
  if (!fromRoot && !/\.(?:go|toml)$/.test(pathname)) return

  const page = relative(repoDir, realpathSync(pagePath))
  if (!page.startsWith(`docs${sep}`)) return

  const target = fromRoot
    ? resolve(repoDir, decodeURI(pathname.slice(1)))
    : resolve(repoDir, dirname(page), decodeURI(pathname))
  const file = relative(repoDir, target)
  if (!file || isAbsolute(file) || file === '..' || file.startsWith(`..${sep}`))
    return

  const urlPath = file.split(sep).map(encodeURIComponent).join('/')
  const entry = statSync(target, { throwIfNoEntry: false })
  if (!entry) return
  if (file.startsWith(`docs${sep}`) && file.endsWith('.md')) {
    return `/dev/${urlPath}${suffix}`
  }

  const kind = entry.isDirectory() ? 'tree' : 'blob'
  return `https://github.com/zakuro9715/DvorakZ/${kind}/main/${urlPath}${suffix}`
}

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
