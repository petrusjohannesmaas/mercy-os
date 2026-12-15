# The site's dev server port, read from site/astro.config.mjs (claimed with `dev-port claim mercy-os`).
DEV_PORT := $(shell sed -n 's/^const DEV_PORT = \([0-9]*\).*/\1/p' site/astro.config.mjs)

.DEFAULT_GOAL := dev
.PHONY: dev run build preview install

# The Astro dev server, served at https://pj-runner.tail9f6fa3.ts.net:$(DEV_PORT)/mercy-os on the tailnet.
# Ctrl-C stops the server and closes the tailnet port.
dev:
	cd site && dev-https $(DEV_PORT) -- npm run dev

# The dev server on localhost only, without tailnet access.
run:
	cd site && ASTRO_DEV_BACKGROUND=1 npm run dev

build:
	cd site && npm run build

# The built site in dist/, served over HTTPS on the tailnet.
preview:
	cd site && ASTRO_PREVIEW_BACKGROUND=1 dev-https $(DEV_PORT) -- npm run preview

install:
	cd site && npm install
