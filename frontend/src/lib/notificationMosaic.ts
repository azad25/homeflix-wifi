// Layout engine for the live tile wall on the Notifications page.
//
// The wall is a grid of roughly square cells sized from the real pixel size of
// the area, so a tile's shape (in cells) always maps to a sensible shape on
// screen. Tiles never overlap and the wall stays filled: when a tile changes,
// only its own area (plus at most a few neighbours) is rebuilt, and every hole
// is filled straight away. Pure functions, no React, so it is easy to test.

import type { Notification } from '@/types/notifications';

export type TileKind = 'hero' | 'large' | 'banner' | 'medium' | 'poster' | 'small';

export interface MosaicGrid {
  cols: number;
  rows: number;
}

export interface MosaicTile {
  id: string;
  notification: Notification;
  kind: TileKind;
  x: number;
  y: number;
  w: number;
  h: number;
  createdAt: number;
  /** May play a trailer or preview clip (hero and a few large tiles). */
  video: boolean;
}

interface Shape {
  kind: TileKind;
  w: number;
  h: number;
  weight: number;
}

// Shapes in cells. Cells are close to square, so 2x3 reads as a poster,
// 6x2 as a banner and 6x4 / 7x4 as a widescreen hero.
export const SHAPES: Shape[] = [
  { kind: 'hero', w: 7, h: 4, weight: 2 },
  { kind: 'hero', w: 6, h: 4, weight: 3 },
  { kind: 'hero', w: 5, h: 3, weight: 2 },
  { kind: 'large', w: 5, h: 3, weight: 2 },
  { kind: 'large', w: 4, h: 3, weight: 4 },
  { kind: 'banner', w: 6, h: 2, weight: 3 },
  { kind: 'banner', w: 5, h: 2, weight: 3 },
  { kind: 'banner', w: 4, h: 2, weight: 3 },
  { kind: 'medium', w: 3, h: 3, weight: 3 },
  { kind: 'medium', w: 3, h: 2, weight: 6 },
  { kind: 'medium', w: 2, h: 2, weight: 5 },
  { kind: 'poster', w: 2, h: 3, weight: 5 },
  { kind: 'poster', w: 1, h: 2, weight: 2 },
  { kind: 'small', w: 2, h: 1, weight: 2 },
  { kind: 'small', w: 1, h: 1, weight: 1 },
];

const MAX_VIDEO_TILES = 3;
const MAX_EVICTIONS = 3;

export type Rng = () => number;

/** Cell grid for a wall of the given pixel size. */
export function computeGrid(width: number, height: number): MosaicGrid {
  if (!(width > 0) || !(height > 0)) return { cols: 0, rows: 0 };
  const target = width < 640 ? 84 : width < 1024 ? 104 : width < 1600 ? 120 : 136;
  return {
    cols: Math.max(3, Math.round(width / target)),
    rows: Math.max(2, Math.round(height / target)),
  };
}

// ---------------------------------------------------------------------------
// Content helpers

export const hasPosterArt = (n: Notification) =>
  !!(n.poster_url || n.movie_ids?.length || n.media_details?.[0]?.poster_url || n.media_details?.[0]?.id);

export const hasWideArt = (n: Notification) =>
  !!(n.backdrop_url || n.movie_ids?.length || n.media_details?.[0]?.backdrop_url || n.media_details?.[0]?.id);

function suitability(kind: TileKind, n: Notification): number {
  switch (kind) {
    case 'hero':
      return (n.trailer_key ? 3 : 0) + (hasWideArt(n) ? 2 : 0) + (n.overview ? 1 : 0);
    case 'large':
      return (n.trailer_key ? 2 : 0) + (hasWideArt(n) ? 2 : 0) + (n.overview ? 1 : 0);
    case 'poster':
      return hasPosterArt(n) ? 2 : 0;
    case 'banner':
    case 'medium':
      return (hasWideArt(n) ? 2 : 0) + (n.logo_url ? 1 : 0);
    default:
      return hasPosterArt(n) || hasWideArt(n) ? 1 : 0;
  }
}

/** Takes the best-suited notification for a shape out of the (shuffled) pool. */
function takeFromPool(pool: Notification[], kind: TileKind): Notification | undefined {
  if (pool.length === 0) return undefined;
  let best = 0;
  let bestScore = -1;
  const look = Math.min(pool.length, 10);
  for (let i = 0; i < look; i++) {
    const s = suitability(kind, pool[i]);
    if (s > bestScore) {
      best = i;
      bestScore = s;
    }
  }
  return pool.splice(best, 1)[0];
}

// ---------------------------------------------------------------------------
// Grid helpers

export function shuffle<T>(items: T[], rng: Rng = Math.random): T[] {
  const a = [...items];
  for (let i = a.length - 1; i > 0; i--) {
    const j = Math.floor(rng() * (i + 1));
    [a[i], a[j]] = [a[j], a[i]];
  }
  return a;
}

function weightedPick<T extends { weight: number }>(items: T[], rng: Rng): T {
  const total = items.reduce((s, i) => s + i.weight, 0);
  let r = rng() * total;
  for (const item of items) {
    r -= item.weight;
    if (r <= 0) return item;
  }
  return items[items.length - 1];
}

function occupancy(tiles: MosaicTile[], grid: MosaicGrid): Int32Array {
  const occ = new Int32Array(grid.cols * grid.rows).fill(-1);
  tiles.forEach((t, i) => mark(occ, grid, t, i));
  return occ;
}

function mark(occ: Int32Array, grid: MosaicGrid, t: { x: number; y: number; w: number; h: number }, value: number) {
  for (let y = t.y; y < t.y + t.h; y++) {
    for (let x = t.x; x < t.x + t.w; x++) occ[y * grid.cols + x] = value;
  }
}

function isFree(occ: Int32Array, grid: MosaicGrid, x: number, y: number, w: number, h: number): boolean {
  if (x < 0 || y < 0 || x + w > grid.cols || y + h > grid.rows) return false;
  for (let yy = y; yy < y + h; yy++) {
    for (let xx = x; xx < x + w; xx++) if (occ[yy * grid.cols + xx] !== -1) return false;
  }
  return true;
}

const overlaps = (a: { x: number; y: number; w: number; h: number }, b: { x: number; y: number; w: number; h: number }) =>
  a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

function caps(grid: MosaicGrid): Record<TileKind, number> {
  return {
    hero: grid.cols >= 18 && grid.rows >= 6 ? 2 : 1,
    large: 3,
    banner: 3,
    medium: Infinity,
    poster: Infinity,
    small: Infinity,
  };
}

function countKinds(tiles: MosaicTile[]): Record<TileKind, number> {
  const c: Record<TileKind, number> = { hero: 0, large: 0, banner: 0, medium: 0, poster: 0, small: 0 };
  for (const t of tiles) c[t.kind]++;
  return c;
}

let idCounter = 0;
function makeTile(n: Notification, shape: { kind: TileKind; w: number; h: number }, x: number, y: number, now: number, videoSlots: number): MosaicTile {
  return {
    id: `tile_${now.toString(36)}_${(idCounter++).toString(36)}_${n.id}`,
    notification: n,
    kind: shape.kind,
    x,
    y,
    w: shape.w,
    h: shape.h,
    createdAt: now,
    video: (shape.kind === 'hero' || shape.kind === 'large') && videoSlots > 0,
  };
}

const videoCount = (tiles: MosaicTile[]) => tiles.filter(t => t.video).length;

// ---------------------------------------------------------------------------
// Public operations

/** Fills every empty cell it can, top-left first, with notifications from the pool. */
export function fillHoles(tiles: MosaicTile[], pool: Notification[], grid: MosaicGrid, rng: Rng = Math.random, now = Date.now()): MosaicTile[] {
  const out = [...tiles];
  if (grid.cols === 0 || grid.rows === 0) return out;
  const occ = occupancy(out, grid);
  const counts = countKinds(out);
  const limit = caps(grid);

  for (let y = 0; y < grid.rows; y++) {
    for (let x = 0; x < grid.cols; x++) {
      if (occ[y * grid.cols + x] !== -1) continue;
      if (pool.length === 0) return out;
      const candidates = SHAPES.filter(s => counts[s.kind] < limit[s.kind] && isFree(occ, grid, x, y, s.w, s.h));
      const shape = candidates.length ? weightedPick(candidates, rng) : { kind: 'small' as TileKind, w: 1, h: 1 };
      const n = takeFromPool(pool, shape.kind);
      if (!n) return out;
      const tile = makeTile(n, shape, x, y, now, MAX_VIDEO_TILES - videoCount(out));
      mark(occ, grid, tile, out.length);
      out.push(tile);
      counts[tile.kind]++;
    }
  }
  return out;
}

/** A fresh wall: one hero somewhere, then everything else around it. */
export function buildLayout(notifications: Notification[], grid: MosaicGrid, rng: Rng = Math.random, now = Date.now()): MosaicTile[] {
  if (grid.cols === 0 || grid.rows === 0) return [];
  const pool = shuffle(notifications.filter(n => n && n.id && n.title), rng);
  const tiles: MosaicTile[] = [];
  const heroShapes = SHAPES.filter(s => s.kind === 'hero' && s.w <= grid.cols && s.h <= grid.rows);
  if (heroShapes.length && pool.length) {
    const shape = weightedPick(heroShapes, rng);
    const x = Math.floor(rng() * (grid.cols - shape.w + 1));
    const y = Math.floor(rng() * (grid.rows - shape.h + 1));
    const n = takeFromPool(pool, 'hero');
    if (n) tiles.push(makeTile(n, shape, x, y, now, MAX_VIDEO_TILES));
  }
  return fillHoles(tiles, pool, grid, rng, now);
}

/**
 * Keeps whatever still fits after a resize or a feed refresh (with the fresh
 * notification objects), drops tiles whose notification is gone, refills holes.
 */
export function relayout(prev: MosaicTile[], notifications: Notification[], grid: MosaicGrid, rng: Rng = Math.random, now = Date.now()): MosaicTile[] {
  const valid = notifications.filter(n => n && n.id && n.title);
  if (prev.length === 0) return buildLayout(valid, grid, rng, now);
  const byId = new Map(valid.map(n => [n.id, n]));
  const kept: MosaicTile[] = [];
  for (const t of prev) {
    const fresh = byId.get(t.notification.id);
    if (!fresh || t.x + t.w > grid.cols || t.y + t.h > grid.rows) continue;
    if (kept.some(k => overlaps(k, t) || k.notification.id === t.notification.id)) continue;
    kept.push(fresh === t.notification ? t : { ...t, notification: fresh });
  }
  if (kept.length === 0) return buildLayout(valid, grid, rng, now);
  const shown = new Set(kept.map(t => t.notification.id));
  const pool = shuffle(valid.filter(n => !shown.has(n.id)), rng);
  return fillHoles(kept, pool, grid, rng, now);
}

/**
 * One live change. An older tile either shows something new or changes size;
 * a bigger shape may take over up to three unprotected neighbours. Holes left
 * behind are filled at once. Protected tiles (playing a trailer, or shown too
 * briefly) are never touched.
 */
export function morphStep(
  tiles: MosaicTile[],
  notifications: Notification[],
  grid: MosaicGrid,
  isProtected: (t: MosaicTile) => boolean,
  rng: Rng = Math.random,
  now = Date.now(),
): MosaicTile[] {
  if (grid.cols === 0 || grid.rows === 0) return tiles;
  const candidates = tiles.filter(t => !isProtected(t)).sort((a, b) => a.createdAt - b.createdAt);
  if (candidates.length === 0) return tiles;
  // Older tiles change first, with some randomness.
  const victim = candidates[Math.floor(rng() * Math.ceil(candidates.length / 2))];

  const shown = new Set(tiles.map(t => t.notification.id));
  const pool = shuffle(
    notifications.filter(n => n && n.id && n.title && !shown.has(n.id)),
    rng,
  );
  const resizeOnly = pool.length === 0 || rng() < 0.2;

  const others = tiles.filter(t => t.id !== victim.id);
  const counts = countKinds(others);
  const limit = caps(grid);

  type Plan = { shape: { kind: TileKind; w: number; h: number }; x: number; y: number; evicted: MosaicTile[] };
  let plan: Plan | null = null;

  const shapes = shuffle(
    SHAPES.filter(s => s.w <= grid.cols && s.h <= grid.rows && counts[s.kind] < limit[s.kind]),
    rng,
  );
  for (let attempt = 0; attempt < 8 && !plan && shapes.length; attempt++) {
    const shape = weightedPick(shapes, rng);
    if (resizeOnly && shape.w === victim.w && shape.h === victim.h) continue;
    const anchors = [
      [victim.x, victim.y],
      [victim.x + victim.w - shape.w, victim.y + victim.h - shape.h],
      [victim.x, victim.y + victim.h - shape.h],
      [victim.x + victim.w - shape.w, victim.y],
    ];
    for (const [ax, ay] of anchors) {
      const x = Math.min(Math.max(0, ax), grid.cols - shape.w);
      const y = Math.min(Math.max(0, ay), grid.rows - shape.h);
      const rect = { x, y, w: shape.w, h: shape.h };
      if (!overlaps(rect, victim)) continue;
      const evicted = others.filter(t => overlaps(t, rect));
      if (evicted.length > MAX_EVICTIONS || evicted.some(isProtected)) continue;
      plan = { shape, x, y, evicted };
      break;
    }
  }

  if (!plan) {
    if (resizeOnly && pool.length === 0) return tiles; // nothing new and no room to grow
    plan = { shape: { kind: victim.kind, w: victim.w, h: victim.h }, x: victim.x, y: victim.y, evicted: [] };
  }

  const evictedIds = new Set(plan.evicted.map(t => t.id));
  const remaining = others.filter(t => !evictedIds.has(t.id));
  const keepNotification = resizeOnly && !(plan.shape.w === victim.w && plan.shape.h === victim.h && plan.x === victim.x && plan.y === victim.y);
  const n = keepNotification ? victim.notification : takeFromPool(pool, plan.shape.kind);
  if (!n) return tiles;

  const slots = MAX_VIDEO_TILES - videoCount(remaining);
  const next = makeTile(n, plan.shape, plan.x, plan.y, now, slots);
  if (keepNotification) next.id = victim.id; // same tile growing or shrinking: animate, don't remount
  remaining.push(next);

  // Whatever left the wall can come back to fill holes.
  if (!keepNotification) pool.push(victim.notification);
  for (const t of plan.evicted) pool.push(t.notification);
  return fillHoles(remaining, shuffle(pool, rng), grid, rng, now);
}

// ---------------------------------------------------------------------------
// What a tile shows at its real pixel size

export type TileContentLayout = 'art' | 'compact' | 'regular' | 'full';

export function tileContentLayout(width: number, height: number): { layout: TileContentLayout; portrait: boolean } {
  const portrait = height > width * 1.15;
  if (width < 140 || height < 104) return { layout: 'art', portrait };
  if (portrait) return { layout: width < 170 || height < 230 ? 'compact' : 'regular', portrait };
  if (height < 180 || width < 250) return { layout: 'compact', portrait };
  if (height < 290 || width < 440) return { layout: 'regular', portrait };
  return { layout: 'full', portrait };
}
