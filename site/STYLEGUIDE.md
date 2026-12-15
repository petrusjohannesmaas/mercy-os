# Style Guide

![Magazine cover homepage](public/hero.jpeg)

Source of truth: [src/styles/global.scss](src/styles/global.scss).

## Colors

| Token             | Hex       | Use                                             |
| ----------------- | --------- | ----------------------------------------------- |
| `$blog-bg`        | `#f4efe1` | Page background                                 |
| `$body-bg`        | `#121418` | Dark surfaces (marquee, footer, button) |
| `$title-color`    | `#121418` | Headings                                        |
| `$subtitle-color` | `#161419` | Body, menu                                      |
| `$border-color`   | `#94918f` | Column lines, tag and figure boxes              |
| `$sticker-bg`     | `#4a4d52` | Sticker, under white text                       |

No gradients or shadows, except the Sticker's peeled flap, which needs them to read as paper.

## Typography

| Family                  | Role                          | Weights    |
| ----------------------- | ----------------------------- | ---------- |
| IBM Plex Sans           | Display, titles, page numbers, body, UI | 300 to 700 |
| IBM Plex Mono Italic    | Labels, dates, bylines, logo "OS", pull-quotes, tags (upright in code blocks) | 400 to 700 |

**Scale:** hero `132px` then `9vw` then `18vw`; page-title `clamp(40px, 7vw, 88px)`, or `clamp(28px, 4.5vw, 52px)` beside a journal entry's square; article H2 `32px`; menu `22px` then `1.6vw`; body `18px`; meta `13` to `14px`. Letter-spacing tightens with size (`-0.5px` to `-5px`).

## Layout

Two modes:

1. **Magazine cover** (`/`): bespoke 3-col grid (`15% 55% 30%`: menu, component cards, sidebar), `100dvh`, no `PageLayout`.
2. **Subpage**: `PageLayout` with top nav (accent bar, white links underlined on hover), optional hero, `.page-main` (max 920px), footer.

**Breakpoints:** 1400, 1260, 1030, 768, 560.
Hamburger appears at ≤1030, single column at ≤768.

**Dividers:** no horizontal rules anywhere, including `<hr>` in posts, which is only a gap. Space separates rows. The only lines are the vertical `1px solid $border-color` between the home page columns.

## Components

| File                                                      | Purpose                                |
| --------------------------------------------------------- | -------------------------------------- |
| [`Logo`](src/components/Logo.astro)                       | Mercy mark (`public/logo.svg`) + "Mercy OS", used in every brand spot |
| [`Menu`](src/components/Menu.astro)                       | Primary nav (left rail, mobile drawer) |
| [`Footer`](src/components/Footer.astro)                   | Subpage footer                         |
| [`FeaturedArticle`](src/components/FeaturedArticle.astro) | Component card (scroll-snaps)          |
| [`Sidebar`](src/components/Sidebar.astro)                 | Marquee + latest journal + Sticker     |
| [`Sticker`](src/components/Sticker.astro)                 | Peeling rectangle sticker, links to README |
| [`Marquee`](src/components/Marquee.astro)                 | Dark scrolling ticker                  |

## Layouts

- [`BaseLayout`](src/layouts/BaseLayout.astro): `<html>` shell, head meta (canonical, OG, RSS alternate), global SCSS.
- [`PageLayout`](src/layouts/PageLayout.astro): subpage frame. Copy for any new page.

## Prose

Long-form copy opts in to `.prose`:

```astro
<PageLayout title="…">
  <div class="prose">
    <p>…</p>
  </div>
</PageLayout>
```

Gives you 18px / 1.65, max 65ch, Plex Sans H2/H3, Plex Mono Italic blockquote, grayscale `<img>`. Do not wrap card grids, forms, or work/tag lists; `.prose a` underlines everything inside.

## Imagery

Grayscale (`filter: grayscale(1)`). Editorial / portrait stock. The exception is the dithered art (`*.dither.png`), whose dots are the accent blue `#0040be` in the file itself.

## Do / Don't

**Do:** reuse `$border-color`; italicise one word per headline via `<span>`; use `clamp()` and `vw` for fluid type.

**Don't:** add a third font; introduce color, gradients, or shadows (the Sticker flap is the one exception); wrap structured layouts in `.prose`; nest `<a>` inside `<a>`.

## Adding a subpage

1. Copy [`src/pages/_template.astro.example`](src/pages/_template.astro.example) to `src/pages/<name>.astro`.
2. Set `title` and `description` (and `heroImage` if you want one).
3. Add to `items[]` in [`Menu`](src/components/Menu.astro) if it should appear in nav.
