/*
 * One search over three sources: the HomeFlix library, the ISP catalog and
 * TMDB. The library search also matches descriptions and genres, so a word
 * like "love" can return dozens of library titles that only mention it. If
 * each source were simply listed after the other, those weak hits would push
 * every ISP and TMDB title out of view. Instead every hit is ranked by how
 * well its title matches the query; a title found in several places is shown
 * once, from the best place (library, then ISP, then TMDB).
 */

export type SearchSource = "library" | "isp" | "tmdb";

const SOURCE_RANK: Record<SearchSource, number> = { library: 0, isp: 1, tmdb: 2 };

/** Letters and digits only, so "Spider-Man" and "spiderman" are one title. */
export const titleKey = (t?: string | null) => (t || "").toLowerCase().replace(/[^a-z0-9]/g, "");

const words = (s: string) => s.toLowerCase().split(/[^a-z0-9]+/).filter(Boolean);

/**
 * How well a title matches the query, best first:
 * 0 the whole title, 1 the title starts with it, 2 every word starts a word
 * of the title, 3 the title contains it, 4 it matched elsewhere (description,
 * cast, genre).
 */
export function titleScore(title: string, query: string): number {
  const t = titleKey(title);
  const q = titleKey(query);
  if (!t || !q) return 4;
  if (t === q) return 0;
  if (t.startsWith(q)) return 1;
  const tw = words(title);
  const qw = words(query);
  if (qw.length && qw.every((w) => tw.some((x) => x.startsWith(w)))) return 2;
  if (t.includes(q) || (qw.length && qw.every((w) => t.includes(w)))) return 3;
  return 4;
}

export type Hit<T> = { source: SearchSource; title: string; item: T };

/**
 * Ranks hits from every source together. Within a score the library comes
 * first, then ISP, then TMDB, each in the order its source returned them.
 */
export function unify<T>(query: string, hits: Hit<T>[]): Hit<T>[] {
  const best = new Map<string, { hit: Hit<T>; order: number }>();
  const loose: { hit: Hit<T>; order: number }[] = [];
  hits.forEach((hit, order) => {
    const k = titleKey(hit.title);
    if (!k) {
      loose.push({ hit, order });
      return;
    }
    const had = best.get(k);
    if (!had || SOURCE_RANK[hit.source] < SOURCE_RANK[had.hit.source]) best.set(k, { hit, order });
  });
  return [...best.values(), ...loose]
    .map((e) => ({ ...e, score: titleScore(e.hit.title, query) }))
    .sort((a, b) => a.score - b.score || SOURCE_RANK[a.hit.source] - SOURCE_RANK[b.hit.source] || a.order - b.order)
    .map((e) => e.hit);
}

/** TMDB multi-search rows that are titles (people are left out), with one title field. */
export function tmdbTitles<T extends { media_type?: string; title?: string; name?: string }>(rows: T[] | null | undefined) {
  return (rows || [])
    .filter((r) => r && (r.media_type === "movie" || r.media_type === "tv" || (!r.media_type && !!(r.title || r.name))))
    .map((r) => ({ ...r, title: r.title || r.name || "" }));
}
