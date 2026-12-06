# Style Guide

![Magazine cover homepage](public/hero.jpeg)

Source of truth: [src/styles/global.scss](src/styles/global.scss).

## Colors

| Token             | Hex       | Use                                             |
| ----------------- | --------- | ----------------------------------------------- |
| `$blog-bg`        | `#f1efed` | Page background                                 |
| `$body-bg`        | `#121418` | Dark surfaces (marquee, Sticker, footer, button) |
| `$title-color`    | `#121418` | Headings                                        |
| `$subtitle-color` | `#161419` | Body, menu                                      |
| `$border-color`   | `#94918f` | All 1px dividers                                |

No gradients or shadows, except the Sticker's peeled flap, which needs them to read as paper.

## Typography

| Family                  | Role                          | Weights    |
| ----------------------- | ----------------------------- | ---------- |
| IBM Plex Sans           | Display, titles, page numbers, body, UI | 300 to 700 |
| IBM Plex Mono Italic    | Labels, dates, bylines, logo "OS", pull-quotes, tags (upright in code blocks) | 400 to 700 |

**Scale:** hero `132px` then `9vw` then `18vw`; page-title `clamp(40px, 7vw, 88px)`; article H2 `32px`; menu `22px` then `1.6vw`; body `18px`; meta `13` to `14px`. Letter-spacing tightens with size (`-0.5px` to `-5px`).

## Layout

Two modes:

1. **Magazine cover** (`/`): bespoke 4-col grid (`15% 20% 35% 30%`), `100dvh`, no `PageLayout`.
2. **Subpage**: `PageLayout` with top nav, optional hero, `.page-main` (max 920px), footer.

**Breakpoints:** 1400, 1260, 1030, 768, 560.
Hamburger appears at ≤1030, single column at ≤768.

**Dividers:** `1px solid $border-color`. Never thicker.

## Components

| File                                                      | Purpose                                |
| --------------------------------------------------------- | -------------------------------------- |
| [`Logo`](src/components/Logo.astro)                       | Eye block + "Mercy OS", used in every brand spot |
| [`Menu`](src/components/Menu.astro)                       | Primary nav (left rail, mobile drawer) |
| [`Footer`](src/components/Footer.astro)                   | Subpage footer                         |
| [`StickyHeader`](src/components/StickyHeader.astro)       | "Mercy / Components / ai.png + credit"  |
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

Grayscale (`filter: grayscale(1)`). Editorial / portrait stock.

## Do / Don't

**Do:** reuse `$border-color`; italicise one word per headline via `<span>`; use `clamp()` and `vw` for fluid type.

**Don't:** add a third font; introduce color, gradients, or shadows (the Sticker flap is the one exception); wrap structured layouts in `.prose`; nest `<a>` inside `<a>`.

## Adding a subpage

1. Copy [`src/pages/_template.astro.example`](src/pages/_template.astro.example) to `src/pages/<name>.astro`.
2. Set `title` and `description` (and `heroImage` if you want one).
3. Add to `items[]` in [`Menu`](src/components/Menu.astro) if it should appear in nav.
