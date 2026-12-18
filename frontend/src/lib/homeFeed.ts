// The web Home page's hero and rows come from one server list
// (GET /api/home/feed), where every title has a score made of how new it is,
// how recently it arrived, how close it is to what you watch, its rating and
// whether it's trending. See docs/HOME_FEED.md.
import { getApiUrl } from "@/lib/api";
import { mediaBackdropUrl, mediaLogoUrl, mediaPosterUrl } from "@/lib/mediaArt";
import type { Media } from "@/types/media";

export interface HomeItem {
  id: number;
  type: "movie" | "series";
  title: string;
  year?: number;
  rating?: number;
  genre_names?: string[];
  description?: string;
  poster_path?: string;
  backdrop_path?: string;
  tmdb_poster_url?: string;
  tmdb_backdrop_url?: string;
  tmdb_trailer_url?: string;
  logo_path?: string;
  tmdb_id?: number;
  external_href?: string;
  trailer_match?: number;
  is_local?: boolean;
  score: number;
  reason?: string;
  released?: string;
  added_at?: number;
}

export interface HomeRow {
  id: string;
  title: string;
  subtitle?: string;
  style: "landscape" | "spotlight" | "ranked";
  items: HomeItem[];
}

export interface HomeFeed {
  personalized: boolean;
  hero: HomeItem[];
  rows: HomeRow[];
}

let pending: Promise<HomeFeed | null> | null = null;
let pendingAt = 0;

/** One request per page view: the hero and the rows share it. */
export function loadHomeFeed(): Promise<HomeFeed | null> {
  if (pending && Date.now() - pendingAt < 30_000) return pending;
  pendingAt = Date.now();
  pending = fetch(`${getApiUrl()}/api/home/feed?limit=20&isp=1`, { cache: "no-store" })
    .then((r) => (r.ok ? r.json() : null))
    .then((d: HomeFeed | null) => (d && Array.isArray(d.rows) ? d : null))
    .catch(() => null);
  return pending;
}

export const homeHref = (it: HomeItem) =>
  it.external_href || (it.type === "series" ? `/tv-series/${it.id}` : `/movie/${it.id}`);

export const homeBackdrop = (it: HomeItem): string => {
  if (it.external_href) return it.backdrop_path || it.poster_path || "";
  if (it.type === "series") {
    return it.tmdb_backdrop_url || (it.backdrop_path?.startsWith("http") ? it.backdrop_path : `${getApiUrl()}/api/series/${it.id}/backdrop`);
  }
  return mediaBackdropUrl(it);
};

export const homePoster = (it: HomeItem): string =>
  it.external_href ? it.poster_path || it.backdrop_path || "" : mediaPosterUrl(it);

export const homeLogo = (it: HomeItem): string | null => {
  if (it.external_href) return it.logo_path || null;
  return it.type === "series" ? null : mediaLogoUrl(it);
};

/** A hero slide: art and logo as full URLs (ext), opened by type. */
export const homeSlide = (it: HomeItem): Media & { ext: true; href: string } => ({
  id: it.id,
  ext: true,
  href: homeHref(it),
  title: it.title,
  type: it.type,
  series_id: it.type === "series" ? it.id : undefined,
  year: it.year,
  rating: it.rating,
  description: it.description,
  tmdb_id: it.tmdb_id,
  tmdb_backdrop_url: homeBackdrop(it),
  tmdb_poster_url: homePoster(it),
  // The hero hides a logo that fails to load and shows the title instead.
  logo_path: homeLogo(it) || (it.type === "series" && !it.external_href ? `${getApiUrl()}/api/series/${it.id}/logo` : undefined),
  tmdb_trailer_url: it.tmdb_trailer_url,
  genres: (it.genre_names || []).map((name, i) => ({ id: i, name })),
} as Media & { ext: true; href: string });
