export type LibraryKind = "movie" | "tv" | "mixed";
export type LibraryStyle = "landscape" | "poster" | "ranked" | "spotlight";
export type LibraryCard = {
  id: number; href: string; title: string; year?: number; series: boolean;
  poster?: string; banner?: string; logo?: string | null; trailer?: string;
  match?: number; stream?: string; previewId?: number; rating?: number;
  genre?: string; overview?: string;
};

// Prefer a local copy of the same release. Movie and series IDs may overlap.
export function mixLibrary(local: LibraryCard[], remote: LibraryCard[], limit: number, ranked = false) {
  const key = (m: LibraryCard) => [m.series, m.title.trim().toLowerCase(), m.year || 0].join("|");
  const available = new Set(local.map(key));
  const localRoutes = new Set(local.map(m => m.href));
  const unique = remote.filter(m => !available.has(key(m)) && !localRoutes.has(m.href));
  const seen = new Set<string>();
  const routes = new Set<string>();
  const result: LibraryCard[] = [];
  for (let i=0; i<Math.max(local.length, unique.length); i++) {
    for (const m of [local[i],unique[i]]) {
      if (!m || seen.has(key(m)) || routes.has(m.href)) continue;
      seen.add(key(m));
      routes.add(m.href);
      result.push(m);
    }
  }
  if (ranked) result.sort((a,b) => (b.rating || 0)-(a.rating || 0));
  return result.slice(0, Math.min(50, Math.max(1, limit)));
}
