import { defineCollection, z } from 'astro:content';
import { glob } from 'astro/loaders';

// Developer journal entries live in ../journal (the repo root), outside the site.
// A file is named YYYY-MM-DD-slug.md; the slug after the date becomes its URL, /journal/slug.
// Other files there, such as README.md, are ignored.
const journal = defineCollection({
  loader: glob({
    pattern: '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]-*.md',
    base: '../journal',
    generateId: ({ entry }) => entry.replace(/^\d{4}-\d{2}-\d{2}-/, '').replace(/\.md$/, ''),
  }),
  schema: z.object({
    title: z.string(),
    description: z.string(),
    date: z.coerce.date(),
    author: z.string().default('Petrus Johannes Maas'),
    // The entry's square image, beside its title on the entry page and in the journal list: a
    // full URL, or a path under site/public such as /journal/x.dither.png. Without one, the
    // entry gets square ASCII art made from its title.
    cover: z.string().optional(),
    tags: z.array(z.string()).default([]),
    draft: z.boolean().default(false),
  }),
});

// The parts of Mercy OS. Each file is one component: the home page gives it a scrolling card,
// and it gets its own page at /components/<slug>, where the slug is the file name without
// the number in front.
const components = defineCollection({
  loader: glob({
    pattern: '*.md',
    base: './src/content/components',
    generateId: ({ entry }) => entry.replace(/^\d+-/, '').replace(/\.md$/, ''),
  }),
  schema: z.object({
    // The one big word: the card reads "Mercy" + title, such as Mercy Shell.
    title: z.string(),
    headline: z.string(),
    summary: z.string(),
    order: z.number(),
    // A full URL, or a path under site/public. Without one, the component gets ASCII art made
    // from its title.
    cover: z.string().optional(),
  }),
});

// The repo's README.md, shown on the README page.
const readme = defineCollection({
  loader: glob({ pattern: 'README.md', base: '..' }),
});

export const collections = { journal, components, readme };
