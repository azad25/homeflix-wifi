"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import { Search, X } from "lucide-react";
import Navbar from "../../components/Navbar";
import { getApiUrl } from "../../lib/api";
import { usePageTitle } from "@/hooks/usePageTitle";
import { useNavigate } from "@/hooks/useNavigate";
import { ispData, ispHref, ispKey, queryString, type ISPPage, type ISPQuery, type ISPTitle } from "@/lib/ispLibrary";
import { tmdbTitles, unify, type Hit } from "@/lib/unifiedSearch";
import { mediaTrailer, TileTrailerLayer, TileTrailerSound, useTileTrailer, type TrailerSource } from "@/components/tv/TileTrailer";

/*
 * Netflix-style search, laid out like the TV app's search screen:
 * a search field and a genre list on the left, a poster grid on the right.
 * There is no on-screen keyboard: the field is a normal text box.
 *
 *   empty field  -> "Your Search Recommendations" (trending + newest films + newest shows,
 *                   with titles to stream from the ISP catalog mixed in)
 *   typing       -> one grid: library films and shows (episodes fold into their show),
 *                   ISP titles and TMDB titles, ranked together by how well the title
 *                   matches; a title in several places shows once (library, ISP, TMDB).
 *                   TMDB titles (not in the library or the ISP catalog) carry a TMDB tag
 *                   and open the TMDB title page.
 *   a genre      -> that genre's films and shows, library and ISP together
 */

const GENRES = [
  "Action", "Comedy", "Drama", "Thriller", "Science Fiction", "Horror", "Romance",
  "Animation", "Crime", "Adventure", "Family", "Mystery", "Documentary",
];

const RECOMMENDATIONS = "Your Search Recommendations";
const NEW_WINDOW_MS = 14 * 24 * 3600 * 1000;

type Tile = {
  key: string;
  title: string;
  href: string;
  poster: string[];
  caption: string;
  badge?: string | null;
  /** Where the title comes from, shown on the poster (only TMDB titles carry one). */
  tag?: string;
  /** Trailer played in the tile on hover. */
  trailer?: TrailerSource;
};

type Media = Record<string, any>;
type Series = Record<string, any>;

// ---------------------------------------------------------------- genre matching
// Movie (TMDB) and series genre names differ ("Science Fiction" vs "Sci-Fi & Fantasy"),
// so match on words and a few aliases, as the TV app does.
const GENRE_GROUPS = [
  ["science fiction", "sci fi", "scifi"],
  ["war", "war & politics"],
  ["action", "action & adventure"],
  ["adventure", "action & adventure"],
];
const norm = (s: string) => s.toLowerCase().replace(/[^a-z0-9& ]/g, " ").replace(/\s+/g, " ").trim();
const parts = (s: string) => norm(s).split(" & ").map((p) => p.trim()).filter(Boolean);
const expand = (t: string) => new Set([t, ...GENRE_GROUPS.filter((g) => g.includes(t)).flat()]);
function genreMatches(genre: string, names: string[]): boolean {
  const g = norm(genre);
  if (!g) return false;
  const wanted = new Set<string>();
  [g, ...parts(g)].forEach((t) => expand(t).forEach((w) => wanted.add(w)));
  return names.some((raw) => {
    const n = norm(raw);
    return !!n && [n, ...parts(n)].some((p) => wanted.has(p));
  });
}

const genreNames = (m: Media): string[] => [
  ...((m.genres || []) as any[]).map((g) => (typeof g === "string" ? g : g?.name)).filter(Boolean),
  ...((m.genre_names || []) as string[]),
];

// ---------------------------------------------------------------- tiles
const yearOf = (m: Media): number | null => {
  if (m.year) return m.year;
  const d = m.release_date || m.first_air_date;
  const y = d ? new Date(d).getFullYear() : NaN;
  return Number.isFinite(y) && y > 1900 ? y : null;
};
const rating = (r?: number) => (r && r > 0 ? `★ ${r.toFixed(1)}` : null);
const isNew = (m: Media) => {
  const t = m.created_at ? new Date(m.created_at).getTime() : NaN;
  return Number.isFinite(t) && Date.now() - t < NEW_WINDOW_MS;
};

function movieTile(m: Media, api: string): Tile {
  return {
    key: `m-${m.id}`,
    title: m.title,
    href: `/movie/${m.id}`,
    poster: [
      m.poster_path ? `${api}/api/posters/${m.id}` : "",
      m.poster_path && !String(m.poster_path).startsWith("/api/") ? `https://image.tmdb.org/t/p/w342${m.poster_path}` : "",
      `${api}/api/thumbnails/${m.id}`,
    ].filter(Boolean),
    caption: [yearOf(m), "Movie", rating(m.rating)].filter(Boolean).join(" · "),
    badge: isNew(m) ? "Recently Added" : null,
    trailer: mediaTrailer({ ...m, type: "movie" }),
  };
}

function seriesTile(s: Series, api: string): Tile {
  return {
    key: `s-${s.id}`,
    title: s.title,
    href: `/tv-series/${s.id}`,
    poster: [`${api}/api/series/${s.id}/poster`],
    caption: [yearOf(s), "TV Show", rating(s.rating)].filter(Boolean).join(" · "),
    trailer: mediaTrailer({ ...s, type: "series" }),
  };
}

function tmdbTile(r: Media): Tile {
  const tv = r.media_type === "tv";
  return {
    key: `t-${r.media_type}-${r.id}`,
    title: r.title || r.name,
    href: `/tmdb-movie/${r.id}?type=${tv ? "tv" : "movie"}`,
    poster: [r.poster_path ? `https://image.tmdb.org/t/p/w342${r.poster_path}` : "", r.backdrop_path ? `https://image.tmdb.org/t/p/w342${r.backdrop_path}` : ""].filter(Boolean),
    caption: [yearOf(r), tv ? "TV Show" : "Movie", rating(r.vote_average)].filter(Boolean).join(" · "),
    tag: "TMDB",
    trailer: { tmdb: r.id, series: tv },
  };
}

function ispTile(i: ISPTitle): Tile {
  const tv = i.episode != null || i.season != null;
  return {
    key: `i-${ispKey(i)}`,
    title: i.title,
    href: ispHref(i),
    poster: [i.poster || "", i.banner || ""].filter(Boolean),
    caption: [i.year || null, tv ? "TV Show" : "Movie", rating(i.rating), i.provider].filter(Boolean).join(" · "),
    trailer: { trailer: i.trailer || null, tmdb: i.trailer_match || null, series: tv },
  };
}

/** Every word of the query appears in the title; spaces and punctuation are
 * ignored, so "spiderman" finds "Spider-Man" (as the server's search does). */
const words = (q: string) => q.toLowerCase().split(/[^a-z0-9]+/).filter(Boolean);
function titleMatches(title: string, q: string): boolean {
  const t = (title || "").toLowerCase();
  const spaced = " " + t.replace(/[^a-z0-9]+/g, " ") + " ";
  const compact = t.replace(/[^a-z0-9]/g, "");
  const ws = words(q);
  if (!ws.length) return t.includes(q.toLowerCase());
  return compact.includes(ws.join("")) || ws.every((w) => spaced.includes(" " + w) || compact.includes(w));
}

/** ISP catalog pages for one search or genre (one page is 24 titles). */
async function ispTitles(query: ISPQuery, pages: number, signal: AbortSignal): Promise<ISPTitle[]> {
  const out: ISPTitle[] = [];
  for (let page = 1; page <= pages; page++) {
    try {
      const data = await ispData<ISPPage>("titles?" + queryString({ ...query, page: String(page) }), signal);
      out.push(...(data.items || []));
      if (!data.more) break;
    } catch {
      break; // no ISP catalog, or it is offline: the library alone
    }
  }
  return out;
}

/** ISP titles that the library doesn't already have under the same name. */
function ispExtras(items: ISPTitle[], have: Set<string>): Tile[] {
  return items.filter((i) => {
    const k = titleKey(i.title);
    return !!k && !have.has(k) && (have.add(k), true);
  }).map(ispTile);
}

const uniq = (tiles: Tile[]) => {
  const seen = new Set<string>();
  return tiles.filter((t) => (seen.has(t.key) ? false : (seen.add(t.key), true)));
};
const titleKey = (t: string) => (t || "").toLowerCase().replace(/[^a-z0-9]/g, "");
const isEpisode = (m: Media) => m.series_id != null || m.type === "episode" || m.type === "tv" || m.type === "series";
// The library search returns whole shows as { type: "tv", id, series_id } rows.
const isShowHit = (m: Media) => m.type === "tv" && m.series_id != null && Number(m.series_id) === Number(m.id);

type TMDBPage = { results?: Media[]; total_pages?: number };

/** TMDB titles for a search: the full search (20 a page, two pages), or the
 * short suggestion list (5) if the full search isn't answering. `onPage` gets
 * every title found so far after each page. */
async function tmdbSearch(api: string, q: string, signal: AbortSignal, onPage: (rows: Media[]) => void) {
  const url = (page: number) => `${api}/api/tmdb/search?q=${encodeURIComponent(q)}&page=${page}`;
  const first = await getJSON<TMDBPage>(url(1), signal, 12000);
  if (!first) {
    const short = await getJSON<TMDBPage>(`${api}/api/tmdb/suggestions?q=${encodeURIComponent(q)}`, signal, 12000);
    onPage(short?.results || []);
    return;
  }
  let rows = first.results || [];
  onPage(rows);
  if ((first.total_pages || 1) > 1 && !signal.aborted) {
    const second = await getJSON<TMDBPage>(url(2), signal, 12000);
    if (second?.results?.length) {
      rows = [...rows, ...second.results];
      onPage(rows);
    }
  }
}

async function getJSON<T>(url: string, signal: AbortSignal, ms = 8000): Promise<T | null> {
  try {
    const r = await fetch(url, { signal: AbortSignal.any([signal, AbortSignal.timeout(ms)]) });
    return r.ok ? ((await r.json()) as T) : null;
  } catch {
    return null;
  }
}

// ---------------------------------------------------------------- page
export default function SearchPage() {
  usePageTitle("Search");
  const navigate = useNavigate();
  const api = getApiUrl();
  const input = useRef<HTMLInputElement>(null);

  const [query, setQuery] = useState("");
  const [genre, setGenre] = useState<string | null>(null);
  const [series, setSeries] = useState<Series[]>([]);
  const [movies, setMovies] = useState<Media[]>([]);
  const [recommendations, setRecommendations] = useState<Tile[] | null>(null);
  const [results, setResults] = useState<Tile[]>([]);
  const [loading, setLoading] = useState(false);
  const [done, setDone] = useState(false);

  // A query in the address (?q=, from the nav bar) starts a search.
  useEffect(() => {
    const q = new URLSearchParams(window.location.search).get("q");
    if (q) setQuery(q);
  }, []);

  // Keep the address in step with the field, without adding history entries.
  useEffect(() => {
    const url = new URL(window.location.href);
    if (query.trim()) url.searchParams.set("q", query.trim());
    else url.searchParams.delete("q");
    window.history.replaceState(window.history.state, "", url.toString());
  }, [query]);

  // Recommendations, like the TV app: trending, then the newest films, then the newest shows.
  useEffect(() => {
    const ctl = new AbortController();
    (async () => {
      const [trending, latest, shows, streams] = await Promise.all([
        getJSON<Media[]>(`${api}/api/recommendations/trending?limit=30`, ctl.signal, 6000),
        getJSON<Media[]>(`${api}/api/media/movies?limit=40`, ctl.signal),
        getJSON<Series[]>(`${api}/api/series`, ctl.signal, 10000),
        ispTitles({ surface: "search" }, 1, ctl.signal),
      ]);
      if (ctl.signal.aborted) return;
      const allShows = (Array.isArray(shows) ? shows : [])
        .slice()
        .sort((a, b) => new Date(b.created_at || 0).getTime() - new Date(a.created_at || 0).getTime());
      const newest = (Array.isArray(latest) ? latest : [])
        .slice()
        .sort((a, b) => new Date(b.created_at || 0).getTime() - new Date(a.created_at || 0).getTime());
      const seen = new Set<number>();
      const films = [...(Array.isArray(trending) ? trending : []), ...newest].filter(
        (m) => m && !isEpisode(m) && !seen.has(m.id) && (seen.add(m.id), true),
      );
      setSeries(allShows);
      setMovies(films);
      const local = [...films.slice(0, 24).map((m) => movieTile(m, api)), ...allShows.slice(0, 8).map((s) => seriesTile(s, api))];
      const have = new Set(local.map((t) => titleKey(t.title)));
      // Mix the titles to stream in among the library's, one in every three tiles.
      const extra = ispExtras(streams, have).slice(0, 16);
      const mixed: Tile[] = [];
      local.forEach((t, n) => {
        mixed.push(t);
        if (n % 2 === 1 && extra.length) mixed.push(extra.shift()!);
      });
      setRecommendations(uniq([...mixed, ...extra]));
    })();
    return () => ctl.abort();
  }, [api]);

  // The show list arrives late (it can be large); look shows up through a ref
  // so its arrival doesn't restart a search that is already under way.
  const seriesRef = useRef<Series[]>([]);
  seriesRef.current = series;

  // Typing: the library, the ISP catalog and TMDB are searched at once and
  // shown as one grid, ranked by how well each title matches (see
  // lib/unifiedSearch). Each source shows up as soon as it answers; a source
  // that fails or is slow leaves the others' results in place.
  useEffect(() => {
    const q = query.trim();
    if (!q || genre) return;
    const ctl = new AbortController();
    setLoading(true);
    setDone(false);
    const timer = setTimeout(() => {
      let local: Tile[] = [];
      let streams: ISPTitle[] = [];
      let tmdb: Media[] = [];
      let libraryBack = false;
      let tmdbBack = false;
      let ispBack = false;
      let ispDone = false;
      const render = () => {
        if (ctl.signal.aborted) return;
        const hits: Hit<Tile>[] = [
          ...local.map((t) => ({ source: "library" as const, title: t.title, item: t })),
          ...streams.map((i) => ({ source: "isp" as const, title: i.title, item: ispTile(i) })),
          ...tmdbTitles(tmdb).filter((r) => r.poster_path || r.backdrop_path).map((r) => ({ source: "tmdb" as const, title: r.title, item: tmdbTile(r) })),
        ];
        setResults(uniq(unify(q, hits).map((h) => h.item)));
        // "No results" only once every source has answered (or given up).
        if (libraryBack && tmdbBack && ispBack) setDone(true);
        if (libraryBack && tmdbBack && ispDone) setLoading(false);
      };
      getJSON<Media[]>(`${api}/api/media/search?q=${encodeURIComponent(q)}&limit=60`, ctl.signal).then((found) => {
        const shows = seriesRef.current;
        const library: Tile[] = shows.filter((s) => titleMatches(s.title, q)).map((s) => seriesTile(s, api));
        for (const m of Array.isArray(found) ? found : []) {
          if (isShowHit(m)) {
            // A show the search found: use the full record when it is loaded.
            library.push(seriesTile(shows.find((s) => s.id === m.series_id) || m, api));
          } else if (isEpisode(m)) {
            const show = shows.find((s) => s.id === m.series_id);
            library.push(show ? seriesTile(show, api) : seriesTile({ id: m.series_id, title: m.series_title || m.title }, api));
          } else library.push(movieTile(m, api));
        }
        local = uniq(library);
        libraryBack = true;
        render();
      });
      tmdbSearch(api, q, ctl.signal, (rows) => {
        tmdb = rows;
        tmdbBack = true;
        render();
      }).finally(() => {
        // A search that failed outright still counts as answered.
        if (!tmdbBack) {
          tmdbBack = true;
          render();
        }
      });
      (async () => {
        for (let page = 1; page <= 3 && !ctl.signal.aborted; page++) {
          let more = false;
          try {
            const data = await ispData<ISPPage>("titles?" + queryString({ surface: "search", q, page: String(page) }), ctl.signal);
            streams = [...streams, ...(data.items || [])];
            more = data.more;
          } catch {
            // no ISP catalog, or it is offline: the other sources alone
          }
          ispBack = true;
          ispDone = !more || page === 3;
          render();
          if (!more) break;
        }
      })();
    }, 300);
    return () => {
      clearTimeout(timer);
      ctl.abort();
    };
  }, [query, genre, api]);

  // A genre: the server's films in that genre (or, if it sends none, the films
  // already loaded) and the shows whose genres match.
  useEffect(() => {
    if (!genre) return;
    const ctl = new AbortController();
    setLoading(true);
    setDone(false);
    (async () => {
      const [found, streams] = await Promise.all([
        getJSON<Media[]>(`${api}/api/media/genre/${encodeURIComponent(genre)}?limit=40`, ctl.signal),
        ispTitles({ surface: "search", genre }, 3, ctl.signal),
      ]);
      if (ctl.signal.aborted) return;
      const fromServer = (Array.isArray(found) ? found : []).filter((m) => !isEpisode(m));
      const films = fromServer.length ? fromServer : movies.filter((m) => genreMatches(genre, genreNames(m)));
      const shows = series.filter((s) => genreMatches(genre, genreNames(s)));
      // Films and shows alternate, so a genre's shows aren't all at the bottom.
      const filmTiles = films.map((m) => movieTile(m, api));
      const showTiles = shows.map((s) => seriesTile(s, api));
      const local: Tile[] = [];
      for (let n = 0; n < Math.max(filmTiles.length, showTiles.length); n++) {
        if (filmTiles[n]) local.push(filmTiles[n]);
        if (showTiles[n]) local.push(showTiles[n]);
      }
      const unique = uniq(local);
      const have = new Set(unique.map((t) => titleKey(t.title)));
      setResults([...unique, ...ispExtras(streams, have)]);
      setLoading(false);
      setDone(true);
    })();
    return () => ctl.abort();
  }, [genre, movies, series, api]);

  const type = useCallback((value: string) => {
    setGenre(null);
    setQuery(value);
  }, []);
  const pickGenre = useCallback((g: string) => {
    setQuery("");
    setGenre((current) => (current === g ? null : g));
  }, []);
  const clear = useCallback(() => {
    setQuery("");
    setGenre(null);
    input.current?.focus();
  }, []);

  const q = query.trim();
  const browsing = !q && !genre;
  const tiles = browsing ? recommendations || [] : results;
  const busy = browsing ? recommendations === null : loading || !done;

  const nothing = !browsing && done && !tiles.length;
  const title = browsing ? RECOMMENDATIONS : genre ? (nothing ? `Nothing in ${genre} yet` : genre) : nothing ? `No results for “${q}”` : `Results for “${q}”`;

  return (
    <div className="min-h-screen bg-black text-white">
      <Navbar onSearch={type} />

      <div className="mx-auto flex max-w-[1800px] flex-col gap-6 px-4 pb-24 pt-24 md:flex-row md:gap-10 md:px-10 md:pt-28">
        {/* ------------------------------------------------ search field + genres */}
        <aside className="md:sticky md:top-28 md:h-[calc(100vh-8rem)] md:w-[280px] md:shrink-0 md:overflow-y-auto">
          <div className="relative">
            <Search className="pointer-events-none absolute left-3.5 top-1/2 h-[18px] w-[18px] -translate-y-1/2 text-white/45" />
            <input
              ref={input}
              type="search"
              autoFocus
              enterKeyHint="search"
              autoComplete="off"
              spellCheck={false}
              value={query}
              onChange={(e) => type(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Escape") clear();
                if (e.key === "Enter") (e.target as HTMLInputElement).blur();
              }}
              placeholder="Search movies & shows"
              aria-label="Search movies and shows"
              className="h-11 w-full rounded-md border border-white/10 bg-[#1b1b1d] pl-10 pr-10 text-[15px] text-white placeholder-white/45 outline-none transition-colors focus:border-white/60 focus:bg-[#232326] [&::-webkit-search-cancel-button]:hidden"
            />
            {(query || genre) && (
              <button
                type="button"
                onClick={clear}
                aria-label="Clear search"
                className="absolute right-2 top-1/2 flex h-7 w-7 -translate-y-1/2 items-center justify-center rounded-full text-white/60 hover:bg-white/10 hover:text-white"
              >
                <X className="h-4 w-4" />
              </button>
            )}
          </div>

          <nav aria-label="Genres" className="mt-4 md:mt-5">
            <ul className="-mx-4 flex gap-2 overflow-x-auto px-4 pb-1 [scrollbar-width:none] md:mx-0 md:block md:space-y-0.5 md:overflow-visible md:px-0 [&::-webkit-scrollbar]:hidden">
              {GENRES.map((g) => {
                const selected = genre === g;
                return (
                  <li key={g} className="shrink-0">
                    <button
                      type="button"
                      onClick={() => pickGenre(g)}
                      aria-pressed={selected}
                      className={[
                        "whitespace-nowrap rounded-full border px-3.5 py-1.5 text-sm transition-colors md:w-full md:rounded md:border-0 md:px-3 md:py-2 md:text-left md:text-[17px]",
                        "outline-none focus-visible:bg-white focus-visible:text-black md:hover:bg-white md:hover:text-black",
                        selected
                          ? "border-white bg-white font-semibold text-black md:bg-transparent md:text-white"
                          : "border-white/15 text-white/65 hover:text-white",
                      ].join(" ")}
                    >
                      {g}
                    </button>
                  </li>
                );
              })}
            </ul>
          </nav>
        </aside>

        {/* ------------------------------------------------ results */}
        <main className="min-w-0 flex-1">
          <div className="flex items-center gap-3.5">
            <h1 className="text-xl font-semibold text-white md:text-2xl" aria-live="polite">{title}</h1>
            {busy && <span className="h-5 w-5 animate-spin rounded-full border-[3px] border-[#e50914] border-t-transparent" aria-label="Loading" />}
          </div>

          {busy && !tiles.length ? (
            <PosterGrid>
              {Array.from({ length: 18 }, (_, i) => (
                <div key={i} className="aspect-[2/3] animate-pulse rounded-md bg-white/[0.06]" />
              ))}
            </PosterGrid>
          ) : nothing ? (
            <p className="mt-4 max-w-md text-[15px] text-white/55">
              {genre ? "Try another genre, or search for a title." : "Check the spelling, or try a title, an actor or a genre."}
            </p>
          ) : (
            <PosterGrid>
              {tiles.map((t) => (
                <ResultTile key={t.key} tile={t} onOpen={() => navigate.push(t.href)} />
              ))}
            </PosterGrid>
          )}

        </main>
      </div>
    </div>
  );
}

function PosterGrid({ children }: { children: React.ReactNode }) {
  return (
    <div className="mt-4 grid grid-cols-3 gap-x-2.5 gap-y-3.5 sm:grid-cols-4 md:gap-x-3 lg:grid-cols-5 2xl:grid-cols-6">
      {children}
    </div>
  );
}

/** Poster tile like the TV app's: grows a little and gets a white ring on
 * hover or keyboard focus, and shows the title over the bottom of the art. */
function ResultTile({ tile, onOpen }: { tile: Tile; onOpen: () => void }) {
  const [idx, setIdx] = useState(0);
  const src = tile.poster[idx];
  const trailer = useTileTrailer(tile.trailer || {}, !!tile.trailer);
  return (
    <div className="relative" onMouseEnter={trailer.start} onMouseLeave={trailer.stop} onFocus={trailer.start} onBlur={trailer.stop}>
    <a
      href={tile.href}
      onClick={(e) => {
        if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
        e.preventDefault();
        onOpen();
      }}
      aria-label={[tile.title, tile.caption, tile.tag].filter(Boolean).join(", ")}
      title={tile.title}
      className="group relative block aspect-[2/3] overflow-hidden rounded-md bg-[#1b1b1d] outline-none ring-white transition-transform duration-200 ease-out hover:z-10 hover:scale-[1.06] hover:ring-[3px] focus-visible:z-10 focus-visible:scale-[1.06] focus-visible:ring-[3px]"
    >
      {src ? (
        <img src={src} alt="" loading="lazy" decoding="async" onError={() => setIdx((i) => i + 1)} className="absolute inset-0 h-full w-full object-cover" />
      ) : (
        <div className="absolute inset-0 flex flex-col items-center justify-center gap-2 bg-gradient-to-br from-zinc-800 to-zinc-900 p-3 text-center">
          <span className="text-3xl font-bold text-white/30">{tile.title?.charAt(0)?.toUpperCase() || "?"}</span>
          <span className="line-clamp-2 text-xs font-semibold text-white/60">{tile.title}</span>
        </div>
      )}
      <TileTrailerLayer trailer={trailer} portrait />
      <div className="pointer-events-none absolute inset-x-0 bottom-0 translate-y-1 bg-gradient-to-t from-black/90 via-black/60 to-transparent p-2 pt-8 opacity-0 transition-all duration-200 group-hover:translate-y-0 group-hover:opacity-100 group-focus-visible:translate-y-0 group-focus-visible:opacity-100">
        <p className="line-clamp-2 text-[13px] font-semibold leading-tight text-white">{tile.title}</p>
        {tile.caption && <p className="mt-0.5 truncate text-[11px] text-white/70">{tile.caption}</p>}
      </div>
      {tile.tag && (
        <span className="pointer-events-none absolute left-1.5 top-1.5 rounded-[3px] border border-white/25 bg-black/70 px-1.5 py-0.5 text-[10px] font-bold tracking-wide text-white backdrop-blur-sm">
          {tile.tag}
        </span>
      )}
      {tile.badge && (
        <span className="pointer-events-none absolute bottom-1.5 left-1/2 -translate-x-1/2 whitespace-nowrap rounded-[3px] bg-[#e50914] px-1.5 py-0.5 text-[10px] font-bold text-white transition-opacity group-hover:opacity-0 group-focus-visible:opacity-0">
          {tile.badge}
        </span>
      )}
    </a>
    <TileTrailerSound trailer={trailer} className="absolute right-1.5 top-1.5 z-20" />
    </div>
  );
}
