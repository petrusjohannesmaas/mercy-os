# Developer journal

Each entry is one Markdown file in this folder. The site in `site/` reads the folder at build time, lists the entries in the "Developer Journal" sidebar on the home page and at `/journal`, and gives each entry its own page.

## File name

`YYYY-MM-DD-slug.md`, for example `2026-12-06-giving-up-to-get-started.md`.

The date sorts the files. The slug after the date becomes the URL, `/mercy-os/journal/giving-up-to-get-started`. The site skips any file that does not start with a date, such as this README.

## Frontmatter

```markdown
---
title: "Giving Up To Get Started"
description: "I don't know what I am doing and that's okay"
date: 2026-12-06
tags: [planning, focus]   # optional
draft: true               # optional: true keeps it off the site
author: "Someone Else"    # optional: defaults to Petrus Johannes Maas
cover: /covers/x.jpg      # optional: without it, ASCII art is generated from the title
---

The entry starts here.
```

| Field | Required | Shown as |
|---|---|---|
| `title` | yes | The heading, and the title in the sidebar list |
| `description` | yes | The line under the title in the lists and on the entry page |
| `date` | yes | The date in the lists. Entries sort by it, and the oldest is No. 1 |
| `tags` | no | Tags under the entry's byline |
| `draft` | no | `true` keeps the entry off the live site. The dev server still shows it |
| `author` | no | The byline |
| `cover` | no | The image at the top of the entry page: a full URL, or a path under `site/public`. Without one, the build generates ASCII art from the title |

The build fails and names the file when a required field is missing or a value has the wrong type.
