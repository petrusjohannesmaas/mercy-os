# Mercy OS

Mercy OS is a design for letting a company's employees use AI assistants, which it calls agents, on company data and infrastructure without the company losing control. The company decides who may use each agent, which data and infrastructure each agent can reach, and what it may do there. Mercy OS records every request an employee makes and every action an agent takes.

## Project status

Mercy OS is a personal project for exploration, learning and experimentation. It is not a product and it is not ready for production use. Do not run it with real company data or connect it to real infrastructure.

I set out to build an enterprise-ready framework. I have stepped back from that for now. A framework that companies depend on needs contributors and ongoing support that I can't offer, and a flaw in it could expose a company's data. This repository now holds the design as I understand it today and the experiments I build against it. Both will change, so this README describes what each part does rather than what it is built with.

The first part with working code is Mercy Registry, a prototype in [registry/](https://github.com/petrusjohannesmaas/mercy-os/tree/main/registry). The other parts are still designs.

I write about what I try, what breaks and what I learn in the [developer journal](https://petrusjohannesmaas.github.io/mercy-os/journal). Maybe some of it is useful to you. If you want to talk about the project, message me on [LinkedIn](https://www.linkedin.com/in/petrus-maas/).

## The problem

Companies want staff to use AI on internal data, such as contracts, policies, support tickets and documentation. They also want staff to use it on internal infrastructure, such as servers, databases, deployments and monitoring. If they give employees a public chatbot or an unmanaged AI tool instead:

- Sensitive data leaves the company with no controls.
- An AI tool with infrastructure access can change systems without anyone approving or recording the change.
- Nobody records what was asked or answered.
- The company cannot say "support may use the ticket agent, but not the finance agent".
- The company cannot choose which model or provider processes its data.

Mercy OS is meant to let a company offer AI agents and still answer four questions at any time. Who used an agent? What did they ask? What data and infrastructure did the agent touch, and what did it change? Which policy allowed it?

## What it looks like in use

A single request, end to end:

1. An employee opens Mercy Shell, the chat app on their laptop. The laptop runs Mercy Base, a locked-down operating system.
2. They log in with the same single sign-on they use for other company systems.
3. Mercy Shell asks the governance server which agents this person may use. The server checks Mercy Registry and returns a list, for example, only the Document Q&A agent.
4. The employee types: *"Summarise the changes to our returns policy this quarter."*
5. Mercy Shell sends the message to the governance server. Mercy Shell never talks to an agent or a model directly.
6. The governance server checks that this person may use Document Q&A, records the request in Mercy Logs and passes it to the Document Q&A agent.
7. The agent searches Mercy Library for the relevant passages and sends them, with the question, to the AI model.
8. The agent returns the answer to the governance server, which records it in Mercy Logs and sends it to the employee.

An infrastructure request follows the same path. An engineer who may use an operations agent asks, *"Why did the billing service restart overnight?"* The governance server checks that the engineer may use that agent and that the agent may read the billing service's logs. The agent reads the logs and answers. If the engineer then asks it to restart the service, policy decides whether the agent may do so. Mercy Logs records the request and the outcome either way.

IT or compliance staff can later open Mercy Logs and see who asked what, when, which agent handled it, and which data and infrastructure it touched.

## Architecture

```
Mercy Shell (chat app on Mercy Base, the locked-down client OS)
    ↓ single sign-on
Identity provider (the organisation's own)
    ↓ identity token → internal session token
Governance server
    ├── Identity and authentication
    ├── Policy enforcement
    ├── Mercy Registry (images, apps, agents and docs)
    ├── Mercy Logs (the audit log)
    └── Routing (cloud or on-premises models)
        └── Agents
            ├── Mercy Library (company knowledge)
            ├── Company data sources
            └── Company infrastructure
```

Every employee action goes through the governance server. Mercy Shell never contacts a model, an agent, a data source or any infrastructure directly.

## Components

### Mercy Base (client OS)

Mercy Base is the locked-down operating system on employee laptops. Every laptop runs the same image, and employees cannot change it. Its only job is to run Mercy Shell. It is not a general-purpose computer.

- A CI pipeline builds it from a minimal base image, gives each build a version number and publishes it to Mercy Registry.
- The root filesystem mounts read-only at boot.
- It contains no AI logic.
- Updates ship as new images. Rolling back means booting the previous image.
- It isolates applications from each other, following policy set on the governance server.

### Mercy Shell (chat app)

Mercy Shell is a desktop chat app and the only way an employee reaches an agent.

- It logs the employee in through the identity provider.
- It sends every message to the governance server and never contacts agents, models or infrastructure directly.
- It cannot read or write local files unless an allowlist permits it, and the default allowlist is empty.
- On login, it fetches from the governance server the list of agents the employee may use.

### Governance server

Every request passes through the governance server. It holds Mercy Registry and Mercy Logs.

- **Identity and authentication.** It validates tokens from the identity provider, issues internal session tokens and manages sessions.
- **Policy enforcement.** It enforces the organisation's rules for which agents each role may use, which data and infrastructure each agent may reach, and which actions each agent may take there. It denies anything a policy does not allow.
- **Routing.** It passes each request to the right agent and chooses which model provider, cloud or on-premises, that agent uses.

### Mercy Registry (artifact registry)

Mercy Registry stores every artifact in the framework: the Mercy Base images, the apps, the agents and the framework's own docs. Each one has a version, the roles that may use it and whether it is enabled. Company documents belong in Mercy Library, not here.

- A CI/CD pipeline builds and versions each artifact and publishes it to the registry.
- It identifies every file by its checksum and checks that checksum on each upload and download.
- It follows the OCI distribution standard, so existing tools can publish to it and download from it.
- The governance server sends no requests to an agent until the registry lists it as enabled and a policy permits it.

The prototype stores versioned files, takes pushes and pulls from standard OCI tools and has a read-only web page. It does not have roles, the enabled setting, a pipeline or HTTPS yet.

The agents themselves are the organisation's own. Each runs as an isolated service. Some answer questions from company data, and others read from or act on company infrastructure. An agent reaches only the data and infrastructure its policy grants. Model providers are interchangeable, so a company can switch between cloud and on-premises providers without changing Mercy Shell.

### Mercy Library (company knowledge)

Mercy Library holds what agents need to know about the company: its data, its documents and the context behind them. It combines two stores.

- **A wiki that an LLM maintains.** An LLM reads incoming documents and writes and updates wiki pages from them. The pages are plain text that people can read and correct, and agents can follow links between them.
- **A vector database.** It indexes company documents and data by meaning, so an agent can find the passages that relate to a question even when they use different words.

An agent reaches Mercy Library through the governance server, like everything else. It sees only the material its policy grants, and Mercy Logs records what it read.

### Mercy Logs (audit log)

The governance server writes every request, answer and agent action to Mercy Logs, an append-only log. IT or compliance staff can see who asked what, when, which agent handled it, and which data and infrastructure it touched. The log also records what was published to Mercy Registry and what was downloaded from it.

### Identity provider

Mercy OS does not store or check passwords. It connects to a self-hosted identity provider that the organisation runs.

- The identity provider owns user credentials and authentication.
- It issues tokens to Mercy Shell. The governance server exchanges these for its own internal session tokens.
- It can connect to the company's existing user directory if the company has one.

## This repository

- `site/` is the project website, [petrusjohannesmaas.github.io/mercy-os](https://petrusjohannesmaas.github.io/mercy-os), built with Astro. `make install` installs its packages, `make run` serves it on localhost and `make build` builds it into `site/dist`. A push to `main` that changes the site, the journal or this README deploys it to GitHub Pages.
- `site/src/content/components/` has one Markdown file per component. The site shows each one on the home page and at `/components`.
- `registry/` is the Mercy Registry prototype, written in Go. [registry/README.md](https://github.com/petrusjohannesmaas/mercy-os/blob/main/registry/README.md) explains how to run it, test it and put it on a VM.
- `journal/` holds the developer journal, one Markdown file per entry. [journal/README.md](https://github.com/petrusjohannesmaas/mercy-os/blob/main/journal/README.md) explains the file names and frontmatter.
- `research/` holds notes and early experiments. [research/registry_planning.md](https://github.com/petrusjohannesmaas/mercy-os/blob/main/research/registry_planning.md) is the plan for building Mercy Registry in stages.
