---
title: 'Base'
headline: 'The locked-down client operating system'
summary: 'Every employee laptop runs the same read-only image, and its only job is to run Mercy Shell.'
order: 1
cover: '/components/base.dither.png'
---

The client OS is the locked-down operating system on employee laptops. Every laptop runs the same image, and employees cannot change it. Its only job is to run Mercy Shell. It is not a general-purpose computer.

- A CI pipeline builds it from a minimal base image, gives each build a version number and publishes it to Mercy Registry.
- The root filesystem mounts read-only at boot.
- It contains no AI logic.
- Updates ship as new images. Rolling back means booting the previous image.
- It isolates applications from each other, following policy set on the governance server.
