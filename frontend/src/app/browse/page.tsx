"use client";

import { ispData, ispHref, ispKey, queryString, type ISPPage, type ISPTitle } from "@/lib/ispLibrary";
import { TVPageHeader, TVPageShell, TVGridSkeleton } from '@/components/tv/TVPage';
import React, { useState, useEffect, useCallback, useMemo, useRef } from "react";
import { usePageTitle } from '@/hooks/usePageTitle';
import { Film, Search, X, Grid, List } from "lucide-react";
import { useNavigate } from '@/hooks/useNavigate';
import { Media } from "../../types/media";
import VideoPlayer from "../../components/VideoPlayer";
import LibraryMix from "@/components/widgets/LibraryMix";
import Navbar from "../../components/Navbar";
import RedLoader from "../../components/RedLoader";
import { getApiUrl, fetchUniqueRecommendations, preloadAssets, smartSearch, fetchMediaByGenre } from "../../lib/api";
import NetflixMediaCard from "../../components/NetflixMediaCard";
import {
  MagneticButton,
  FloatingElement
} from '@/components/scrollx';
import HomeflixHero from "@/components/HomeflixHero";
import { BackendWidgetRenderer } from '@/components/widgets';

interface Genre {
  id: number;
  name: string;
  description: string;
}

// ISP titles sit in the same grid as library ones. They keep their ISP row
// so each tile opens its own copy.
type LibraryItem = Media & { isp?: ISPTitle };
const ispOf = (m: Media) => (m as LibraryItem).isp;

// Series and media rows come from separate tables with overlapping ids.
const isSeriesItem = (m: Media) => (m as any).type === 'series';
const browseKey = (m: Media) => {
  const isp = ispOf(m);
  return isp ? `isp-${ispKey(isp)}` : `${isSeriesItem(m) ? 'series' : 'media'}-${m.id}`;
};

const ISP_BASE = 1600000000;
const PAGE = 24;
const normTitle = (t?: string) => (t || '').toLowerCase().replace(/&/g, 'and').replace(/[^a-z0-9]+/g, '');
const ispKind = (i: ISPTitle) => (i.episode != null ? 'tv' : 'movie');

function ispMedia(i: ISPTitle): LibraryItem {
  const tv = i.episode != null;
  const genres = (i.genres || '').split(/[,|/]/).map(g => g.trim()).filter(Boolean);
  return {
    // A string id keeps the card from falling back to a library poster.
    id: `isp-${i.source_id}-${i.id}` as unknown as number,
    type: tv ? 'series' : 'movie',
    title: i.title,
    description: i.description || '',
    year: i.year || undefined,
    rating: i.rating || 0,
    poster_url: i.poster || i.banner || '',
    tmdb_backdrop_url: i.banner || '',
    genres: genres.map(name => ({ name })),
    genre_names: genres,
    created_at: i.added ? new Date(i.added * 1000).toISOString() : '',
    view_count: 0,
    quality: tv ? undefined : i.quality,
    isp: i,
  } as unknown as LibraryItem;
}

// The library copy wins: same TMDB title, same title and year, or an ISP
// title the server already links to a library movie.
function libraryIndex(all: Media[]) {
  const keys = new Set<string>();
  const ids = new Set<number>();
  for (const m of all) {
    const kind = isSeriesItem(m) ? 'tv' : 'movie';
    if (kind === 'movie') ids.add(Number(m.id));
    const tmdb = Number((m as any).tmdb_id) || 0;
    if (tmdb > 0) keys.add(`tmdb:${kind}:${tmdb}`);
    if (m.title) keys.add(`t:${kind}:${normTitle(m.title)}:${m.year || 0}`);
  }
  return { keys, ids };
}
function inLibrary(i: ISPTitle, lib: ReturnType<typeof libraryIndex>) {
  const kind = ispKind(i);
  const linked = /^\/movie\/(\d+)$/.exec(i.href || '');
  if (linked && Number(linked[1]) < ISP_BASE && lib.ids.has(Number(linked[1]))) return true;
  if (i.trailer_match && lib.keys.has(`tmdb:${kind}:${i.trailer_match}`)) return true;
  const title = normTitle(i.title);
  return lib.keys.has(`t:${kind}:${title}:${i.year || 0}`) || (kind === 'tv' && lib.keys.has(`t:tv:${title}:0`));
}

// One order for both kinds of tile, matching how the server orders ISP pages.
const dayOf = (m: Media) => {
  const t = Date.parse(String(m.created_at || ''));
  return Number.isFinite(t) ? Math.floor(t / 86400000) : 0;
};
const lowerTitle = (m: Media) => (m.title || '').toLowerCase();
function compareFor(sortBy: string): (a: Media, b: Media) => number {
  switch (sortBy) {
    case 'title':
      return (a, b) => (lowerTitle(a) < lowerTitle(b) ? -1 : lowerTitle(a) > lowerTitle(b) ? 1 : 0);
    case 'rating':
      return (a, b) => (b.rating || 0) - (a.rating || 0);
    case 'popular':
      return (a, b) => (b.view_count || 0) - (a.view_count || 0) || (b.rating || 0) - (a.rating || 0);
    default:
      return (a, b) => dayOf(b) - dayOf(a) || (b.year || 0) - (a.year || 0);
  }
}
const ISP_SORT: Record<string, string> = { recent: 'added', title: 'title', rating: 'rating', popular: 'rating' };

// Search results: exact title, then title start, then a word start, then the rest.
function searchScore(m: Media, q: string) {
  const t = (m.title || '').toLowerCase();
  if (t === q) return 0;
  if (t.startsWith(q)) return 1;
  if ((' ' + t.replace(/[^a-z0-9]+/g, ' ')).includes(' ' + q)) return 2;
  return t.includes(q) ? 3 : 4;
}

type ISPState = { key: string; items: ISPTitle[]; page: number; more: boolean; loading: boolean };
type ISPGenres = { genres: { name: string; count: number }[]; total: number };
type Kind = 'all' | 'movie' | 'tv';

/** Every word of the query appears in the title; spaces and punctuation are
 * ignored, so "spiderman" finds "Spider-Man" (as the server's search does). */
function titleMatches(title: string, q: string): boolean {
  const t = (title || '').toLowerCase();
  const spaced = ' ' + t.replace(/[^a-z0-9]+/g, ' ') + ' ';
  const compact = t.replace(/[^a-z0-9]/g, '');
  const ws = q.toLowerCase().split(/[^a-z0-9]+/).filter(Boolean);
  if (!ws.length) return t.includes(q.toLowerCase());
  return compact.includes(ws.join('')) || ws.every(w => spaced.includes(' ' + w) || compact.includes(w));
}
const genreKey = (name: string) => name.toLowerCase().replace(/[^a-z0-9]/g, '');
const YEARS = (() => {
  const now = new Date().getFullYear();
  return Array.from({ length: now - 1949 }, (_, i) => now - i);
})();

export default function BrowsePage() {
  usePageTitle('Browse Collection');
  const navigate = useNavigate();
  const [allMedia, setAllMedia] = useState<Media[]>([]);
  const [filteredMedia, setFilteredMedia] = useState<Media[]>([]);
  const [featuredMedia, setFeaturedMedia] = useState<Media[]>([]);
  const [genres, setGenres] = useState<Genre[]>([]);
  const [selectedGenre, setSelectedGenre] = useState<string>("all");
  const [sortBy, setSortBy] = useState<string>("recent");
  const [selectedYear, setSelectedYear] = useState<string>("all");
  const [kind, setKind] = useState<Kind>("all");
  const [ispGenres, setIspGenres] = useState<ISPGenres | null>(null);
  const [searchQuery, setSearchQuery] = useState<string>("");
  const [viewMode, setViewMode] = useState<string>("grid");
  const [selectedMedia, setSelectedMedia] = useState<Media | null>(null);
  const [isPlayerOpen, setIsPlayerOpen] = useState(false);
  const [loading, setLoading] = useState(true);
  const [searchLoading, setSearchLoading] = useState(false);
  const [visible, setVisible] = useState(PAGE);
  const [isp, setIsp] = useState<ISPState>({ key: '', items: [], page: 0, more: false, loading: false });
  const [ispPatient, setIspPatient] = useState(false);
  const ispRequest = useRef<AbortController | null>(null);

  const normalizeGenre = useCallback((value: string) => {
    return value
      .toLowerCase()
      .replace(/&/g, ' and ')
      .replace(/[-_]/g, ' ')
      .replace(/[^a-z0-9\s]/g, '')
      .replace(/\s+/g, ' ')
      .trim();
  }, []);

  const genreMatches = useCallback((mediaGenreName: string, targetGenre: string) => {
    const mediaNorm = normalizeGenre(mediaGenreName);
    const targetNorm = normalizeGenre(targetGenre);
    if (!mediaNorm || !targetNorm) return false;
    if (mediaNorm === targetNorm) return true;

    const sciFiTargets = new Set(['sci fi', 'science fiction', 'sci fi and fantasy', 'scifi']);
    if (sciFiTargets.has(targetNorm)) {
      return sciFiTargets.has(mediaNorm);
    }

    return false;
  }, [normalizeGenre]);

  const fetchFeaturedMedia = useCallback(async (mediaData: Media[]) => {
    try {
      console.log('🎬 Fetching unique featured media with session awareness...');

      // Use enhanced unique recommendations
      let featured: Media[] = [];

      try {
        featured = await fetchUniqueRecommendations('mixed', 20);
        console.log(`✅ Got ${featured.length} unique recommendations`);
      } catch {
        console.warn('❌ Unique recommendations failed, using fallback');

        // Fallback to regular API
        const apiUrl = getApiUrl();
        try {
          const response = await fetch(`${apiUrl}/api/movies?limit=20`);
          if (response.ok) {
            featured = await response.json();
          }
        } catch (fallbackError) {
          console.warn('❌ Fallback API also failed, using provided media data');
          featured = mediaData.slice(0, 20);
        }
      }

      // Filter for movies with HD/4K quality only for hero section
      if (featured.length > 0) {
        const hdMovies = featured.filter((item: Media) => {
          const isMovie = item.type === 'movie';
          const hasHDQuality = item.quality && (
            item.quality.toLowerCase().includes('hd') ||
            item.quality.toLowerCase().includes('4k') ||
            item.quality.toLowerCase().includes('1080p') ||
            item.quality.toLowerCase().includes('2160p')
          );
          return isMovie && hasHDQuality;
        });

        // If we have HD movies, use them; otherwise fall back to all movies
        if (hdMovies.length >= 5) {
          featured = hdMovies.slice(0, 8);
          console.log(`✅ Using ${featured.length} HD/4K movies for hero section`);
        } else {
          // Fall back to all movies if not enough HD content
          const allMovies = featured.filter((item: Media) => item.type === 'movie');
          featured = allMovies.slice(0, 8);
          console.log(`⚠️ Not enough HD content, using ${featured.length} movies for hero section`);
        }
      }

      // If still no movies, use highest rated movies from provided data
      if (featured.length === 0 && mediaData.length > 0) {
        const movies = mediaData.filter((item: Media) => item.type === 'movie');
        featured = movies
          .sort((a, b) => (b.rating || 0) - (a.rating || 0))
          .slice(0, 8);
        console.log(`✅ Using ${featured.length} highest rated movies from provided data`);
      }

      setFeaturedMedia(featured);

      // Preload assets for hero section (poster first, then thumbnail, then preview)
      if (featured.length > 0) {
        preloadAssets(featured, ['poster', 'thumbnail', 'preview']);
      }
    } catch (error) {
      console.error("Error fetching featured media:", error);
      // Fallback to highest rated from provided data
      if (mediaData.length > 0) {
        const featured = [...mediaData]
          .sort((a, b) => (b.rating || 0) - (a.rating || 0))
          .slice(0, 8);
        setFeaturedMedia(featured);
      }
    }
  }, []);

  const fetchData = useCallback(async () => {
    setLoading(true);
    try {
      const apiUrl = getApiUrl();

      // Fetch movies, TV series and genres with error handling
      const [moviesResponse, genresResponse, seriesResponse] = await Promise.all([
        fetch(`${apiUrl}/api/media/movies`).catch(() => null),
        fetch(`${apiUrl}/api/genres`).catch(() => null),
        fetch(`${apiUrl}/api/series`).catch(() => null)
      ]);

      let mediaData: Media[] = [];
      let genresData: Genre[] = [];

      if (moviesResponse && moviesResponse.ok) {
        mediaData = await moviesResponse.json();
      } else {
        console.warn('Failed to fetch movies, trying fallback endpoint');
        try {
          const fallbackResponse = await fetch(`${apiUrl}/api/movies`);
          if (fallbackResponse.ok) {
            mediaData = await fallbackResponse.json();
          }
        } catch (fallbackError) {
          console.error('Fallback movies endpoint also failed:', fallbackError);
        }
      }

      if (genresResponse && genresResponse.ok) {
        genresData = await genresResponse.json();
      } else {
        console.warn('Failed to fetch genres, using empty array');
      }

      // Merge TV series into the collection. Series and media live in separate
      // tables, so their ids DO overlap - always distinguish by type (see
      // isSeriesItem / browseKey). Poster resolves via the series poster endpoint.
      if (seriesResponse && seriesResponse.ok) {
        try {
          const seriesData = await seriesResponse.json();
          if (Array.isArray(seriesData)) {
            const seriesItems: Media[] = seriesData.map((s: any) => ({
              id: s.id,
              type: 'series',
              series_id: s.id,
              title: s.title || s.name || 'Untitled Series',
              description: s.description || s.overview || '',
              year: s.year || null,
              rating: s.rating || s.vote_average || 0,
              poster_url: `${apiUrl}/api/series/${s.id}/poster`,
              backdrop_path: s.backdrop_path || '',
              tmdb_backdrop_url: s.tmdb_backdrop_url || '',
              tmdb_id: s.tmdb_id || undefined,
              tmdb_trailer_url: s.tmdb_trailer_url || '',
              genres: (s.genre_names || []).map((n: string) => ({ name: n })),
              genre_names: s.genre_names || [],
              created_at: s.created_at,
              view_count: 0,
            } as Media));
            console.log(`📺 Merged ${seriesItems.length} TV series into browse collection`);
            mediaData = [...mediaData, ...seriesItems];
          }
        } catch (seriesError) {
          console.error('Failed to merge TV series:', seriesError);
        }
      }

      setAllMedia(mediaData);
      setGenres(genresData);

      // Fetch featured media from recommendations with fallback
      await fetchFeaturedMedia(mediaData);

    } catch (error) {
      console.error("Error fetching data:", error);
    } finally {
      setLoading(false);
    }
  }, [fetchFeaturedMedia]);

  const filterAndSortMedia = useCallback(async () => {
    let filtered = [...allMedia];

    // Use backend search if there's a search query
    if (searchQuery.trim()) {
      setSearchLoading(true);
      try {
        console.log(`🔍 Performing backend search for: "${searchQuery}"`);
        const searchResults = await smartSearch(searchQuery, 100);

        // Map the hits onto the collection's own rows. Series and media ids
        // overlap: the search returns a whole show as { type: "tv", id, series_id }
        // and an episode with its show's series_id, so never match those by id.
        const movies = new Map(allMedia.filter(m => !isSeriesItem(m)).map(m => [Number(m.id), m]));
        const shows = new Map(allMedia.filter(isSeriesItem).map(m => [Number(m.id), m]));
        const found: Media[] = [];
        for (const hit of (Array.isArray(searchResults) ? searchResults : []) as any[]) {
          const showId = hit.series_id != null ? Number(hit.series_id) : (hit.type === 'tv' || hit.type === 'series' || hit.type === 'episode' ? Number(hit.id) : NaN);
          const row = Number.isFinite(showId) ? shows.get(showId) : movies.get(Number(hit.id));
          if (row && !found.includes(row)) found.push(row);
        }
        filtered = found;

        // Shows whose title has every word of the query, in case the index missed them.
        const seriesMatches = allMedia.filter(m => isSeriesItem(m) && !found.includes(m) && titleMatches(m.title, searchQuery));
        if (seriesMatches.length > 0) {
          filtered = [...filtered, ...seriesMatches];
        }

        console.log(`✅ Backend search returned ${searchResults.length} results, filtered to ${filtered.length} main titles`);
      } catch (searchError) {
        console.error("Backend search failed, falling back to client-side search:", searchError);
        // Fallback to client-side search
        filtered = allMedia.filter(media =>
          titleMatches(media.title, searchQuery) ||
          (media.description || '').toLowerCase().includes(searchQuery.toLowerCase()) ||
          (media.genres || []).some(genre =>
            genre.name.toLowerCase().includes(searchQuery.toLowerCase())
          )
        );
      } finally {
        setSearchLoading(false);
      }
    }

    // Filter by genre - use backend API if no search query, otherwise filter client-side
    if (selectedGenre !== "all") {
      if (!searchQuery.trim()) {
        // Use backend genre API for better performance
        try {
          console.log(`🎭 Fetching media for genre: "${selectedGenre}"`);
          const genreResults = await fetchMediaByGenre(selectedGenre, 1);

          // Filter to only include items that are in allMedia (movies and TV series)
          const mediaIds = new Set(allMedia.filter(m => !isSeriesItem(m)).map(m => m.id));
          filtered = genreResults.filter((media: Media) => mediaIds.has(media.id));

          // Backend genre API covers media rows only - union in matching TV series
          const seriesGenreMatches = allMedia.filter(m =>
            isSeriesItem(m) &&
            (m.genres || []).some(genre => genreMatches(genre.name, selectedGenre))
          );
          if (seriesGenreMatches.length > 0) {
            filtered = [...filtered, ...seriesGenreMatches];
          }

          console.log(`✅ Backend genre API returned ${genreResults.length} results, filtered to ${filtered.length} main titles`);
        } catch (genreError) {
          console.error("Backend genre fetch failed, falling back to client-side filtering:", genreError);
          // Fallback to client-side filtering
          filtered = filtered.filter(media =>
            (media.genres || []).some(genre => genreMatches(genre.name, selectedGenre))
          );
        }
      } else {
        // Client-side filtering when we already have search results
        filtered = filtered.filter(media =>
          (media.genres || []).some(genre => genreMatches(genre.name, selectedGenre))
        );
      }
    }

    // Movies or TV shows
    if (kind !== 'all') {
      filtered = filtered.filter(m => (kind === 'tv') === isSeriesItem(m));
    }

    // Filter by year
    if (selectedYear !== "all") {
      const year = parseInt(selectedYear);
      filtered = filtered.filter(media => media.year === year);
    }

    // Sort media (only if not using search results, which are already relevance-sorted)
    if (!searchQuery.trim() && sortBy !== "recent") {
      switch (sortBy) {
        case "popular":
          filtered.sort((a, b) => (b.view_count || 0) - (a.view_count || 0));
          break;
        case "rating":
          filtered.sort((a, b) => (b.rating || 0) - (a.rating || 0));
          break;
        case "title":
          filtered.sort((a, b) => a.title.localeCompare(b.title));
          break;
      }
    } else if (!searchQuery.trim() && sortBy === "recent") {
      // Merged TV series would otherwise sit at the end - sort all by newest
      filtered.sort((a, b) => String(b.created_at || '').localeCompare(String(a.created_at || '')));
    } else if (searchQuery.trim() && sortBy !== "recent") {
      // Apply secondary sorting to search results if needed
      switch (sortBy) {
        case "popular":
          filtered.sort((a, b) => (b.view_count || 0) - (a.view_count || 0));
          break;
        case "rating":
          filtered.sort((a, b) => (b.rating || 0) - (a.rating || 0));
          break;
        case "title":
          filtered.sort((a, b) => a.title.localeCompare(b.title));
          break;
      }
    }

    setFilteredMedia(filtered);
  }, [allMedia, selectedGenre, sortBy, searchQuery, selectedYear, kind]);

  useEffect(() => {
    fetchData();
  }, [fetchData]);

  useEffect(() => {
    // Debounce search to avoid too many API calls
    const timeoutId = setTimeout(() => {
      filterAndSortMedia();
    }, searchQuery.trim() ? 300 : 0); // 300ms delay for search, immediate for other filters

    return () => clearTimeout(timeoutId);
  }, [allMedia, selectedGenre, sortBy, searchQuery, selectedYear, filterAndSortMedia]);

  // ISP titles for the same search, genre, year and order, a page at a time.
  const query = searchQuery.trim();
  const relevance = !!query && sortBy === 'recent';
  const ispParams = queryString({ q: query, genre: selectedGenre, year: selectedYear, kind, sort: relevance ? '' : ISP_SORT[sortBy] });

  // The ISP catalog's genres and size, so the genre list covers both libraries.
  useEffect(() => {
    const controller = new AbortController();
    ispData<ISPGenres>('genres', controller.signal).then(setIspGenres).catch(() => {});
    return () => controller.abort();
  }, []);

  // One genre list for both libraries: library genres first, then the ones only
  // the ISP catalog has. Counts add both (an ISP title the library also has
  // counts twice, which is rare and only affects the number).
  const genreList = useMemo(() => {
    const local = new Map<string, number>();
    for (const m of allMedia) {
      for (const g of m.genres || []) {
        const k = genreKey(g.name);
        if (k) local.set(k, (local.get(k) || 0) + 1);
      }
    }
    const isp = new Map((ispGenres?.genres || []).map(g => [genreKey(g.name), g]));
    const list = genres.map(g => ({ key: String(g.id), name: g.name, count: (local.get(genreKey(g.name)) || 0) + (isp.get(genreKey(g.name))?.count || 0) }));
    const have = new Set(genres.map(g => genreKey(g.name)));
    for (const g of ispGenres?.genres || []) {
      if (!have.has(genreKey(g.name)) && g.count > 0) list.push({ key: 'isp-' + g.name, name: g.name, count: g.count });
    }
    return list.filter(g => g.count > 0 || genres.some(x => x.name === g.name));
  }, [genres, allMedia, ispGenres]);
  const totalCount = allMedia.length + (ispGenres?.total || 0);
  const loadIsp = useCallback((key: string, page: number) => {
    ispRequest.current?.abort();
    const controller = new AbortController();
    ispRequest.current = controller;
    setIsp(s => (s.key === key ? { ...s, loading: true } : { key, items: [], page: 0, more: true, loading: true }));
    ispData<ISPPage>('titles?' + (key ? key + '&' : '') + 'page=' + page, controller.signal)
      .then(data => setIsp(s => (s.key !== key ? s : {
        key, page, more: data.more, loading: false,
        items: page === 1 ? data.items : [...s.items, ...data.items],
      })))
      .catch(() => {
        // Without the ISP catalog the grid is the library alone.
        if (!controller.signal.aborted) setIsp(s => (s.key !== key ? s : { ...s, more: false, loading: false }));
      });
  }, []);
  useEffect(() => {
    setVisible(PAGE);
    setIspPatient(false);
    const patience = setTimeout(() => setIspPatient(true), 1200);
    const timer = setTimeout(() => loadIsp(ispParams, 1), query ? 300 : 0);
    return () => { clearTimeout(timer); clearTimeout(patience); };
  }, [ispParams, query, loadIsp]);
  useEffect(() => () => ispRequest.current?.abort(), []);

  const lib = useMemo(() => libraryIndex(allMedia), [allMedia]);
  const ispNow = isp.key === ispParams ? isp : null;
  const ispItems = ispNow?.items;
  const ispTiles = useMemo(() => {
    const seen = new Set<string>();
    return (ispItems || []).filter(i => {
      const k = `${ispKind(i)}:${normTitle(i.title)}:${i.year || 0}`;
      if (seen.has(k) || inLibrary(i, lib)) return false;
      seen.add(k);
      return true;
    }).map(ispMedia);
  }, [ispItems, lib]);
  const ispWaiting = !!ispNow ? ispNow.page === 0 && ispNow.loading : true;
  const ispMore = !ispNow || ispNow.more;

  const merged = useMemo(() => {
    if (relevance) {
      const q = query.toLowerCase();
      const ranked = [
        ...filteredMedia.map((m, i) => ({ m, i })),
        ...ispTiles.map((m, i) => ({ m, i })),
      ];
      return ranked
        .sort((a, b) => searchScore(a.m, q) - searchScore(b.m, q) || a.i - b.i)
        .map(r => r.m);
    }
    const compare = compareFor(sortBy);
    return [...filteredMedia, ...ispTiles].sort(compare);
  }, [filteredMedia, ispTiles, relevance, query, sortBy]);

  // Show tiles only up to the last ISP title loaded so far, so a later ISP
  // page never has to slot in above tiles already on screen.
  const ready = useMemo(() => {
    if (ispWaiting && !ispPatient) return [];
    if (relevance || !ispMore || !ispItems?.length) return merged;
    const compare = compareFor(sortBy);
    const last = ispMedia(ispItems[ispItems.length - 1]);
    const cut = merged.findIndex(m => compare(m, last) > 0);
    return cut < 0 ? merged : merged.slice(0, cut);
  }, [merged, relevance, ispMore, ispItems, ispWaiting, ispPatient, sortBy]);

  const displayedMedia = ready.slice(0, visible);
  const hasMore = ready.length > visible || merged.length > ready.length || (!!ispNow && ispNow.more);
  const loadingMore = !!ispNow?.loading && ready.length < visible;
  // A short wait for the first ISP page, so tiles don't jump about.
  const settling = (ispWaiting && !ispPatient) || (displayedMedia.length === 0 && merged.length > 0 && ispMore);

  // Fetch the next ISP page when the tiles on screen need it.
  useEffect(() => {
    if (!ispNow || ispNow.loading || !ispNow.more || ispNow.page === 0 || ispNow.page >= 400) return;
    const short = relevance ? merged.length < visible : ready.length < visible;
    if (short) loadIsp(ispNow.key, ispNow.page + 1);
  }, [ispNow, relevance, merged.length, ready.length, visible, loadIsp]);

  const handleLoadMore = useCallback(() => setVisible(v => v + PAGE), []);

  const handlePlay = (media: Media) => {
    // An ISP tile opens its ISP title page, which plays the stream.
    const stream = ispOf(media);
    if (stream) {
      navigate.push(ispHref(stream));
      return;
    }
    // TV series have no direct stream - open the series page instead
    if (media.type === 'episode' || media.type === 'tv' || media.type === 'series') {
      navigate.push(`/tv-series/${media.series_id || media.id}`);
      return;
    }
    setSelectedMedia(media);
    setIsPlayerOpen(true);
  };

  const handleInfo = (media: Media) => {
    const stream = ispOf(media);
    if (stream) {
      navigate.push(ispHref(stream));
      return;
    }
    if (media.type === 'episode' || media.type === 'tv' || media.type === 'series') {
      navigate.push(`/tv-series/${media.series_id || media.id}`);
    } else {
      navigate.push(`/movie/${media.id}`);
    }
  };

  const handleSearch = (query: string) => {
    setSearchQuery(query);
  };

  if (loading) {
    return (
      <div className="min-h-screen bg-black text-white">
        <Navbar onSearch={handleSearch} />
        <TVPageShell>
          <TVPageHeader title="Library" subtitle="Loading your collection…" className="mb-8" />
          <TVGridSkeleton count={18} />
        </TVPageShell>
      </div>
    );
  }

  return (
    <div className="min-h-screen bg-black text-white">
      <Navbar onSearch={handleSearch} />

      {/* Hero Section */}
      <HomeflixHero
        onPlay={handlePlay}
        onInfo={handleInfo}
        maxMovies={10}
        contentFilter="movies-hd"
        playCountPerSlide={1}
        sortMode="latest"
      />

      {!searchQuery.trim() && <LibraryMix title="Discover something new" style="landscape" genre={selectedGenre==="all"?undefined:selectedGenre}/>}
      {/* Widget System Integration - Full viewport width */}
      <BackendWidgetRenderer 
        page="browse" 
        className="py-8"
      />

      {/* Main Content with Responsive Layout */}
      <div className="relative bg-black min-h-screen">
        <div className="flex flex-col lg:flex-row h-full">
          {/* Mobile Genre Filter - Horizontal scroll on mobile */}
          <div className="lg:hidden px-4 py-4 border-b border-white/10">
            <div className="flex gap-2 overflow-x-auto pb-2 scrollbar-hide">
              <button
                onClick={() => setSelectedGenre("all")}
                className={`flex-shrink-0 px-4 py-2 rounded-full text-sm transition-all ${selectedGenre === "all"
                  ? "bg-white text-black font-semibold"
                  : "bg-black/50 text-gray-300 hover:bg-white/10 hover:text-white"
                  }`}
              >
                All ({totalCount})
              </button>
              {genreList.map((genre) => {
                const genreCount = genre.count;

                return (
                  <button
                    key={genre.key}
                    onClick={() => setSelectedGenre(genre.name)}
                    className={`flex-shrink-0 px-4 py-2 rounded-full text-sm transition-all ${selectedGenre === genre.name
                      ? "bg-white text-black font-semibold"
                      : "bg-black/50 text-gray-300 hover:bg-white/10 hover:text-white"
                      }`}
                  >
                    {genre.name} ({genreCount})
                  </button>
                );
              })}
            </div>
          </div>

          {/* Desktop Genre Sidebar - Hidden on mobile */}
          <div className="hidden lg:block w-80 flex-shrink-0 border-r border-white/10">
            <div className="sticky top-20 px-4 py-6">
              <div className="bg-black/40 backdrop-blur-md rounded-2xl border border-white/20 p-6">
                <div className="mb-6">
                  <h3 className="text-xl font-bold text-white">Genres</h3>
                </div>

                {/* All Genres Option */}
                <button
                  onClick={() => setSelectedGenre("all")}
                  className={`w-full text-left px-4 py-2 rounded-lg mb-2 transition-all text-sm ${selectedGenre === "all"
                    ? "bg-white text-black font-semibold"
                    : "text-gray-300 hover:bg-white/10 hover:text-white"
                    }`}
                >
                  <div className="flex items-center justify-between">
                    <span>All Genres</span>
                    <span className="text-xs opacity-70">{totalCount}</span>
                  </div>
                </button>

                {/* Genre List - All items visible without scrollbar */}
                <div className="space-y-1">
                  {genreList.map((genre) => {
                    const genreCount = genre.count;

                    return (
                      <button
                        key={genre.key}
                        onClick={() => setSelectedGenre(genre.name)}
                        className={`w-full text-left px-4 py-2 rounded-lg transition-all text-sm ${selectedGenre === genre.name
                          ? "bg-white text-black font-semibold"
                          : "text-gray-300 hover:bg-white/10 hover:text-white"
                          }`}
                      >
                        <div className="flex items-center justify-between">
                          <span>{genre.name}</span>
                          <span className="text-xs opacity-70">{genreCount}</span>
                        </div>
                      </button>
                    );
                  })}
                </div>
              </div>
            </div>
          </div>

          {/* Main Content Area */}
          <div className="flex-1 px-4 lg:px-6 py-4 lg:py-6 overflow-hidden">
            {/* Header */}
            <div className="mb-6">
              <h1 className="text-[34px] md:text-5xl font-bold tracking-[-0.03em] text-white mb-1.5">
                Library
              </h1>
              <p className="text-[15px] text-[var(--tv-text-secondary)]">
                Discover your next favorite from {totalCount} titles, in your library and to stream
              </p>
            </div>

            {/* Search Bar */}
            <div className="mb-4 lg:mb-6">
              <div className="relative">
                {searchLoading ? (
                  <div className="absolute left-4 top-1/2 transform -translate-y-1/2">
                    <RedLoader size="small" />
                  </div>
                ) : (
                  <Search className="absolute left-4 top-1/2 transform -translate-y-1/2 text-gray-400 w-5 h-5" />
                )}
                <input
                  type="text"
                  placeholder="Search your collection..."
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                  className="w-full bg-black/50 backdrop-blur-md text-white pl-12 pr-10 py-3 rounded-xl border border-white/20 focus:border-white/40 focus:outline-none placeholder-gray-400 transition-all text-sm lg:text-base"
                />
                {searchQuery && !searchLoading && (
                  <button
                    onClick={() => setSearchQuery("")}
                    className="absolute right-3 top-1/2 transform -translate-y-1/2 text-gray-400 hover:text-white transition-colors"
                  >
                    <X className="w-4 h-4" />
                  </button>
                )}
              </div>
            </div>
            {/* Controls */}
            <div className="flex flex-col sm:flex-row items-start sm:items-center gap-3 sm:gap-4 mb-4">
              {/* Movies or TV shows, from the library and the ISP catalog alike */}
              <div className="flex w-full sm:w-auto bg-black/50 backdrop-blur-md border border-white/20 rounded-lg overflow-hidden" role="group" aria-label="Type">
                {([['all', 'All'], ['movie', 'Movies'], ['tv', 'TV Shows']] as [Kind, string][]).map(([value, label]) => (
                  <button
                    key={value}
                    onClick={() => setKind(value)}
                    aria-pressed={kind === value}
                    className={`flex-1 sm:flex-none px-4 py-2 text-sm transition-all ${kind === value ? "bg-white text-black font-semibold" : "text-gray-300 hover:text-white"}`}
                  >
                    {label}
                  </button>
                ))}
              </div>

              {/* Sort Filter */}
              <div className="relative w-full sm:w-auto">
                <select
                  value={sortBy}
                  onChange={(e) => setSortBy(e.target.value)}
                  className="w-full sm:w-auto bg-black/50 backdrop-blur-md border border-white/20 text-white px-4 py-2 rounded-lg focus:outline-none focus:ring-2 focus:ring-white text-sm"
                >
                  <option value="recent">Recently Added</option>
                  <option value="popular">Most Popular</option>
                  <option value="rating">Highest Rated</option>
                  <option value="title">A-Z</option>
                </select>
              </div>

              {/* Year Filter */}
              <div className="relative w-full sm:w-auto">
                <select
                  value={selectedYear}
                  onChange={(e) => setSelectedYear(e.target.value)}
                  className="w-full sm:w-auto bg-black/50 backdrop-blur-md border border-white/20 text-white px-4 py-2 rounded-lg focus:outline-none focus:ring-2 focus:ring-white text-sm"
                >
                  <option value="all">All Years</option>
                  {YEARS.map(year => (
                    <option key={year} value={year}>{year}</option>
                  ))}
                </select>
              </div>

              {/* View Mode Toggle */}
              <div className="flex bg-black/50 backdrop-blur-md border border-white/20 rounded-lg overflow-hidden">
                <button
                  onClick={() => setViewMode("grid")}
                  className={`px-3 py-2 transition-all ${viewMode === "grid" ? "bg-white text-black font-semibold" : "text-gray-400 hover:text-white"
                    }`}
                >
                  <Grid className="w-4 h-4" />
                </button>
                <button
                  onClick={() => setViewMode("list")}
                  className={`px-3 py-2 transition-all ${viewMode === "list" ? "bg-white text-black font-semibold" : "text-gray-400 hover:text-white"
                    }`}
                >
                  <List className="w-4 h-4" />
                </button>
              </div>
            </div>

            {/* Results Count and Active Filters */}
            <div className="flex flex-wrap items-center gap-4 mb-4">
              <p className="text-gray-400 text-sm">
                Showing {merged.length}{ispMore && !settling ? '+' : ''} {merged.length === 1 ? 'title' : 'titles'}
                {kind !== 'all' && (kind === 'tv' ? ' (TV shows)' : ' (movies)')}
                {selectedGenre !== "all" && ` in ${selectedGenre}`}
                {selectedYear !== "all" && ` from ${selectedYear}`}
                {searchQuery && <> matching &quot;{searchQuery}&quot;</>}
              </p>

              {/* Active Filters */}
              {(selectedGenre !== "all" || selectedYear !== "all" || searchQuery) && (
                <div className="flex items-center gap-2">
                  {selectedGenre !== "all" && (
                    <span className="bg-white/10 text-white px-2.5 py-1 rounded-full text-xs flex items-center gap-1">
                      {selectedGenre}
                      <button
                        onClick={() => setSelectedGenre("all")}
                        className="hover:text-white transition-colors"
                      >
                        <X className="w-3 h-3" />
                      </button>
                    </span>
                  )}
                  {selectedYear !== "all" && (
                    <span className="bg-green-600/20 text-green-400 px-2 py-1 rounded-full text-xs flex items-center gap-1">
                      {selectedYear}
                      <button
                        onClick={() => setSelectedYear("all")}
                        className="hover:text-green-300 transition-colors"
                      >
                        <X className="w-3 h-3" />
                      </button>
                    </span>
                  )}
                  {searchQuery && (
                    <span className="bg-blue-600/20 text-blue-400 px-2 py-1 rounded-full text-xs flex items-center gap-1">
                      &quot;{searchQuery}&quot;
                      <button
                        onClick={() => setSearchQuery("")}
                        className="hover:text-blue-300 transition-colors"
                      >
                        <X className="w-3 h-3" />
                      </button>
                    </span>
                  )}
                </div>
              )}
            </div>

            {/* Recently Watched
            <div className="mb-6">
              <RecentlyWatched
                onPlay={handlePlay}
                onInfo={handleInfo}
              />
            </div> */}

            {/* Content Grid - Responsive grid */}
            <div className="pb-20">
              <div>
                {settling ? (
                  <TVGridSkeleton count={12} />
                ) : displayedMedia.length > 0 ? (
                  <div className={viewMode === "grid"
                    ? "grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 2xl:grid-cols-8 gap-x-5 gap-y-8"
                    : "space-y-3"
                  }>
                    {displayedMedia.map((media, index) => (
                      <div key={browseKey(media)} className="group">
                        <div>
                          <NetflixMediaCard
                            media={media}
                            onPlay={handlePlay}
                            onInfo={handleInfo}
                            priority={index < 15 ? 'high' : 'normal'}
                            showPreviewOnHover={false}
                            trailer={ispOf(media) ? {
                              trailer: ispOf(media)!.trailer,
                              tmdb: ispOf(media)!.trailer_match,
                              series: ispOf(media)!.episode != null,
                            } : undefined}
                          />
                        </div>
                      </div>
                    ))}

                    {/* Load More Button */}
                    {hasMore && (
                      <div className={viewMode === "grid" ? "col-span-full flex justify-center mt-4 lg:mt-6" : "flex justify-center mt-4 lg:mt-6"}>
                        <MagneticButton
                          onClick={handleLoadMore}
                          disabled={loadingMore}
                          className="tv-btn tv-btn-secondary"
                        >
                          {loadingMore ? <RedLoader size="small" /> : 'Load More'}
                        </MagneticButton>
                      </div>
                    )}
                  </div>
                ) : (
                  <div className="text-center py-12">
                    <FloatingElement>
                      <Film className="w-12 h-12 text-gray-600 mx-auto mb-3" />
                    </FloatingElement>
                    <h3 className="text-xl text-white mb-3">No content found</h3>
                    <p className="text-gray-400 mb-6 text-sm">
                      {searchQuery
                        ? `No results for "${searchQuery}". Try a different search term.`
                        : "Try adjusting your filters to see more content."
                      }
                    </p>
                    <MagneticButton
                      onClick={() => {
                        setSearchQuery("");
                        setSelectedGenre("all");
                        setSelectedYear("all");
                      }}
                      className="tv-btn tv-btn-primary"
                    >
                      Clear Filters
                    </MagneticButton>
                  </div>
                )}
              </div>
            </div>
          </div>
        </div>
      </div>
      {/* Video Player Modal */}
      {selectedMedia && (
        <VideoPlayer
          media={selectedMedia}
          isOpen={isPlayerOpen}
          onClose={() => setIsPlayerOpen(false)}
          startTime={0}
          onPlayNext={(nextMedia) => {
            console.log('Playing next episode:', nextMedia.title);
            setSelectedMedia(nextMedia);
            // Keep player open and switch to next episode
          }}
        />
      )}
    </div>

  );
}
