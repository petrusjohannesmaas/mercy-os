---
title: "Actually building something"
description: "Enough talk, let's build something"
date: 2026-12-15
author: "Petrus Johannes Maas"
cover: "/journal/actually-building-something.dither.png"
---

Now that I have picked Debian as the base, I started thinking about the best way of actually shipping the image. Figuring out the CI matters for answering the "How" question, but it also reminded me that I should always come back to the "Why" when working on this project.

The "Why" is that I want to build awesome software and have fun. So what are we building?

## Where The Base Led Me

Planning the Mercy Base ISO raised the question of where the image should actually live. This is what went through my mind:

"Wouldn't it be cool if I could have my own air-gapped artifact repository for storing, distributing and auditing the framework primitives?"

And then: "How amazing would it be if I could also handle authorisation on these resources?"

Now we're talking. But should this be a new framework component? I'd rather not.

## More Than An Agent List

I've decided to widen Mercy Registry to hold every artifact in the framework: images, apps, agents and docs. It makes sense to keep them all in one place, where each one can be versioned, updated and managed.

Why am I choosing to write a registry on the OCI standard instead of adopting something like `zot`? 100% because I can, and not because I should.

I haven't decided exactly what I am going to use to build it yet. I'll probably end up using Go and creating a binary I can run as a system service on a development server while testing.

If I go that route, you'll find the source code in here, and I'll finally be shipping a first release of something in this barren repo.

I am looking forward to building this, so stay tuned for a follow-up.
