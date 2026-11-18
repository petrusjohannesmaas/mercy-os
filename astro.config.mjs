import { defineConfig } from 'astro/config';
import mdx from '@astrojs/mdx';
import sitemap from '@astrojs/sitemap';

export default defineConfig({
  site: 'https://petrusjohannesmaas.github.io',
  base: '/mercy-os',
  trailingSlash: 'ignore',
  integrations: [mdx(), sitemap()],
});
