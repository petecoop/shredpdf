import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';

export default defineConfig({
  integrations: [
    starlight({
      title: 'ShredPDF',
      sidebar: [
        { label: 'Getting started', slug: '' },
        { label: 'Docker and template folders', slug: 'docker' },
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
          { label: 'HTTP API', slug: 'http' },
        ] },
      ],
    }),
  ],
});
