import { globSync, readFileSync } from 'node:fs'
import { basename, dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vitepress'

const websiteDir = dirname(dirname(fileURLToPath(import.meta.url)))
function createSidebar(directory: string) {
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

// https://vitepress.dev/reference/site-config
export default defineConfig({
  base: process.env.BASE_PATH ?? '/',
  title: 'DvorakZ Website',
  description: 'DvorakZ Website',
  ignoreDeadLinks: [/^(?:\.\/)?\.\.\/(tests|examples|testing|internal)\//],
  vite: {
    resolve: {
      preserveSymlinks: true,
    },
  },
  themeConfig: {
    // https://vitepress.dev/reference/default-theme-config
    nav: [
      { text: 'Home', link: '/' },
      { text: 'Dev', link: '/dev/docs/config' },
    ],

    sidebar: [
      {
        text: 'Dev Documentation',
        items: createSidebar('dev/docs'),
      },
    ],

    socialLinks: [
      { icon: 'github', link: 'https://github.com/zakuro9715/DvorakZ' },
    ],
  },
})
