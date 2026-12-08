---
title: 'Shell'
headline: 'The chat app employees use to reach agents'
summary: 'A desktop chat app that sends every message through the governance server and never talks to an agent or a model directly.'
order: 2
cover: '/components/shell.dither.png'
---

Mercy Shell is a desktop chat app and the only way an employee reaches an agent.

- It logs the employee in through the identity provider.
- It sends every message to the governance server and never contacts agents, models or infrastructure directly.
- It cannot read or write local files unless an allowlist permits it, and the default allowlist is empty.
- On login, it fetches from the governance server the list of agents the employee may use.
