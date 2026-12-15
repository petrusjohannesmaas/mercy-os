import { defineConfig } from 'astro/config';
import mdx from '@astrojs/mdx';
import sitemap from '@astrojs/sitemap';

// The port `dev-port claim mercy-os` gave this project (~/Code/ports.toml on runner).
// The root Makefile reads it from here, and `dev-https` serves it at
// https://pj-runner.tail9f6fa3.ts.net:8119 on the tailnet.
const DEV_PORT = 8119;

export default defineConfig({
  site: 'https://petrusjohannesmaas.github.io',
  base: '/mercy-os',
  trailingSlash: 'ignore',
  integrations: [
    mdx(),
    // The pages at /blog and /studio only redirect, and /lab is a scratch page for trying
    // things out, so they stay out of the sitemap.
    sitemap({ filter: (page) => !/\/mercy-os\/(blog|studio|lab)(\/|$)/.test(new URL(page).pathname) }),
  ],
  // Localhost only: the tailnet reaches the server through `tailscale serve`, and nothing on the LAN can.
  server: {
    host: '127.0.0.1',
    port: DEV_PORT,
    // The hostnames dev-https serves on the tailnet, one per machine.
    allowedHosts: ['runner.tail9f6fa3.ts.net', 'pj-runner.tail9f6fa3.ts.net'],
  },
  vite: {
    // Exit instead of moving to the next port when `tailscale serve` holds this one.
    server: { strictPort: true },
  },
});
