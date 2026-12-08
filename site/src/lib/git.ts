import { execFileSync } from 'node:child_process';

export interface Commit {
  shortHash: string;
  subject: string;
  author: string;
  // 17.11.2026, the site's date style, from the commit's own date (not the build machine's).
  date: string;
  url: string;
}

const REPO_URL = 'https://github.com/petrusjohannesmaas/mercy-os';

// The repo's latest commit, read with `git log` when the site builds (or, under `astro dev`,
// when the page renders). Null when git or the repo is not there.
export function latestCommit(): Commit | null {
  try {
    const out = execFileSync('git', ['log', '-1', '--format=%h%x1f%H%x1f%s%x1f%an%x1f%cI'], {
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'ignore'],
    }).trim();
    const [shortHash, hash, subject, author, iso] = out.split('\x1f');
    if (!hash) return null;
    const [y, m, d] = iso.slice(0, 10).split('-');
    return {
      shortHash,
      subject,
      author,
      date: `${d}.${m}.${y}`,
      url: `${REPO_URL}/commit/${hash}`,
    };
  } catch {
    return null;
  }
}
