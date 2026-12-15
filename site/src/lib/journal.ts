import { getCollection, type CollectionEntry } from 'astro:content';
import { coverOrAscii } from './ascii-cover';

export type JournalEntry = CollectionEntry<'journal'> & { number: number };

// Published journal entries, newest first. Each carries its number in the journal,
// counted from 1 for the oldest entry. The dev server also shows drafts; a build leaves them out.
export async function getJournal(): Promise<JournalEntry[]> {
  const entries = (await getCollection('journal', ({ data }) => import.meta.env.DEV || !data.draft)).sort(
    (a, b) => +a.data.date - +b.data.date || a.id.localeCompare(b.id),
  );
  return entries.map((entry, i) => ({ ...entry, number: i + 1 })).reverse();
}

export const journalHref = (id: string) => `${import.meta.env.BASE_URL}/journal/${id}`;

// The entry's square image, or square ASCII art made from its title.
export const coverUrl = (entry: JournalEntry) =>
  coverOrAscii(entry.data.cover, entry.data.title, 48, 24);

// "3 Min Read", at 200 words a minute.
export function readTime(entry: JournalEntry): string {
  const words = (entry.body ?? '').split(/\s+/).filter(Boolean).length;
  return `${Math.max(1, Math.round(words / 200))} Min Read`;
}

// 06.12.2026, the site's date style.
export const formatDate = (d: Date) =>
  new Intl.DateTimeFormat('en-GB', { day: '2-digit', month: '2-digit', year: 'numeric' })
    .format(d)
    .replaceAll('/', '.');
