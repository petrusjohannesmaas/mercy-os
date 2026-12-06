import rss from '@astrojs/rss';
import type { APIContext } from 'astro';
import { getJournal, journalHref } from '../lib/journal';

export async function GET(context: APIContext) {
  const entries = await getJournal();

  return rss({
    title: 'Mercy OS Developer Journal',
    description: 'Notes from building Mercy OS.',
    site: context.site ?? 'https://example.com',
    items: entries.map((entry) => ({
      title: entry.data.title,
      pubDate: entry.data.date,
      description: entry.data.description,
      author: entry.data.author,
      link: journalHref(entry.id),
      categories: entry.data.tags,
    })),
  });
}
