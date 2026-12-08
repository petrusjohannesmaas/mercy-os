// ASCII art covers for journal entries, made at build time from a seed (a title), so
// each title gets its own pattern and keeps it from build to build. The art is an SVG of
// monospaced text rows, returned as a data URL, so it drops into any <img>.

const COLS = 128;
const ROWS = 32;
// Light to dense. The first character is a space, so low values leave the background showing.
const RAMP = ' .,:;-=+*x#%@';
// The site's accent colour ($accent in global.scss).
const BG = '#0040be';
const FG = '#f4efe1';

// FNV-1a: a 32-bit number from a string.
function hash(text: string): number {
  let h = 0x811c9dc5;
  for (let i = 0; i < text.length; i++) {
    h ^= text.charCodeAt(i);
    h = Math.imul(h, 0x01000193);
  }
  return h >>> 0;
}

// mulberry32: a repeatable random number generator, giving numbers from 0 up to 1.
function random(seed: number): () => number {
  let a = seed;
  return () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

// The rows of text: a few overlapping ripples, each with its own centre, wavelength and phase.
export function asciiArt(seed: string, cols = COLS, rows = ROWS): string[] {
  const rand = random(hash(seed));
  const waves = Array.from({ length: 3 + Math.floor(rand() * 3) }, () => ({
    x: rand() * cols,
    y: rand() * rows,
    freq: 0.12 + rand() * 0.35,
    phase: rand() * Math.PI * 2,
  }));
  // Character cells are about twice as tall as wide, so y distances count double.
  const field = (x: number, y: number) =>
    waves.reduce(
      (sum, w) => sum + Math.sin(Math.hypot(x - w.x, (y - w.y) * 2) * w.freq + w.phase),
      0,
    ) / waves.length;

  const lines: string[] = [];
  for (let y = 0; y < rows; y++) {
    let line = '';
    for (let x = 0; x < cols; x++) {
      const v = (field(x, y) + 1) / 2; // 0 to 1
      line += RAMP[Math.min(RAMP.length - 1, Math.floor(v * v * RAMP.length))];
    }
    lines.push(line);
  }
  return lines;
}

const escape = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');

// The art as an SVG data URL. A character cell is half as wide as it is tall, so twice as many
// columns as rows makes a square.
export function asciiCover(seed: string, cols = COLS, rows = ROWS): string {
  const lines = asciiArt(seed, cols, rows);
  const charW = 6;
  const lineH = 12;
  const width = cols * charW;
  const height = rows * lineH;
  // textLength stretches each row to the full width, so the columns line up whatever monospace
  // font the system has.
  const text = lines
    .map(
      (line, i) =>
        `<text x="0" y="${(i + 1) * lineH - 2}" textLength="${width}" lengthAdjust="spacingAndGlyphs">${escape(line)}</text>`,
    )
    .join('');
  const svg =
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${width} ${height}" preserveAspectRatio="xMidYMid slice">` +
    `<rect width="100%" height="100%" fill="${BG}"/>` +
    `<g fill="${FG}" font-family="ui-monospace, Menlo, Consolas, monospace" font-size="10" xml:space="preserve">${text}</g></svg>`;
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
}

// A cover from frontmatter as a URL the browser can load, or ASCII art made from the seed when
// there is none, cols by rows characters (twice as many columns as rows makes a square). A path
// under site/public gets the base path.
export function coverOrAscii(
  cover: string | undefined,
  seed: string,
  cols = COLS,
  rows = ROWS,
): string {
  if (!cover) return asciiCover(seed, cols, rows);
  return cover.startsWith('/') ? `${import.meta.env.BASE_URL}${cover}` : cover;
}
