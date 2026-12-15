---
title: 'Registry'
headline: 'The store for every artifact in the framework'
summary: 'Every image, app, agent and doc in the framework, with its version, the roles that may use it and whether it is enabled.'
order: 3
cover: '/components/registry.dither.png'
---

Mercy Registry stores every artifact in the framework: the Mercy Base images, the apps, the agents and the framework's own docs. Each one has a version, the roles that may use it and whether it is enabled. Company documents belong in Mercy Library, not here.

- A CI/CD pipeline builds and versions each artifact and publishes it to the registry.
- It identifies every file by its checksum and checks that checksum on each upload and download.
- It follows the OCI distribution standard, so existing tools can publish to it and download from it.
- The governance server sends no requests to an agent until the registry lists it as enabled and a policy permits it.
