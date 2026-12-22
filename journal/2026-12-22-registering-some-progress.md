---
title: "Registering some progress"
description: "The registry is built, so where do we go from here?"
date: 2026-12-22
author: "Petrus Johannes Maas"
cover: "/journal/registering-some-progress.dither.png"
---

It was a lot of fun working on this, and it took a lot less code than I imagined. Well, in all honesty, AI is so incredibly competent these days that you don't do much of the writing at all.

Many people have a problem with this, and it makes sense why. Change is scary, and many people will have to adapt. I once listened to a podcast that likened writing code by hand to carving chairs out of wood by hand. It makes sense as a craft, and there are many communities of people who still appreciate fine craftsmanship. My belief is that the future of software development and IT infrastructure will be AI first.

If you ever tried to debug Docker networking from the logs before AI, you'll know what I mean. Now you just give it a container ID and say "Fix networking". You don't even have to give it the container ID!

Well, the registry is running now, so let's take a look at how it works and figure out what's next from there.

## How the registry works

You push a file to the registry with a name and a version, using a standard tool like `oras`. The registry stores the file under its checksum, so two repositories that share a file keep only one copy. There's no database, just files on a disk.

It checks the checksum on every upload and refuses a file that doesn't match. Anyone on the network can pull a file or browse the web page, but pushing needs a password. It's a single Go program, running as a system service on a Debian VM.

It has passed the official OCI test suite, and a script that pushes real files, restarts the registry, pulls them back and compares them. It's still a prototype. There's no HTTPS yet, so it stays on my own network.

## What's next

I want to put some thought into how I could add something like S3-style storage to the stack. It makes sense to me to keep heavy file IO off the registry, and to isolate the registry from daily content, media and backups. That could be an extension to the registry or its own thing, but I'll revisit this when I actually start running agents and they generate stuff.

Now that we have a place to store ISOs, I think it's time to build one.
