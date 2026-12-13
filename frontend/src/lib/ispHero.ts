import type { Media } from "../types/media";
import type { ISPTitle } from "./ispLibrary";

export type HeroMovie = Media & { isp?: ISPTitle };

export function heroMovies(local: Media[], latest: ISPTitle[], limit: number): HeroMovie[] {
  const key = (m: Media | ISPTitle) => m.title.trim().toLowerCase() + "|" + m.year;
  const seen = new Set(local.map(key));
  const ids = new Set(local.map(m => m.id));
  const remote: HeroMovie[] = [];
  for (const item of latest) {
    const match = item.href?.match(/^\/movie\/(\d+)$/);
    const id = Number(match?.[1]);
    // Respect the server's local-copy preference and virtual ID collision checks.
    if (!Number.isSafeInteger(id) || id < 1600000002 || ids.has(id) || seen.has(key(item))) continue;
    if (!item.banner || !item.trailer || !/^[\w-]{11}$/.test(item.trailer)) continue;
    ids.add(id);
    seen.add(key(item));
    remote.push({
      id, isp: item, title: item.title, type: "movie", year: item.year,
      description: item.description, rating: item.rating, quality: item.quality,
      tmdb_backdrop_url: item.banner, tmdb_poster_url: item.poster || item.banner,
      logo_path: item.logo, tmdb_trailer_url: "https://www.youtube.com/watch?v=" + item.trailer,
      genres: item.genres?.split(",").map((name, i) => ({id: i, name: name.trim()})),
    });
  }
  const slides: HeroMovie[] = [];
  for (let i = 0; i < Math.max(local.length, remote.length) && slides.length < limit; i++) {
    if (local[i]) slides.push(local[i]);
    if (remote[i]) slides.push(remote[i]);
  }
  return slides.slice(0, limit);
}
