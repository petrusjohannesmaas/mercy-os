---
title: 'Library'
headline: 'Company knowledge for agents'
summary: 'A wiki that an LLM keeps up to date, plus a vector database, holding the company data, documents and context that agents draw on.'
order: 4
cover: '/components/library.dither.png'
---

Mercy Library holds what agents need to know about the company: its data, its documents and the context behind them. It combines two stores.

- **A wiki that an LLM maintains.** An LLM reads incoming documents and writes and updates wiki pages from them. The pages are plain text that people can read and correct, and agents can follow links between them.
- **A vector database.** It indexes company documents and data by meaning, so an agent can find the passages that relate to a question even when they use different words.

An agent reaches the Library through the governance server, like everything else. It sees only the material its policy grants, and the audit log records what it read.
