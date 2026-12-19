// The web player's pause screen: newest titles with a badge that says what
// is new about each (GET /api/pause/feed, see docs/PAUSE_SCREEN.md).
import { getApiUrl } from "@/lib/api";

export type BadgeTone = "red" | "amber" | "blue" | "green" | "neutral";

export interface PauseItem {
  key: string;
  type: "movie" | "series";
  id?: number;
  tmdb_id?: number;
  title: string;
  year?: number;
  rating?: number;
  genres: string[];
  overview?: string;
  poster?: string;
  backdrop?: string;
  logo?: string;
  href: string;
  source: string;
  source_label?: string;
  badge: string;
  badge_tone: BadgeTone;
  note?: string;
  added_at?: string;
  released?: string;
}

export interface PauseRow {
  id: string;
  title: string;
  items: PauseItem[];
}

export interface PauseFeed {
  slides: PauseItem[];
  rows: PauseRow[];
}

const FEED_QUERY = "?isp=1";

let cached: { at: number; feed: Promise<PauseFeed | null> } | null = null;
let ready: PauseFeed | null = null;

/** The last answer, if one has arrived (so the pause screen opens with its slides). */
export function peekPauseFeed(): PauseFeed | null {
  return ready;
}

/** One request every few minutes: pausing again reuses the answer. */
export function loadPauseFeed(): Promise<PauseFeed | null> {
  if (cached && Date.now() - cached.at < 3 * 60_000) return cached.feed;
  const feed = fetch(`${getApiUrl()}/api/pause/feed${FEED_QUERY}`, { cache: "no-store" })
    .then(r => (r.ok ? r.json() : null))
    .then((d: PauseFeed | null) => (d && Array.isArray(d.slides) && Array.isArray(d.rows) ? d : null))
    .catch(() => null);
  cached = { at: Date.now(), feed };
  feed.then(d => { if (d) ready = d; else cached = null; });
  return feed;
}

/** Server paths ("/api/...") become full URLs; TMDB images get a size that fits the screen. */
export function pauseArt(url: string | undefined, kind: "backdrop" | "poster" | "logo"): string {
  if (!url) return "";
  let out = url.startsWith("/api/") ? getApiUrl() + url : url;
  if (out.startsWith("https://image.tmdb.org/t/p/") && typeof window !== "undefined") {
    const px = window.innerWidth * (window.devicePixelRatio || 1);
    const size = kind === "backdrop" ? (px > 1600 ? "original" : "w1280") : kind === "poster" ? "w342" : "w500";
    out = out.replace(/\/t\/p\/[^/]+\//, `/t/p/${size}/`);
  }
  return out;
}

/** The colours of a badge. */
export const badgeStyle: Record<BadgeTone, string> = {
  red: "bg-red-600 text-white",
  amber: "bg-amber-400 text-black",
  blue: "bg-sky-500 text-white",
  green: "bg-emerald-500 text-black",
  neutral: "bg-white/85 text-black",
};
