import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vitepress'
import {
  createSidebar,
  configureGitHubFileLinks,
  configureMermaid,
} from './utils.js'

// https://vitepress.dev/reference/site-config
export default defineConfig({
  base: process.env.BASE_PATH ?? '/',
  title: 'DvorakZ Website',
  description: 'DvorakZ Website',
  markdown: {
    config: (md) => {
      configureGitHubFileLinks(md)
      configureMermaid(md, 'redux-color')
    },
  },
  vite: {
    resolve: {
      preserveSymlinks: true,
      alias: {
        // Resolve Chart.js dependencies from its pnpm package directory.
        'chart.js': fileURLToPath(import.meta.resolve('chart.js')),
      },
    },
  },
  themeConfig: {
    // https://vitepress.dev/reference/default-theme-config
    nav: [
      { text: 'Home', link: '/' },
      { text: 'Simulator', link: '/simulator' },
      { text: 'Dashboard', link: '/dashboard' },
      { text: 'Dev', link: '/dev/docs/config' },
    ],

    sidebar: [
      {
        text: 'Summary',
        items: [{ text: 'Dashboard', link: '/dashboard' }],
      },
      {
        text: 'Dev Documentation',
        items: createSidebar('dev/docs'),
      },
      {
        text: 'Internal Documents',
        items: createSidebar('dev/docs/internal'),
      },
    ],

    socialLinks: [
      { icon: 'github', link: 'https://github.com/zakuro9715/DvorakZ' },
    ],
  },
})
