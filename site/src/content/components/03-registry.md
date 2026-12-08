---
title: 'Registry'
headline: 'The list of approved agents'
summary: 'Every approved agent with its version, the roles that may use it and whether it is enabled.'
order: 3
cover: '/components/registry.dither.png'
---

The agent registry lists every approved agent with its version, the roles that may use it and whether it is enabled.

- A CI/CD pipeline builds, versions and registers each agent.
- The governance server sends no requests to an agent until the registry lists it and a policy permits it.
