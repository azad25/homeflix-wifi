import { getApiUrl } from "./api";
import type { ComingSoonItem } from "../components/comingsoon/ComingSoonShowcase";

export type ComingSoonLineup = { movies: ComingSoonItem[]; series: ComingSoonItem[] };

// One request for the whole page (hero and the Coming Soon rows), kept a minute.
let cached: { at: number; data: Promise<ComingSoonLineup> } | null = null;

export function loadComingSoon(): Promise<ComingSoonLineup> {
  if (cached && Date.now() - cached.at < 60_000) return cached.data;
  const data = fetch(`${getApiUrl()}/api/comingsoon`, { cache: "no-store" })
    .then((r) => (r.ok ? r.json() : {}))
    .then((d: Partial<ComingSoonLineup>) => ({ movies: d.movies || [], series: d.series || [] }))
    .catch(() => ({ movies: [], series: [] }));
  cached = { at: Date.now(), data };
  return data;
}

/** "Friday, March 5, 2027", as on the TV home. */
export function comingSoonDate(it: Pick<ComingSoonItem, "release_date">): string {
  const d = new Date(it.release_date + "T00:00:00");
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleDateString("en-US", { weekday: "long", month: "long", day: "numeric", year: "numeric" });
}

/** Short form for small places, e.g. "Mar 5". */
export function comingSoonShortDate(it: Pick<ComingSoonItem, "release_date">): string {
  const d = new Date(it.release_date + "T00:00:00");
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleDateString("en-US", { month: "short", day: "numeric" });
}

/**
 * Coming Soon titles for a home hero: those with a YouTube trailer and a
 * backdrop, movies and series taken in turn by rank, at most `max`.
 */
export function comingSoonHeroPicks(l: ComingSoonLineup, max = 3): ComingSoonItem[] {
  const ok = (it: ComingSoonItem) => !!it.backdrop_url && /^[\w-]{11}$/.test(it.trailer?.youtube_id || "");
  const m = l.movies.filter(ok);
  const s = l.series.filter(ok);
  const out: ComingSoonItem[] = [];
  for (let i = 0; out.length < max && (i < m.length || i < s.length); i++) {
    if (m[i]) out.push(m[i]);
    if (s[i] && out.length < max) out.push(s[i]);
  }
  return out;
}

/**
 * Put Coming Soon slides in between the others: after the 1st, 3rd and 5th
 * title (as on the TV home), any left over at the end.
 */
export function mixComingSoon<T>(library: T[], coming: T[]): T[] {
  if (!coming.length) return library;
  if (!library.length) return coming;
  const out: T[] = [];
  let c = 0;
  library.forEach((t, i) => {
    out.push(t);
    if (i % 2 === 0 && c < coming.length) out.push(coming[c++]);
  });
  while (c < coming.length) out.push(coming[c++]);
  return out;
}

/** Turn Notify Me on or off. Resolves to the new state, or null if it failed. */
export async function setComingSoonNotify(it: Pick<ComingSoonItem, "media_type" | "tmdb_id">, on: boolean): Promise<boolean | null> {
  try {
    const r = on
      ? await fetch(`${getApiUrl()}/api/comingsoon/notify`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ media_type: it.media_type, tmdb_id: it.tmdb_id }),
        })
      : await fetch(`${getApiUrl()}/api/comingsoon/notify/${it.media_type}/${it.tmdb_id}`, { method: "DELETE" });
    if (!r.ok) return null;
    cached = null;
    return on;
  } catch {
    return null;
  }
}
