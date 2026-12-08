---
title: "Start At The Base"
description: "A solid foundation is required to build anything robust"
date: 2026-12-07
author: "Petrus Johannes Maas"
cover: "/journal/start-at-the-base.dither.png"
---

If you are a Linux user, you are spoiled for choice when it comes to picking the base of a project, specifically the operating system and framework.

So far I have seriously considered:

* NixOS
* Ubuntu
* Debian
* AlmaLinux

NixOS is a beautiful system, with its declarative configuration and advanced packaging. I tried daily driving it for a few months, but it drains your time and patience. Too often I found myself up late at night just managing configurations. I guess that is the nature of Linux in general. I experimented with running nested Debian sandboxes for specific purposes, but I never found a setup that felt natural to me.

Ubuntu is interesting because Canonical is the closest thing the ecosystem has to a competitor for Microsoft and Apple. I enjoy running Ubuntu and Ubuntu Server, and its wide adoption is part of what inspired this project in the first place. The romance died when I saw that Ubuntu Desktop 26.04.1 LTS recommends 6 GB of RAM.

It's hard to explain how I feel about this. Part of what drew me to Linux was that I can run it on upcycled and abandoned hardware and use that hardware to earn an income for my family.

I am only now getting over my anger, because honestly, who cares.

Debian is the operating system I have deployed most. I love Debian. In the 3 years I have been installing and running it, I've had maybe 3 crashes, and those happened when I had just started developing on Linux and maxed out my RAM and swap. I keep coming back to this distro.

These days it is so simple to install that I taught a classroom full of 9-year-old boys how to do it. What a wonderful piece of software.

AlmaLinux tempts me with its enterprise-ready qualities and long-term support, but I have no experience with RHEL and RPM-based systems. I want to take a harder look at it, but there always seems to be some drama going on in the Red Hat ecosystem.

**Honourable mention:** openSUSE has given me a few memories. I deployed my first Kubernetes cluster on a Leap system, but SUSE seems to be having an identity crisis. My favourite variant so far was Aeon, which introduced me to the idea of an immutable distro. I want to build some of that immutability into the Mercy framework, though I don't know how yet.

For now, it makes the most sense to start with Debian. She has never let me down, even if I only use her to get the whole system running end to end. These are the qualities I want to lean into after all my distro hopping:

1. Stability
2. Resource efficiency
3. Compatibility
4. Simplicity
5. Reliability

Maybe immutable and declarative in the future, but for now I am focusing on the base.
