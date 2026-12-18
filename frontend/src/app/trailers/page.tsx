"use client";

import Link from "next/link";
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { motion, AnimatePresence } from "framer-motion";
import {
  Play,
  Volume2,
  VolumeX,
  Star,
  ChevronLeft,
  ChevronRight,
  X,
  RotateCcw,
  Film,
  CalendarClock,
  CheckCircle2,
  Pause,
} from "lucide-react";
import Navbar from "@/components/Navbar";
import { getApiUrl } from "@/lib/api";
import { loadYouTubeAPI, YT_STATE, extractYouTubeKey, muteAllTrailers } from "@/lib/youtube";
import { onFirstGesture, rememberSound, startWithSound } from "@/lib/trailerSound";
import { useRouter } from "next/navigation";

const TMDB_GENRES: Record<number, string> = {
  28: "Action", 12: "Adventure", 16: "Animation", 35: "Comedy", 80: "Crime",
  99: "Documentary", 18: "Drama", 10751: "Family", 14: "Fantasy", 36: "History",
  27: "Horror", 10402: "Music", 9648: "Mystery", 10749: "Romance", 878: "Sci-Fi",
  10770: "TV Movie", 53: "Thriller", 10752: "War", 37: "Western",
};

type CategoryKey = "upcoming" | "now-playing" | "popular";

const CATEGORIES: { key: CategoryKey; label: string; endpoint: string }[] = [
  { key: "upcoming", label: "Coming Soon", endpoint: "/api/tmdb/movie/upcoming" },
  { key: "now-playing", label: "In Theaters", endpoint: "/api/tmdb/movie/now-playing" },
  { key: "popular", label: "Popular", endpoint: "/api/tmdb/movie/popular" },
];

// Titles per category that get their videos and logos looked up.
const ITEMS_PER_CATEGORY = 20;
// Lookups run a few at a time, in order, so the first trailer plays quickly.
const LOOKUP_CONCURRENCY = 4;
// Skip studio cards and black frames at the top of the background trailer.
const HERO_START_SECONDS = 4;
// Move on just before the end so YouTube's end screen never shows.
const END_MARGIN_SECONDS = 1.5;
// Fade between titles; the next trailer loads once the old one has faded.
const FADE_MS = 450;

interface TrailerVideo {
  key: string;
  name: string;
  type: string;
  official: boolean;
}

/** Where the same title opens in HomeFlix (server "homeflix" matches). */
interface TitleMatch {
  href: string;
  title?: string;
  provider?: string;
}

interface TrailerMovie {
  id: number;
  title: string;
  overview: string;
  backdrop_path: string;
  poster_path: string;
  release_date: string;
  vote_average: number;
  genre_ids: number[];
  videos: TrailerVideo[];
  logoUrl?: string;
  local?: TitleMatch;
  isp?: TitleMatch;
}

const VIDEO_TYPE_RANK: Record<string, number> = { Trailer: 0, Teaser: 1, Clip: 2, Featurette: 3 };

function rankVideos(raw: any[]): TrailerVideo[] {
  const seen = new Set<string>();
  return raw
    .filter((v) => v && v.site === "YouTube" && v.type in VIDEO_TYPE_RANK)
    .map((v) => ({
      key: extractYouTubeKey(v.key) || "",
      name: v.name || v.type,
      type: v.type,
      official: !!v.official,
    }))
    .filter((v) => v.key && !seen.has(v.key) && seen.add(v.key))
    .sort(
      (a, b) =>
        VIDEO_TYPE_RANK[a.type] - VIDEO_TYPE_RANK[b.type] ||
        Number(b.official) - Number(a.official)
    );
}

const tmdbImage = (path?: string, size = "original") => {
  if (!path) return "";
  if (path.startsWith("http")) return path;
  return `https://image.tmdb.org/t/p/${size}${path}`;
};

const releaseYear = (date?: string) => (date ? new Date(date).getFullYear() : null);

const isUpcoming = (date?: string) => !!date && new Date(date).getTime() > Date.now();

const formatRelease = (date: string) =>
  new Date(date).toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" });

const href = (m: any): TitleMatch | undefined =>
  m && typeof m.href === "string" && m.href.startsWith("/") ? { href: m.href, title: m.title, provider: m.provider } : undefined;

// Library movies by TMDB id, for servers that don't send "homeflix" matches.
let libraryByTmdb: Promise<Map<number, number>> | null = null;
function libraryIndex() {
  if (!libraryByTmdb) {
    // Shared by every category, so no single request's abort cancels it.
    libraryByTmdb = fetch(`${getApiUrl()}/api/media/movies`)
      .then((r) => (r.ok ? r.json() : []))
      .then((list: any[]) => {
        const map = new Map<number, number>();
        for (const m of Array.isArray(list) ? list : []) {
          const tmdb = Number(m?.tmdb_id) || 0;
          if (tmdb > 0 && m.id && m.type !== "episode") map.set(tmdb, m.id);
        }
        return map;
      })
      .catch(() => {
        libraryByTmdb = null;
        return new Map<number, number>();
      });
  }
  return libraryByTmdb;
}

async function enrich(movie: any, signal: AbortSignal): Promise<TrailerMovie> {
  const apiUrl = getApiUrl();
  const [detail, logoUrl] = await Promise.all([
    fetch(`${apiUrl}/api/tmdb-movie/${movie.id}?type=movie`, { signal })
      .then((r) => (r.ok ? r.json() : null))
      .catch(() => null),
    fetch(`${apiUrl}/api/tmdb/movie/${movie.id}/images`, { signal })
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        const logos: any[] = d?.logos || [];
        const best = logos.find((l) => l.iso_639_1 === "en") || logos[0];
        return best?.file_path ? tmdbImage(best.file_path, "w500") : undefined;
      })
      .catch(() => undefined),
  ]);
  const videos = rankVideos(detail?.data?.videos?.results || detail?.videos?.results || []);
  let local = href(detail?.homeflix?.local);
  const isp = href(detail?.homeflix?.isp);
  if (!detail?.homeflix) {
    const id = (await libraryIndex()).get(movie.id);
    if (id) local = { href: `/movie/${id}` };
  }
  return {
    id: movie.id,
    title: movie.title || movie.name || "Untitled",
    overview: movie.overview || "",
    backdrop_path: movie.backdrop_path || "",
    poster_path: movie.poster_path || "",
    release_date: movie.release_date || "",
    vote_average: Number(movie.vote_average) || 0,
    genre_ids: movie.genre_ids || [],
    videos,
    logoUrl,
    local,
    isp,
  };
}

/**
 * Loads a category and reports titles as they're ready, in TMDB's order, so
 * the page can start the first trailer while the rest are still loading.
 */
async function loadCategory(
  category: CategoryKey,
  signal: AbortSignal,
  onReady: (list: TrailerMovie[]) => void
): Promise<TrailerMovie[]> {
  const cat = CATEGORIES.find((c) => c.key === category)!;
  const res = await fetch(`${getApiUrl()}${cat.endpoint}?page=1`, { signal });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  const data = await res.json();
  const results: any[] = (data.results || []).filter((m: any) => m && m.id).slice(0, ITEMS_PER_CATEGORY);

  const done: (TrailerMovie | null | undefined)[] = new Array(results.length).fill(undefined);
  let published = 0;
  const publish = () => {
    let n = 0;
    while (n < done.length && done[n] !== undefined) n++;
    if (n === published) return;
    published = n;
    onReady(done.slice(0, n).filter((m): m is TrailerMovie => !!m && m.videos.length > 0));
  };

  let next = 0;
  const worker = async () => {
    while (next < results.length && !signal.aborted) {
      const i = next++;
      try {
        done[i] = await enrich(results[i], signal);
      } catch {
        done[i] = null;
      }
      publish();
    }
  };
  await Promise.all(Array.from({ length: LOOKUP_CONCURRENCY }, worker));
  if (signal.aborted) throw new DOMException("aborted", "AbortError");
  return done.filter((m): m is TrailerMovie => !!m && m.videos.length > 0);
}

export default function TrailersPage() {
  const router = useRouter();

  const [category, setCategory] = useState<CategoryKey>("upcoming");
  const [items, setItems] = useState<TrailerMovie[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [reloadToken, setReloadToken] = useState(0);
  const cacheRef = useRef<Partial<Record<CategoryKey, TrailerMovie[]>>>({});

  const [activeIndex, setActiveIndex] = useState(0);
  const [videoIndex, setVideoIndex] = useState(0); // which of the title's videos the background plays
  // Starts muted for the server render; the effect below turns sound on.
  const [isMuted, setIsMuted] = useState(true);
  const gestureRef = useRef<(() => void) | null>(null);
  // Muted because the browser refused sound: the next click or key turns it on.
  const soundOnGesture = useCallback(() => {
    gestureRef.current?.();
    gestureRef.current = onFirstGesture(() => setIsMuted(false));
  }, []);
  useEffect(() => {
    if (startWithSound()) setIsMuted(false);
    else soundOnGesture();
    return () => gestureRef.current?.();
  }, [soundOnGesture]);
  const toggleSound = useCallback(() => setIsMuted((m) => {
    rememberSound(m);
    if (!m) gestureRef.current?.();
    return !m;
  }), []);
  const [paused, setPaused] = useState(false); // the viewer paused the background
  const [revealed, setRevealed] = useState(false); // trailer frames are on screen
  const [modal, setModal] = useState<{ movie: TrailerMovie; videoKey: string } | null>(null);

  const rootRef = useRef<HTMLDivElement>(null);
  const heroRef = useRef<HTMLElement>(null);
  const heroHostRef = useRef<HTMLDivElement>(null);
  const sizerRef = useRef<HTMLDivElement>(null);
  const railRef = useRef<HTMLDivElement>(null);
  const playerRef = useRef<any>(null);
  const playerReadyRef = useRef(false);
  const autoplayRef = useRef(true);
  const inViewRef = useRef(true);
  const switchTimer = useRef<number | undefined>(undefined);
  const advancedRef = useRef(""); // video key we've already moved on from
  const loadedKeyRef = useRef(""); // video key last sent to the player
  const lastTimeRef = useRef(0);

  const activeMovie: TrailerMovie | undefined = items[activeIndex];
  const activeVideo = activeMovie?.videos[videoIndex];
  const nextMovie: TrailerMovie | undefined = items.length > 1 ? items[(activeIndex + 1) % items.length] : undefined;

  // Refs mirror the latest values for the YouTube callbacks, bound once.
  const stateRef = useRef({ items, activeIndex, videoIndex, isMuted, paused, modalOpen: false });
  stateRef.current = { items, activeIndex, videoIndex, isMuted, paused, modalOpen: !!modal };

  const shouldPlay = () =>
    autoplayRef.current && inViewRef.current && !stateRef.current.paused && !stateRef.current.modalOpen && !document.hidden;

  // ---------- data ----------
  useEffect(() => {
    const cached = cacheRef.current[category];
    setActiveIndex(0);
    setVideoIndex(0);
    if (cached) {
      setItems(cached);
      setLoading(false);
      setLoadError(null);
      return;
    }
    const ctrl = new AbortController();
    setItems([]);
    setLoading(true);
    setLoadError(null);
    loadCategory(category, ctrl.signal, (list) => {
      if (ctrl.signal.aborted) return;
      setItems(list);
      if (list.length) setLoading(false);
    })
      .then((list) => {
        cacheRef.current[category] = list;
        setItems(list);
      })
      .catch((err) => {
        if (ctrl.signal.aborted) return;
        console.error("Failed to load trailers:", err);
        setItems([]);
        setLoadError("Couldn't load trailers. Check that your TMDB API key is configured.");
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false);
      });
    return () => ctrl.abort();
  }, [category, reloadToken]);

  // ---------- navigation ----------
  const goTo = useCallback((index: number) => {
    const len = stateRef.current.items.length;
    if (!len) return;
    setActiveIndex(((index % len) + len) % len);
    setVideoIndex(0);
  }, []);

  const next = useCallback(() => goTo(stateRef.current.activeIndex + 1), [goTo]);
  const prev = useCallback(() => goTo(stateRef.current.activeIndex - 1), [goTo]);

  // ---------- background player (created once, reused for every trailer) ----------
  const loadHeroVideo = useCallback((key: string) => {
    const player = playerRef.current;
    if (!player || !playerReadyRef.current) return;
    const opts = { videoId: key, startSeconds: HERO_START_SECONDS };
    loadedKeyRef.current = key;
    lastTimeRef.current = 0;
    if (shouldPlay()) player.loadVideoById(opts);
    else player.cueVideoById(opts);
  }, []);

  useEffect(() => {
    autoplayRef.current = !window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    let cancelled = false;

    loadYouTubeAPI()
      .then((YT) => {
        if (cancelled || !sizerRef.current) return;
        // The API replaces its target node with an iframe, so give it a node
        // React doesn't own.
        const target = document.createElement("div");
        sizerRef.current.appendChild(target);
        playerRef.current = new YT.Player(target, {
          width: "100%",
          height: "100%",
          playerVars: {
            autoplay: 0,
            mute: 1,
            controls: 0,
            disablekb: 1,
            fs: 0,
            iv_load_policy: 3,
            modestbranding: 1,
            playsinline: 1,
            rel: 0,
            enablejsapi: 1,
            origin: window.location.origin,
          },
          events: {
            onReady: () => {
              playerReadyRef.current = true;
              const { items, activeIndex, videoIndex, isMuted } = stateRef.current;
              const key = items[activeIndex]?.videos[videoIndex]?.key;
              if (isMuted) playerRef.current.mute();
              else playerRef.current.unMute();
              if (key) loadHeroVideo(key);
            },
            onStateChange: (e: any) => {
              if (e.data === YT_STATE.ENDED) {
                setRevealed(false);
                if (stateRef.current.items.length > 1) next();
                else playerRef.current?.seekTo(HERO_START_SECONDS, true);
              }
            },
            onAutoplayBlocked: () => {
              // Browsers allow muted autoplay; fall back to that, with sound
              // at the first click or key press.
              setIsMuted(true);
              soundOnGesture();
              try {
                playerRef.current?.mute();
                playerRef.current?.playVideo();
              } catch {
                /* player gone */
              }
            },
            onError: () => {
              // 101/150: embedding disabled; 100: removed. Try the title's
              // next video, then move on to the next title.
              setRevealed(false);
              const { items, activeIndex, videoIndex } = stateRef.current;
              const movie = items[activeIndex];
              if (movie && videoIndex + 1 < movie.videos.length) setVideoIndex(videoIndex + 1);
              else if (items.length > 1) next();
            },
          },
        });
      })
      .catch((err) => console.warn("YouTube player unavailable:", err));

    return () => {
      cancelled = true;
      playerReadyRef.current = false;
      window.clearTimeout(switchTimer.current);
      try {
        playerRef.current?.destroy();
      } catch {
        /* already gone */
      }
      playerRef.current = null;
    };
  }, [loadHeroVideo, next, soundOnGesture]);

  // Switch trailers in place: fade the old one out over the backdrop, then
  // load the next, which fades in once its frames are actually playing.
  useEffect(() => {
    setRevealed(false);
    rootRef.current?.style.setProperty("--trailer-progress", "0");
    window.clearTimeout(switchTimer.current);
    const key = activeVideo?.key;
    loadedKeyRef.current = ""; // nothing to reveal until the new trailer loads
    switchTimer.current = window.setTimeout(() => {
      if (key) loadHeroVideo(key);
      else playerRef.current?.stopVideo?.();
    }, FADE_MS);
    return () => window.clearTimeout(switchTimer.current);
  }, [activeVideo?.key, loadHeroVideo]);

  useEffect(() => {
    const player = playerRef.current;
    if (!player || !playerReadyRef.current) return;
    if (isMuted) player.mute();
    else player.unMute();
  }, [isMuted]);

  // One place decides whether the background plays: pop-up open, tab hidden,
  // hero scrolled away or the viewer's pause all stop it.
  const syncPlayback = useCallback(() => {
    const player = playerRef.current;
    if (!player || !playerReadyRef.current) return;
    try {
      if (shouldPlay()) player.playVideo();
      else player.pauseVideo();
    } catch {
      /* player not ready */
    }
  }, []);

  useEffect(syncPlayback, [modal, paused, syncPlayback]);

  useEffect(() => {
    document.addEventListener("visibilitychange", syncPlayback);
    const hero = heroRef.current;
    const io = hero
      ? new IntersectionObserver(
          ([entry]) => {
            inViewRef.current = entry.intersectionRatio >= 0.3;
            syncPlayback();
          },
          { threshold: [0, 0.3] }
        )
      : null;
    if (hero && io) io.observe(hero);
    return () => {
      document.removeEventListener("visibilitychange", syncPlayback);
      io?.disconnect();
    };
  }, [syncPlayback]);

  // 4Hz: progress (a CSS variable, so no re-render), reveal once frames past
  // the start are playing, and move on before YouTube's end screen.
  useEffect(() => {
    const id = setInterval(() => {
      const player = playerRef.current;
      if (!player || !playerReadyRef.current || typeof player.getDuration !== "function") return;
      const state = player.getPlayerState?.();
      const duration = player.getDuration() || 0;
      const current = player.getCurrentTime() || 0;
      const ratio = duration > 0 ? Math.min(1, Math.max(0, current / duration)) : 0;
      const key = player.getVideoData?.()?.video_id || "";
      if (key && key === loadedKeyRef.current) rootRef.current?.style.setProperty("--trailer-progress", ratio.toFixed(4));
      // Reveal only the trailer we asked for (not the old one still fading
      // out), once its time is moving, so YouTube's spinner never shows.
      const moving = current > lastTimeRef.current + 0.05;
      lastTimeRef.current = current;
      if (state === YT_STATE.PLAYING && moving && key && key === loadedKeyRef.current) setRevealed(true);
      if (
        state === YT_STATE.PLAYING &&
        duration > 10 &&
        duration - current < END_MARGIN_SECONDS &&
        advancedRef.current !== key &&
        stateRef.current.items.length > 1
      ) {
        advancedRef.current = key;
        setRevealed(false);
        next();
      }
    }, 250);
    return () => clearInterval(id);
  }, [next]);

  // Size the iframe to cover the hero at any shape. On a phone the hero is
  // tall, so the trailer is zoomed and cropped to fill it (the portrait look
  // of the title pages). A little overscan crops YouTube's own chrome.
  useEffect(() => {
    const host = heroHostRef.current;
    const sizer = sizerRef.current;
    if (!host || !sizer) return;
    const resize = () => {
      const { width: w, height: h } = host.getBoundingClientRect();
      const overscan = 1.2;
      let vw = w, vh = (w * 9) / 16;
      if (vh < h) {
        vh = h;
        vw = (h * 16) / 9;
      }
      sizer.style.width = `${vw * overscan}px`;
      sizer.style.height = `${vh * overscan}px`;
    };
    resize();
    const ro = new ResizeObserver(resize);
    ro.observe(host);
    return () => ro.disconnect();
  }, []);

  // Warm the next backdrop so the crossfade never shows an empty frame.
  useEffect(() => {
    const path = nextMovie?.backdrop_path || nextMovie?.poster_path;
    if (path) new Image().src = tmdbImage(path, "original");
  }, [nextMovie]);

  // Keep the active card visible in the rail without scrolling the page.
  useEffect(() => {
    const rail = railRef.current;
    const card = rail?.querySelector<HTMLElement>(`[data-index="${activeIndex}"]`);
    if (!rail || !card) return;
    const left = card.offsetLeft - rail.offsetLeft;
    if (left < rail.scrollLeft || left + card.offsetWidth > rail.scrollLeft + rail.clientWidth) {
      rail.scrollTo({ left: Math.max(0, left - 24), behavior: "smooth" });
    }
  }, [activeIndex]);

  // ---------- full player ----------
  const openPlayer = (movie: TrailerMovie, videoKey?: string) => {
    const key = videoKey || movie.videos[0]?.key;
    if (key) {
      muteAllTrailers(); // the background goes quiet while the pop-up plays
      setModal({ movie, videoKey: key });
    }
  };

  useEffect(() => {
    if (!modal) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setModal(null);
    };
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    window.addEventListener("keydown", onKey);
    return () => {
      document.body.style.overflow = prevOverflow;
      window.removeEventListener("keydown", onKey);
    };
  }, [modal]);

  // Arrow keys change title, M mutes, K or Space pauses (not while typing).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (stateRef.current.modalOpen || e.metaKey || e.ctrlKey || e.altKey) return;
      const el = e.target as HTMLElement | null;
      if (el && (el.isContentEditable || /^(input|textarea|select|button)$/i.test(el.tagName))) return;
      if (e.key === "ArrowRight") next();
      else if (e.key === "ArrowLeft") prev();
      else if (e.key === "m" || e.key === "M") toggleSound();
      else if (e.key === "k" || e.key === "K" || e.key === " ") {
        e.preventDefault();
        setPaused((p) => !p);
      } else return;
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [next, prev, toggleSound]);

  const genres = useMemo(
    () => (activeMovie?.genre_ids || []).map((id) => TMDB_GENRES[id]).filter(Boolean).slice(0, 3),
    [activeMovie]
  );

  const scrollRail = (dir: 1 | -1) => {
    const rail = railRef.current;
    if (rail) rail.scrollBy({ left: dir * rail.clientWidth * 0.8, behavior: "smooth" });
  };

  const showEmpty = !loading && items.length === 0;
  const roundButton =
    "flex h-11 w-11 items-center justify-center rounded-full border border-white/30 bg-black/35 text-white backdrop-blur-md transition hover:border-white hover:bg-white/15";

  return (
    <div
      ref={rootRef}
      className="min-h-screen overflow-x-hidden bg-[#0b0b0d] text-white"
      style={{ ["--trailer-progress" as any]: 0 }}
    >
      <Navbar />

      {/* ---------- HERO: the trailer fills the screen ---------- */}
      <section ref={heroRef} className="relative h-[100svh] min-h-[560px] w-full overflow-hidden">
        {/* Backdrop, crossfading between titles, under the trailer */}
        <AnimatePresence initial={false}>
          {activeMovie && (activeMovie.backdrop_path || activeMovie.poster_path) && (
            <motion.img
              key={activeMovie.id}
              src={tmdbImage(activeMovie.backdrop_path || activeMovie.poster_path, "original")}
              alt=""
              initial={{ opacity: 0, scale: 1.04 }}
              animate={{ opacity: 1, scale: 1 }}
              exit={{ opacity: 0 }}
              transition={{ duration: 0.9, ease: "easeOut" }}
              className="absolute inset-0 h-full w-full object-cover"
            />
          )}
        </AnimatePresence>

        {/* One YouTube player for the whole page */}
        <div
          ref={heroHostRef}
          className={`pointer-events-none absolute inset-0 overflow-hidden transition-opacity ease-in-out ${
            revealed ? "opacity-100 duration-1000" : "opacity-0 duration-500"
          }`}
          style={{ transitionDuration: revealed ? undefined : `${FADE_MS}ms` }}
          aria-hidden="true"
        >
          <div
            ref={sizerRef}
            className="absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 [&>iframe]:h-full [&>iframe]:w-full"
          />
        </div>

        {/* Scrims: readable text on the left and bottom, a soft vignette */}
        <div className="pointer-events-none absolute inset-0 bg-gradient-to-r from-[#0b0b0d]/90 via-[#0b0b0d]/35 to-transparent max-md:from-[#0b0b0d]/40" />
        <div className="pointer-events-none absolute inset-x-0 bottom-0 h-3/4 bg-gradient-to-t from-[#0b0b0d] via-[#0b0b0d]/55 to-transparent md:h-2/3" />
        <div className="pointer-events-none absolute inset-x-0 top-0 h-40 bg-gradient-to-b from-black/75 to-transparent" />
        <div className="pointer-events-none absolute inset-0 shadow-[inset_0_0_180px_rgba(0,0,0,0.55)]" />

        {/* Category tabs, under the navbar */}
        <div className="absolute inset-x-0 top-20 z-20 mx-auto max-w-[1600px] px-4 md:top-24 md:px-8 lg:px-12">
          <div
            role="tablist"
            aria-label="Trailer categories"
            className="inline-flex gap-1 rounded-full border border-white/15 bg-black/35 p-1 backdrop-blur-xl"
          >
            {CATEGORIES.map((c) => (
              <button
                key={c.key}
                role="tab"
                aria-selected={category === c.key}
                onClick={() => setCategory(c.key)}
                className={`rounded-full px-4 py-1.5 text-sm font-semibold transition ${
                  category === c.key ? "bg-white text-black" : "text-white/80 hover:bg-white/10 hover:text-white"
                }`}
              >
                {c.label}
              </button>
            ))}
          </div>
        </div>

        {/* Title, details and actions */}
        <div className="relative z-10 mx-auto flex h-full max-w-[1600px] flex-col justify-end px-4 pb-44 md:px-8 md:pb-56 lg:px-12">
          {loading && !activeMovie ? (
            <div className="max-w-2xl animate-pulse space-y-4">
              <div className="h-14 w-3/4 rounded-lg bg-white/10 md:h-20" />
              <div className="h-4 w-1/3 rounded bg-white/10" />
              <div className="h-4 w-full rounded bg-white/10" />
              <div className="h-4 w-5/6 rounded bg-white/10" />
              <div className="flex gap-3 pt-3">
                <div className="h-12 w-40 rounded-md bg-white/15" />
                <div className="h-12 w-36 rounded-md bg-white/10" />
              </div>
            </div>
          ) : showEmpty ? (
            <div className="max-w-xl">
              <Film className="mb-4 h-10 w-10 text-white/40" />
              <h1 className="text-3xl font-bold md:text-4xl">No trailers to show</h1>
              <p className="mt-3 text-white/70">
                {loadError || "None of these titles have a YouTube trailer yet. Try another category."}
              </p>
              <button
                onClick={() => {
                  delete cacheRef.current[category];
                  setReloadToken((t) => t + 1);
                }}
                className="mt-6 inline-flex items-center gap-2 rounded-md bg-white px-5 py-2.5 text-sm font-bold text-black hover:bg-white/90"
              >
                <RotateCcw className="h-4 w-4" /> Retry
              </button>
            </div>
          ) : (
            activeMovie && (
              <div className="flex flex-col gap-6 md:flex-row md:items-end md:justify-between">
                <AnimatePresence mode="wait">
                  <motion.div
                    key={activeMovie.id}
                    initial={{ opacity: 0, y: 18 }}
                    animate={{ opacity: 1, y: 0 }}
                    exit={{ opacity: 0, y: -8 }}
                    transition={{ duration: 0.4, ease: "easeOut" }}
                    className="max-w-2xl"
                  >
                    <Link
                      href={`/tmdb-movie/${activeMovie.id}?type=movie`}
                      title={`More about ${activeMovie.title}`}
                      className="block w-fit rounded-md transition hover:opacity-90 focus:outline-none focus-visible:ring-2 focus-visible:ring-white"
                    >
                      {activeMovie.logoUrl ? (
                        <img
                          src={activeMovie.logoUrl}
                          alt={activeMovie.title}
                          className="mb-5 max-h-20 w-auto max-w-[78%] object-contain object-left drop-shadow-[0_4px_24px_rgba(0,0,0,0.6)] md:max-h-36"
                        />
                      ) : (
                        <h1 className="mb-4 text-4xl font-black leading-[1.05] tracking-tight drop-shadow-lg md:text-6xl">
                          {activeMovie.title}
                        </h1>
                      )}
                    </Link>

                    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 text-sm text-white/85">
                      {isUpcoming(activeMovie.release_date) ? (
                        <span className="inline-flex items-center gap-1.5 rounded bg-red-600 px-2 py-0.5 text-xs font-bold uppercase tracking-wide text-white">
                          <CalendarClock className="h-3.5 w-3.5" />
                          {formatRelease(activeMovie.release_date)}
                        </span>
                      ) : (
                        releaseYear(activeMovie.release_date) && (
                          <span className="font-semibold">{releaseYear(activeMovie.release_date)}</span>
                        )
                      )}
                      {activeMovie.vote_average > 0 && (
                        <span className="inline-flex items-center gap-1 font-semibold text-yellow-400">
                          <Star className="h-3.5 w-3.5 fill-yellow-400" />
                          {activeMovie.vote_average.toFixed(1)}
                        </span>
                      )}
                      {genres.length > 0 && <span className="text-white/65">{genres.join(" · ")}</span>}
                      {activeVideo && (
                        <span className="rounded border border-white/30 px-1.5 py-px text-[11px] font-semibold uppercase tracking-wider text-white/75">
                          {activeVideo.type}
                        </span>
                      )}
                    </div>

                    {activeMovie.overview && (
                      <p className="mt-4 line-clamp-2 max-w-xl text-[15px] leading-relaxed text-white/85 md:line-clamp-3 md:text-lg">
                        {activeMovie.overview}
                      </p>
                    )}

                    {(activeMovie.local || activeMovie.isp) && (
                    <div className="mt-6 flex flex-wrap items-center gap-3">
                      {activeMovie.local && (
                        <button
                          onClick={() => router.push(activeMovie.local!.href)}
                          title="Open this title in your HomeFlix library"
                          className="inline-flex items-center gap-2 rounded-md bg-white/20 px-5 py-3 text-base font-semibold text-white backdrop-blur-md transition hover:bg-white/30"
                        >
                          <CheckCircle2 className="h-5 w-5" />
                          In Library
                        </button>
                      )}
                      {activeMovie.isp && (
                        <button
                          onClick={() => router.push(activeMovie.isp!.href)}
                          title={`Watch this title${activeMovie.isp.provider ? ` on ${activeMovie.isp.provider}` : " from the ISP library"}`}
                          className="inline-flex items-center gap-2 rounded-md bg-sky-600/90 px-5 py-3 text-base font-semibold text-white backdrop-blur-md transition hover:bg-sky-600"
                        >
                          <Play className="h-5 w-5 fill-white" />
                          {activeMovie.isp.provider ? `On ${activeMovie.isp.provider}` : "On ISP"}
                        </button>
                      )}
                    </div>
                    )}
                  </motion.div>
                </AnimatePresence>

                {/* Background controls and what plays next */}
                <div className="flex flex-col items-start gap-3 md:items-end md:pb-1">
                  <div className="flex items-center gap-2">
                    <button
                      onClick={() => setPaused((p) => !p)}
                      aria-label={paused ? "Play background trailer" : "Pause background trailer"}
                      className={roundButton}
                    >
                      {paused ? <Play className="ml-0.5 h-5 w-5" /> : <Pause className="h-5 w-5" />}
                    </button>
                    <button
                      data-hfx-sound=""
                      onClick={toggleSound}
                      aria-label={isMuted ? "Unmute background trailer" : "Mute background trailer"}
                      className={roundButton}
                    >
                      {isMuted ? <VolumeX className="h-5 w-5" /> : <Volume2 className="h-5 w-5" />}
                    </button>
                    {items.length > 1 && (
                      <>
                        <button onClick={prev} aria-label="Previous trailer" className={roundButton}>
                          <ChevronLeft className="h-5 w-5" />
                        </button>
                        <span className="min-w-[3.5rem] text-center text-sm tabular-nums text-white/75">
                          {activeIndex + 1} / {items.length}
                        </span>
                        <button onClick={next} aria-label="Next trailer" className={roundButton}>
                          <ChevronRight className="h-5 w-5" />
                        </button>
                      </>
                    )}
                  </div>
                  {nextMovie && (
                    <button
                      onClick={next}
                      className="hidden items-center gap-3 rounded-lg border border-white/15 bg-black/35 p-1.5 pr-3 text-left backdrop-blur-xl transition hover:bg-white/10 md:flex"
                    >
                      <span className="relative block h-12 w-20 shrink-0 overflow-hidden rounded-md bg-white/10">
                        {(nextMovie.backdrop_path || nextMovie.poster_path) && (
                          <img
                            src={tmdbImage(nextMovie.backdrop_path || nextMovie.poster_path, "w300")}
                            alt=""
                            className="h-full w-full object-cover"
                          />
                        )}
                      </span>
                      <span className="min-w-0">
                        <span className="block text-[11px] font-semibold uppercase tracking-wider text-white/55">Up next</span>
                        <span className="block max-w-[14rem] truncate text-sm font-semibold">{nextMovie.title}</span>
                      </span>
                    </button>
                  )}
                </div>
              </div>
            )
          )}
        </div>

        {/* Progress of the background trailer */}
        <div className="absolute inset-x-0 bottom-0 z-10 h-[3px] bg-white/10">
          <div
            className="h-full origin-left bg-red-600 transition-transform duration-300 ease-linear"
            style={{ transform: "scaleX(var(--trailer-progress))" }}
          />
        </div>
      </section>

      {/* ---------- RAIL, rising over the bottom of the hero ---------- */}
      {items.length > 0 && (
        <section className="relative z-20 mx-auto -mt-40 max-w-[1600px] pb-20 md:-mt-48">
          <div className="mb-3 flex items-end justify-between px-4 md:px-8 lg:px-12">
            <h2 className="text-lg font-bold md:text-xl">
              {CATEGORIES.find((c) => c.key === category)?.label} Trailers
              {loading && <span className="ml-2 text-sm font-normal text-white/50">loading more…</span>}
            </h2>
            <div className="hidden gap-2 md:flex">
              <button
                onClick={() => scrollRail(-1)}
                aria-label="Scroll left"
                className="rounded-full bg-white/10 p-2 backdrop-blur-md transition hover:bg-white/20"
              >
                <ChevronLeft className="h-5 w-5" />
              </button>
              <button
                onClick={() => scrollRail(1)}
                aria-label="Scroll right"
                className="rounded-full bg-white/10 p-2 backdrop-blur-md transition hover:bg-white/20"
              >
                <ChevronRight className="h-5 w-5" />
              </button>
            </div>
          </div>

          <div
            ref={railRef}
            className="scrollbar-hide flex snap-x snap-mandatory gap-3 overflow-x-auto scroll-px-4 px-4 pb-4 pt-2 md:gap-4 md:scroll-px-8 md:px-8 lg:scroll-px-12 lg:px-12"
          >
            {items.map((movie, index) => {
              const active = index === activeIndex;
              return (
                <div
                  key={movie.id}
                  data-index={index}
                  className={`group relative w-[220px] shrink-0 snap-start overflow-hidden rounded-xl bg-white/5 transition duration-300 md:w-[300px] ${
                    active
                      ? "ring-2 ring-white shadow-[0_18px_50px_rgba(0,0,0,0.6)]"
                      : "ring-1 ring-white/10 hover:-translate-y-1 hover:ring-white/40"
                  }`}
                >
                  <button
                    onClick={() => goTo(index)}
                    aria-label={`Preview ${movie.title}`}
                    aria-current={active}
                    className="block w-full text-left"
                  >
                    <div className="relative aspect-video overflow-hidden">
                      {movie.backdrop_path || movie.poster_path ? (
                        <img
                          src={tmdbImage(movie.backdrop_path || movie.poster_path, "w780")}
                          alt=""
                          loading="lazy"
                          className="h-full w-full object-cover transition duration-500 group-hover:scale-105"
                        />
                      ) : (
                        <div className="flex h-full w-full items-center justify-center bg-white/5">
                          <Film className="h-8 w-8 text-white/30" />
                        </div>
                      )}
                      <div className="absolute inset-0 bg-gradient-to-t from-black/85 via-black/10 to-transparent" />
                      {movie.logoUrl ? (
                        <img
                          src={movie.logoUrl}
                          alt={movie.title}
                          loading="lazy"
                          className="absolute bottom-3 left-3 max-h-9 max-w-[65%] object-contain object-left drop-shadow"
                        />
                      ) : (
                        <span className="absolute bottom-3 left-3 right-14 line-clamp-2 text-sm font-bold drop-shadow md:text-base">
                          {movie.title}
                        </span>
                      )}
                      {active ? (
                        <span className="absolute left-3 top-3 rounded bg-red-600 px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-wider">
                          Now playing
                        </span>
                      ) : movie.local ? (
                        <span className="absolute left-3 top-3 rounded bg-white px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-wider text-black">
                          In Library
                        </span>
                      ) : movie.isp ? (
                        <span className="absolute left-3 top-3 rounded bg-sky-600 px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-wider">
                          On ISP
                        </span>
                      ) : null}
                    </div>
                    <div className="flex items-center justify-between gap-2 px-3 py-2.5 text-xs text-white/60">
                      <span className="truncate">
                        {isUpcoming(movie.release_date)
                          ? `Coming ${formatRelease(movie.release_date)}`
                          : releaseYear(movie.release_date) ?? ""}
                      </span>
                      <span className="shrink-0">
                        {movie.videos.length} video{movie.videos.length === 1 ? "" : "s"}
                      </span>
                    </div>
                  </button>

                  {/* Play the full trailer */}
                  <button
                    onClick={() => openPlayer(movie)}
                    aria-label={`Watch ${movie.title} trailer`}
                    className="absolute right-3 top-[calc(56.25%-3.25rem)] flex h-10 w-10 items-center justify-center rounded-full bg-white text-black opacity-90 shadow-lg transition hover:scale-110 md:opacity-0 md:group-hover:opacity-100 md:focus-visible:opacity-100"
                  >
                    <Play className="ml-0.5 h-4 w-4 fill-black" />
                  </button>

                  {active && (
                    <div className="absolute inset-x-0 bottom-0 h-[3px] bg-white/10">
                      <div
                        className="h-full origin-left bg-red-600 transition-transform duration-300 ease-linear"
                        style={{ transform: "scaleX(var(--trailer-progress))" }}
                      />
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </section>
      )}

      {/* ---------- FULL PLAYER ---------- */}
      <AnimatePresence>
        {modal && (
          <motion.div
            className="fixed inset-0 z-[100] flex items-center justify-center bg-black/90 p-0 backdrop-blur-md md:p-8"
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            onClick={() => setModal(null)}
            role="dialog"
            aria-modal="true"
            aria-label={`${modal.movie.title} trailer`}
          >
            <motion.div
              initial={{ scale: 0.96, opacity: 0 }}
              animate={{ scale: 1, opacity: 1 }}
              exit={{ scale: 0.96, opacity: 0 }}
              transition={{ duration: 0.2 }}
              className="w-full max-w-6xl"
              onClick={(e) => e.stopPropagation()}
            >
              <div className="mb-3 flex items-center justify-between gap-4 px-4 md:px-0">
                <h3 className="truncate text-lg font-bold md:text-xl">{modal.movie.title}</h3>
                <button
                  autoFocus
                  onClick={() => setModal(null)}
                  aria-label="Close trailer"
                  className="shrink-0 rounded-full bg-white/10 p-2 transition hover:bg-white/20"
                >
                  <X className="h-5 w-5" />
                </button>
              </div>

              <div className="relative aspect-video w-full overflow-hidden bg-black md:rounded-xl">
                <iframe
                  key={modal.videoKey}
                  src={`https://www.youtube-nocookie.com/embed/${modal.videoKey}?autoplay=1&rel=0&modestbranding=1&playsinline=1&cc_load_policy=0&iv_load_policy=3`}
                  title={`${modal.movie.title} trailer`}
                  className="absolute inset-0 h-full w-full"
                  allow="autoplay; encrypted-media; picture-in-picture; fullscreen"
                  allowFullScreen
                />
              </div>

              {modal.movie.videos.length > 1 && (
                <div className="scrollbar-hide mt-4 flex gap-2 overflow-x-auto px-4 md:px-0">
                  {modal.movie.videos.map((v) => (
                    <button
                      key={v.key}
                      onClick={() => setModal({ movie: modal.movie, videoKey: v.key })}
                      className={`shrink-0 rounded-full px-3 py-1.5 text-xs font-semibold transition ${
                        v.key === modal.videoKey
                          ? "bg-white text-black"
                          : "bg-white/10 text-white/80 hover:bg-white/20"
                      }`}
                      title={v.name}
                    >
                      <span className="max-w-[16rem] truncate">{v.name}</span>
                    </button>
                  ))}
                </div>
              )}
            </motion.div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}
