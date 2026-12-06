import { getCollection, type CollectionEntry } from 'astro:content';
import { coverOrAscii } from './ascii-cover';

export type Component = CollectionEntry<'components'>;

// The components in their `order`.
export async function getComponents(): Promise<Component[]> {
  return (await getCollection('components')).sort((a, b) => a.data.order - b.data.order);
}

export const componentHref = (id: string) => `${import.meta.env.BASE_URL}/components/${id}`;

// Mercy Base, Mercy Shell.
export const componentName = (c: Component) => `Mercy ${c.data.title}`;

// The component's cover, or ASCII art made from its name.
export const componentCover = (c: Component) => coverOrAscii(c.data.cover, componentName(c));

// NO. 01, the style of the home page's issue numbers.
export const issueNumber = (n: number) => `NO. ${String(n).padStart(2, '0')}`;
