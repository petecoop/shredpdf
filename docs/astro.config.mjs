import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';
import { satteri } from '@astrojs/markdown-satteri';

// The docs are served by `shredpdf serve --docs` under /docs/.
const base = '/docs';

// Markdown links such as [Installation](/install/) are written from the site root.
// Prefix them with the base so they work wherever the site is mounted.
const prefixLinks = {
  name: 'prefix-links',
  element: {
    filter: ['a'],
    visit(node, ctx) {
      const href = node.properties?.href;
      if (typeof href === 'string' && href.startsWith('/') && !href.startsWith('//') && !href.startsWith(base + '/')) {
        ctx.setProperty(node, 'href', base + href);
      }
    },
  },
};

export default defineConfig({
  base,
  trailingSlash: 'always',
  markdown: { processor: satteri({ hastPlugins: [prefixLinks] }) },
  integrations: [
    starlight({
      title: 'ShredPDF',
      logo: { src: './src/assets/logo.svg' },
      favicon: '/favicon.svg',
      customCss: ['./src/styles/theme.css'],
      sidebar: [
        { label: 'Quickstart', slug: '' },
        { label: 'Installation', slug: 'install' },
        { label: 'Running the server', slug: 'server' },
        { label: 'HTTP API', slug: 'http' },
        { label: 'Playground', slug: 'playground' },
        { label: 'Templates', items: [
          { label: 'Values and fields', slug: 'values' },
          { label: 'Conditions and loops', slug: 'control-flow' },
          { label: 'Tables and pages', slug: 'tables' },
          { label: 'Filters and images', slug: 'filters' },
        ] },
        { label: 'Integration', items: [
          { label: 'Go library', slug: 'library' },
          { label: 'Custom extensions', slug: 'extensions' },
        ] },
      ],
    }),
  ],
});
