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
  ignoreDeadLinks: [/^(?:\.\/)?\.\.\/internal\/config\/tests\/?$/],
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
