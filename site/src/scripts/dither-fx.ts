// Pointer effects for the dithered images (*.dither.png). Each one gets DEFAULT_FX, or the
// effect its data-fx names (the lab page shows them all). While the pointer is over it, a canvas on top redraws its dots and
// changes them around the pointer. The <img> stays in the page for its size and as the
// fallback: touch screens and visitors who ask for reduced motion never get the canvas.
//
//   lens    a fisheye lens that magnifies the dots under the pointer
//   magnet  the dots are pushed away from the pointer and spring back
//   lamp    the scene brightens under the pointer and is dithered again as it moves; needs
//           data-gray, the greyscale image the dither was made from
//   spread  the dots turn the accent colour where the pointer passes, then fade back

const DEFAULT_FX = 'magnet';
const ACCENT = rgba(0x00, 0x40, 0xbe); // $accent in global.scss
const BLACK = rgba(0, 0, 0);
const SCALE = 3; // canvas pixels per image dot, so dots can move by less than a dot
const WIPE_IN_MS = 1200; // how long the dots take to turn blue when the pointer comes in
const WIPE_OUT_MS = 700; // and black again when it leaves
const WIPE_EDGE = 0.3; // how wide the dithered edge between blue and black is, 0 to 1

// ImageMagick's o4x4 ordered dither, which made the images: a dot is ink when its grey value
// (0 to 255) is below the matrix entry times 15. The lamp uses it to match the image exactly.
const BAYER = [1, 9, 3, 11, 13, 5, 15, 7, 4, 12, 2, 10, 16, 8, 14, 6].map((m) => m * 15);

function rgba(r: number, g: number, b: number): number {
  return new Uint32Array(new Uint8ClampedArray([r, g, b, 255]).buffer)[0];
}

// The image as the effects see it. Positions are in canvas pixels; a dot is SCALE of them.
interface Picture {
  w: number; // width and height in dots
  h: number;
  cw: number; // width and height in canvas pixels
  ch: number;
  ink: Uint8Array; // 1 where a dot is ink, w * h
  gray?: Uint8Array; // the greyscale source, w * h, when data-gray is set
}

// One effect on one image. step() moves it on a frame and says whether it is still moving;
// draw() writes every canvas pixel.
interface Effect {
  enter(x: number, y: number): void;
  move(x: number, y: number): void;
  leave(): void;
  step(): boolean;
  draw(pixels: Uint32Array): void;
}

const effects: Record<string, (pic: Picture) => Effect> = { lens, magnet, lamp, spread };

const motionOk =
  window.matchMedia('(hover: hover) and (pointer: fine)').matches &&
  !window.matchMedia('(prefers-reduced-motion: reduce)').matches;

if (motionOk) {
  for (const img of document.querySelectorAll<HTMLImageElement>("img[src$='.dither.png']")) {
    img.dataset.fx ??= DEFAULT_FX;
    if (!(img.dataset.fx in effects)) continue;
    if (img.complete && img.naturalWidth) setUp(img);
    else img.addEventListener('load', () => setUp(img), { once: true });
  }
}

// The image's pixels, read through a canvas.
async function pixelsOf(src: string | HTMLImageElement): Promise<ImageData> {
  let img: HTMLImageElement;
  if (typeof src === 'string') {
    img = new Image();
    img.src = src;
    await img.decode();
  } else {
    img = src;
  }
  const c = document.createElement('canvas');
  c.width = img.naturalWidth;
  c.height = img.naturalHeight;
  const ctx = c.getContext('2d', { willReadFrequently: true })!;
  ctx.drawImage(img, 0, 0);
  return ctx.getImageData(0, 0, c.width, c.height);
}

async function setUp(img: HTMLImageElement) {
  const w = img.naturalWidth;
  const h = img.naturalHeight;
  const alpha = (await pixelsOf(img)).data;
  const ink = new Uint8Array(w * h);
  for (let i = 0; i < ink.length; i++) ink[i] = alpha[i * 4 + 3] > 127 ? 1 : 0;
  // Black dots turn blue on hover. Dots already in a colour (the journal images) stay as
  // they are, apart from the effect.
  const first = ink.indexOf(1) * 4;
  const black = first >= 0 && alpha[first] + alpha[first + 1] + alpha[first + 2] < 96;

  let gray: Uint8Array | undefined;
  if (img.dataset.gray) {
    const data = (await pixelsOf(img.dataset.gray)).data;
    gray = new Uint8Array(w * h);
    for (let i = 0; i < gray.length; i++) gray[i] = data[i * 4];
  }

  const pic: Picture = { w, h, cw: w * SCALE, ch: h * SCALE, ink, gray };
  const effect = effects[img.dataset.fx!](pic);

  // The canvas goes over the image, in a wrapper that takes the image's place.
  const wrap = document.createElement('span');
  wrap.className = 'fx';
  img.replaceWith(wrap);
  wrap.append(img);

  const canvas = document.createElement('canvas');
  canvas.className = 'fx__canvas';
  canvas.setAttribute('aria-hidden', 'true');
  canvas.width = pic.cw;
  canvas.height = pic.ch;
  wrap.append(canvas);
  const ctx = canvas.getContext('2d')!;
  const frame = ctx.createImageData(pic.cw, pic.ch);
  const pixels = new Uint32Array(frame.data.buffer);

  // The canvas copies the image's box, margins left out.
  const fit = () => {
    canvas.style.left = `${img.offsetLeft}px`;
    canvas.style.top = `${img.offsetTop}px`;
    canvas.style.width = `${img.offsetWidth}px`;
    canvas.style.height = `${img.offsetHeight}px`;
  };
  new ResizeObserver(fit).observe(img);
  fit();

  // The dots at rest, for the canvas to fade in when the card around the image is hovered.
  effect.draw(pixels);
  ctx.putImageData(frame, 0, 0);

  // Pointer position to canvas pixels. The image and the canvas both use object-fit: cover,
  // so the image may be cropped on two sides.
  const toCanvas = (e: PointerEvent): [number, number] => {
    const box = canvas.getBoundingClientRect();
    const s = Math.max(box.width / pic.cw, box.height / pic.ch);
    return [
      (e.clientX - box.left - (box.width - pic.cw * s) / 2) / s,
      (e.clientY - box.top - (box.height - pic.ch * s) / 2) / s,
    ];
  };

  // The element whose hover turns the dots blue: the card around the image, or the image.
  const host = wrap.closest<HTMLElement>('.blog-header, .work-item') ?? wrap;

  // The dots turn blue from where the pointer comes into the host and black again toward
  // where it leaves: the dots nearest that point turn blue first and black last, in dithered
  // steps. level is how far the change has gone, 0 (all black, like the image) to 1 (all blue).
  let level = 0;
  let target = 0;
  let last = 0; // time of the last frame
  let fromX = 0; // the entry or exit point, in canvas pixels
  let fromY = 0;
  let near = 0; // distance from that point to the nearest and farthest points of the canvas
  let far = 1;

  let scores = new Float32Array(0); // every ink dot's score at rest, lowest first

  // How soon a point turns blue, 0 to 1, highest nearest the entry or exit point. The
  // dither matrix adds a little, so the edge between blue and black is dithered.
  const score = (x: number, y: number) => {
    const v = 1 - (Math.hypot(x - fromX, y - fromY) - near) / (far - near);
    const b = (BAYER[((y / SCALE) & 3) * 4 + ((x / SCALE) & 3)] / 15 - 1) / 15;
    return v * (1 - WIPE_EDGE) + b * WIPE_EDGE;
  };

  const turn = (e: PointerEvent, to: number) => {
    [fromX, fromY] = toCanvas(e);
    const dx = [0 - fromX, pic.cw - fromX];
    const dy = [0 - fromY, pic.ch - fromY];
    near = Math.hypot(Math.max(0, dx[0], -dx[1]), Math.max(0, dy[0], -dy[1]));
    far = Math.max(near + 1, ...dx.flatMap((x) => dy.map((y) => Math.hypot(x, y))));
    // Every ink dot's score, in order, so the level can be turned into a share of the dots.
    const list: number[] = [];
    for (let j = 0; j < pic.h; j++) {
      for (let i = 0; i < pic.w; i++) {
        if (pic.ink[j * pic.w + i]) list.push(score((i + 0.5) * SCALE, (j + 0.5) * SCALE));
      }
    }
    scores = Float32Array.from(list).sort();
    target = to;
    last = performance.now();
    wrap.classList.add('is-lit');
    start();
  };

  // Moves level toward target and turns the blue dots black that have not changed yet.
  const recolour = (now: number): boolean => {
    const step = (now - last) / (target > level ? WIPE_IN_MS : WIPE_OUT_MS);
    last = now;
    if (target > level) level = Math.min(level + step, 1);
    else if (target < level) level = Math.max(level - step, 0);
    if (level === 1) return target !== 1;
    // The share of the dots that are black is 1 - level, so the change runs at an even pace
    // however the ink is spread over the image.
    const black = Math.round((1 - level) * scores.length);
    const cut = black === 0 ? -1 : scores[black - 1];
    for (let y = 0; y < pic.ch; y++) {
      const row = y * pic.cw;
      for (let x = 0; x < pic.cw; x++) {
        if (pixels[row + x] === ACCENT && score(x, y) <= cut) pixels[row + x] = BLACK;
      }
    }
    return level !== target;
  };

  let running = false;
  const start = () => {
    if (running) return;
    running = true;
    requestAnimationFrame(tick);
  };
  const tick = (now: number) => {
    const moving = effect.step();
    effect.draw(pixels);
    const turning = recolour(now);
    ctx.putImageData(frame, 0, 0);
    if (moving || turning) {
      requestAnimationFrame(tick);
      return;
    }
    running = false;
    if (level === 0) {
      // Every dot is black and home, like the image under the canvas: hide the canvas at
      // once, then draw the dots blue again for a keyboard focus, which fades them in.
      canvas.style.transition = 'none';
      wrap.classList.remove('is-lit', 'is-active');
      canvas.getBoundingClientRect();
      canvas.style.transition = '';
      effect.draw(pixels);
      ctx.putImageData(frame, 0, 0);
    } else if (!wrap.matches(':hover')) {
      wrap.classList.remove('is-active');
    }
  };

  if (black) {
    host.addEventListener('pointerenter', (e) => turn(e, 1));
    host.addEventListener('pointerleave', (e) => turn(e, 0));
  } else {
    level = target = 1;
    wrap.classList.add('fx--plain');
  }

  wrap.addEventListener('pointerenter', (e) => {
    effect.enter(...toCanvas(e));
    wrap.classList.add('is-active');
    start();
  });
  wrap.addEventListener('pointermove', (e) => {
    effect.move(...toCanvas(e));
    start();
  });
  wrap.addEventListener('pointerleave', () => {
    effect.leave();
    start();
  });
}

// A point that eases toward a target each frame, with a size that eases too: the lens and the
// lamp. It reports whether it is still moving.
function follower(radius: number, ease = 0.25) {
  const f = {
    x: 0,
    y: 0,
    r: 0,
    tx: 0,
    ty: 0,
    tr: 0,
    enter(x: number, y: number) {
      // A new one starts at the pointer; one still shrinking carries on from where it is.
      if (f.r < 1) Object.assign(f, { x, y });
      Object.assign(f, { tx: x, ty: y, tr: radius });
    },
    move(x: number, y: number) {
      f.tx = x;
      f.ty = y;
    },
    leave() {
      f.tr = 0;
    },
    step() {
      f.x += (f.tx - f.x) * ease;
      f.y += (f.ty - f.y) * ease;
      f.r += (f.tr - f.r) * ease;
      const moving =
        Math.abs(f.tx - f.x) > 0.5 || Math.abs(f.ty - f.y) > 0.5 || Math.abs(f.tr - f.r) > 0.5;
      if (!moving && f.tr === 0) f.r = 0;
      return moving;
    },
  };
  return f;
}

// Every ink dot as a SCALE-square block of colour.
function drawInk(pic: Picture, pixels: Uint32Array, colour: number) {
  pixels.fill(0);
  for (let j = 0; j < pic.h; j++) {
    for (let i = 0; i < pic.w; i++) {
      if (pic.ink[j * pic.w + i]) fillDot(pic, pixels, i * SCALE, j * SCALE, colour);
    }
  }
}

function fillDot(pic: Picture, pixels: Uint32Array, x: number, y: number, colour: number) {
  for (let yy = y; yy < y + SCALE; yy++) {
    if (yy < 0 || yy >= pic.ch) continue;
    for (let xx = x; xx < x + SCALE; xx++) {
      if (xx >= 0 && xx < pic.cw) pixels[yy * pic.cw + xx] = colour;
    }
  }
}

// Each canvas pixel inside the lens shows the dot found by pulling it toward the centre. f runs
// from 1/MAGNIFY at the centre to 1 at the rim, so the lens meets the image there without a
// seam, and the dots crowd together just inside the rim.
function lens(pic: Picture): Effect {
  const RADIUS = 68 * SCALE;
  const MAGNIFY = 2.2;
  const at = follower(RADIUS);
  const base = new Uint32Array(pic.cw * pic.ch);
  drawInk(pic, base, ACCENT);

  return {
    ...at,
    step: at.step,
    draw(pixels) {
      pixels.set(base);
      const r = at.r;
      if (r < 1) return;
      const k = 1 - 1 / MAGNIFY;
      const x0 = Math.max(0, Math.floor(at.x - r));
      const x1 = Math.min(pic.cw - 1, Math.ceil(at.x + r));
      const y0 = Math.max(0, Math.floor(at.y - r));
      const y1 = Math.min(pic.ch - 1, Math.ceil(at.y + r));
      for (let y = y0; y <= y1; y++) {
        const dy = y - at.y;
        for (let x = x0; x <= x1; x++) {
          const dx = x - at.x;
          const d2 = (dx * dx + dy * dy) / (r * r);
          if (d2 >= 1) continue;
          const f = 1 / MAGNIFY + k * d2;
          const sx = ((at.x + dx * f) / SCALE) | 0;
          const sy = ((at.y + dy * f) / SCALE) | 0;
          const on = sx >= 0 && sy >= 0 && sx < pic.w && sy < pic.h && pic.ink[sy * pic.w + sx];
          pixels[y * pic.cw + x] = on ? ACCENT : 0;
        }
      }
    },
  };
}

// Every ink dot is a particle on a spring to its place. Within RADIUS of the pointer a push
// stronger the closer it is (with distance to the power 1.5, so the dots near the edge still
// move) drives the dots outward; they pile up around a clearing and spring back when the
// pointer moves on. Each dot's weight varies a little, so they scatter rather than move
// as one sheet.
function magnet(pic: Picture): Effect {
  const RADIUS = 90 * SCALE;
  const PUSH = 12; // with SPRING, sets how far the dots are pushed: about 2/3 of RADIUS at the centre
  const SPRING = 0.07;
  const DAMPING = 0.8;

  const n = pic.ink.reduce((sum, v) => sum + v, 0);
  const homeX = new Float32Array(n);
  const homeY = new Float32Array(n);
  const weight = new Float32Array(n);
  const ox = new Float32Array(n);
  const oy = new Float32Array(n);
  const vx = new Float32Array(n);
  const vy = new Float32Array(n);
  let k = 0;
  for (let j = 0; j < pic.h; j++) {
    for (let i = 0; i < pic.w; i++) {
      if (!pic.ink[j * pic.w + i]) continue;
      homeX[k] = (i + 0.5) * SCALE;
      homeY[k] = (j + 0.5) * SCALE;
      weight[k] = 0.7 + Math.random() * 0.6;
      k++;
    }
  }

  let px = 0;
  let py = 0;
  let over = false;

  return {
    enter(x, y) {
      px = x;
      py = y;
      over = true;
    },
    move(x, y) {
      px = x;
      py = y;
    },
    leave() {
      over = false;
    },
    step() {
      let energy = 0;
      for (let i = 0; i < n; i++) {
        let ax = -SPRING * ox[i];
        let ay = -SPRING * oy[i];
        if (over) {
          const dx = homeX[i] + ox[i] - px;
          const dy = homeY[i] + oy[i] - py;
          const d = Math.hypot(dx, dy);
          if (d < RADIUS && d > 0.01) {
            const t = 1 - d / RADIUS;
            const f = (PUSH * t * Math.sqrt(t)) / weight[i];
            ax += (dx / d) * f;
            ay += (dy / d) * f;
          }
        }
        vx[i] = (vx[i] + ax) * DAMPING;
        vy[i] = (vy[i] + ay) * DAMPING;
        ox[i] += vx[i];
        oy[i] += vy[i];
        energy +=
          Math.abs(vx[i]) + Math.abs(vy[i]) + Math.abs(ox[i]) * 0.05 + Math.abs(oy[i]) * 0.05;
      }
      // Still moving while the pointer is over the image, or until every dot is home.
      if (over || energy > n * 0.01) return true;
      ox.fill(0);
      oy.fill(0);
      vx.fill(0);
      vy.fill(0);
      return false;
    },
    draw(pixels) {
      pixels.fill(0);
      const half = SCALE / 2;
      for (let i = 0; i < n; i++) {
        fillDot(
          pic,
          pixels,
          Math.round(homeX[i] + ox[i] - half),
          Math.round(homeY[i] + oy[i] - half),
          ACCENT,
        );
      }
    },
  };
}

// The greyscale image, dithered again each frame with the matrix that made the image. Under the
// pointer the grey is lifted and its contrast raised, fading out to the edge of the light, so
// the highlights burn out to bare paper and the shadows hold.
function lamp(pic: Picture): Effect {
  const RADIUS = 90 * SCALE;
  const at = follower(RADIUS, 0.2);
  const gray = pic.gray;

  return {
    ...at,
    step: at.step,
    draw(pixels) {
      if (!gray) {
        drawInk(pic, pixels, ACCENT);
        return;
      }
      pixels.fill(0);
      const r = Math.max(at.r, 1);
      for (let j = 0; j < pic.h; j++) {
        const dy = (j + 0.5) * SCALE - at.y;
        for (let i = 0; i < pic.w; i++) {
          let v = gray[j * pic.w + i];
          const dx = (i + 0.5) * SCALE - at.x;
          const d = Math.hypot(dx, dy) / r;
          if (at.r >= 1 && d < 1) {
            const t = 1 - d;
            const light = t * t * (3 - 2 * t); // smoothstep: soft edge
            v = Math.min(255, Math.max(0, (v - 128) * (1 + 1.2 * light) + 128 + 95 * light));
          }
          if (v < BAYER[(j & 3) * 4 + (i & 3)]) fillDot(pic, pixels, i * SCALE, j * SCALE, ACCENT);
        }
      }
    },
  };
}

// A field of heat, one value a dot. The pointer heats the dots around it and every dot cools a
// little each frame, so the pointer leaves a trail that fades. Heat darkens the greyscale
// image (when data-gray gives one), which is dithered again, so ink floods in where the
// pointer passes. A dot is drawn in the accent colour when its heat beats its place in the
// dither matrix, so the colour fades in dithered steps from solid blue near the pointer to
// black at the edge of the trail. Where nothing is hot the dots match the image exactly.
function spread(pic: Picture): Effect {
  const RADIUS = 80; // in dots
  const COOLING = 0.97;
  const DARKEN = 120; // how far full heat darkens the grey, out of 255
  const heat = new Float32Array(pic.w * pic.h);
  let px = 0;
  let py = 0;
  let over = false;

  return {
    enter(x, y) {
      px = x / SCALE;
      py = y / SCALE;
      over = true;
    },
    move(x, y) {
      px = x / SCALE;
      py = y / SCALE;
    },
    leave() {
      over = false;
    },
    step() {
      let most = 0;
      for (let i = 0; i < heat.length; i++) {
        heat[i] *= COOLING;
        if (heat[i] > most) most = heat[i];
      }
      if (over) {
        const i0 = Math.max(0, Math.floor(px - RADIUS));
        const i1 = Math.min(pic.w - 1, Math.ceil(px + RADIUS));
        const j0 = Math.max(0, Math.floor(py - RADIUS));
        const j1 = Math.min(pic.h - 1, Math.ceil(py + RADIUS));
        for (let j = j0; j <= j1; j++) {
          for (let i = i0; i <= i1; i++) {
            const d = Math.hypot(i + 0.5 - px, j + 0.5 - py) / RADIUS;
            if (d >= 1) continue;
            const t = 1 - d;
            const warm = t * t * (3 - 2 * t);
            const k = j * pic.w + i;
            if (warm > heat[k]) heat[k] = warm;
          }
        }
        return true;
      }
      if (most > 0.02) return true;
      heat.fill(0);
      return false;
    },
    draw(pixels) {
      pixels.fill(0);
      for (let j = 0; j < pic.h; j++) {
        for (let i = 0; i < pic.w; i++) {
          const k = j * pic.w + i;
          const m = BAYER[(j & 3) * 4 + (i & 3)];
          const on = pic.gray ? pic.gray[k] - DARKEN * heat[k] < m : pic.ink[k];
          if (!on) continue;
          fillDot(pic, pixels, i * SCALE, j * SCALE, heat[k] * 255 > m ? ACCENT : BLACK);
        }
      }
    },
  };
}
