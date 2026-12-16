"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { Volume2, VolumeX } from "lucide-react";
import { extractYouTubeKey, loadYouTubeAPI } from "@/lib/youtube";
import { usePreference } from "@/lib/preferences";
import { loadTrailer } from "./TMDBShelf";

/**
 * Where a tile's trailer comes from: a YouTube key or URL the title already
 * carries (library tmdb_trailer_url, ISP trailer), else a TMDB id to look up.
 */
export type TrailerSource = { trailer?: string | null; tmdb?: number | null; series?: boolean };

/** Trailer of a library item (movie, series or episode row). */
export function mediaTrailer(m: Record<string, any>): TrailerSource {
  const series = m.type === "series" || m.type === "tv" || m.type === "episode";
  // An episode row's TMDB id is not the show's, so it only uses its own trailer.
  const tmdb = m.type === "episode" ? 0 : Number(m.trailer_match || m.tmdb_id) || 0;
  return { trailer: m.tmdb_trailer_url || m.trailer_url || null, tmdb, series };
}

const TAKEOVER = "homeflix-tile-trailer";
const DWELL_MS = 600;
let tiles = 0;

const canPlay = () =>
  typeof window !== "undefined" &&
  window.matchMedia?.("(hover: hover) and (pointer: fine) and (prefers-reduced-motion: no-preference)").matches &&
  !(navigator as Navigator & { connection?: { saveData?: boolean } }).connection?.saveData;

/**
 * Plays a tile's YouTube trailer in place, over its artwork, the way the TMDB
 * rows do. Only after a short hover, only one tile at a time, and the YouTube
 * player is only loaded then. With no trailer the tile keeps its still art.
 */
export function useTileTrailer(source: TrailerSource, enabled = true) {
  const previews = usePreference("autoplayPreviews");
  const self = useRef(0);
  if (!self.current) self.current = ++tiles;
  const [videoId, setVideoId] = useState("");
  const [playing, setPlaying] = useState(false);
  const [muted, setMuted] = useState(true);
  const player = useRef<any>(null);
  const dwell = useRef<ReturnType<typeof setTimeout> | null>(null);
  const wanted = useRef(false);

  const direct = extractYouTubeKey(source.trailer || null);
  const tmdb = source.tmdb && source.tmdb > 0 ? source.tmdb : 0;
  const usable = enabled && previews && !!(direct || tmdb);

  const stop = useCallback(() => {
    wanted.current = false;
    if (dwell.current) clearTimeout(dwell.current);
    dwell.current = null;
    setVideoId("");
    setPlaying(false);
    setMuted(true);
  }, []);

  const start = useCallback(() => {
    if (!usable || !canPlay()) return;
    wanted.current = true;
    if (dwell.current) clearTimeout(dwell.current);
    dwell.current = setTimeout(async () => {
      dwell.current = null;
      const key = direct || (await loadTrailer(source.series ? "tv" : "movie", tmdb));
      if (!wanted.current || !key) return;
      window.dispatchEvent(new CustomEvent(TAKEOVER, { detail: self.current }));
      setVideoId(key);
    }, DWELL_MS);
  }, [usable, direct, tmdb, source.series]);

  useEffect(() => {
    const other = (e: Event) => {
      if ((e as CustomEvent).detail !== self.current) stop();
    };
    const hidden = () => document.hidden && stop();
    window.addEventListener(TAKEOVER, other);
    window.addEventListener("homeflix-hover-close", stop);
    document.addEventListener("visibilitychange", hidden);
    return () => {
      window.removeEventListener(TAKEOVER, other);
      window.removeEventListener("homeflix-hover-close", stop);
      document.removeEventListener("visibilitychange", hidden);
      stop();
    };
  }, [stop]);

  const toggleSound = useCallback(() => {
    const p = player.current;
    if (!p) return;
    if (muted) {
      p.unMute?.();
      p.setVolume?.(80);
    } else p.mute?.();
    setMuted(!muted);
  }, [muted]);

  return { start, stop, videoId, playing, setPlaying, muted, toggleSound, player };
}

type Trailer = ReturnType<typeof useTileTrailer>;

/**
 * The player layer. Put it inside the tile's artwork box (position: relative,
 * overflow hidden). `portrait` fills a 2:3 poster; otherwise a 16:9 card.
 */
export function TileTrailerLayer({ trailer, portrait = false }: { trailer: Trailer; portrait?: boolean }) {
  const holder = useRef<HTMLDivElement>(null);
  const { videoId, setPlaying, player } = trailer;
  useEffect(() => {
    const el = holder.current;
    if (!videoId || !el) return;
    let gone = false;
    let made: any = null;
    const mount = document.createElement("div");
    el.appendChild(mount);
    loadYouTubeAPI()
      .then((YT) => {
        if (gone || !YT) return;
        made = new YT.Player(mount, {
          videoId,
          width: "100%",
          height: "100%",
          playerVars: { autoplay: 1, mute: 1, controls: 0, disablekb: 1, fs: 0, modestbranding: 1, rel: 0, playsinline: 1, iv_load_policy: 3, start: 4 },
          events: {
            onReady: (e: any) => {
              e.target.mute();
              e.target.playVideo();
            },
            onStateChange: (e: any) => {
              if (e.data === 1) setPlaying(true);
              if (e.data === 0) setPlaying(false); // ended: back to the artwork
            },
          },
        });
        player.current = made;
      })
      .catch(() => undefined);
    return () => {
      gone = true;
      try {
        made?.destroy?.();
      } catch {
        /* already gone */
      }
      if (player.current === made) player.current = null;
      el.innerHTML = "";
    };
  }, [videoId, setPlaying, player]);
  if (!videoId) return null;
  return (
    <div className={`pointer-events-none absolute inset-0 overflow-hidden transition-opacity duration-500 ${trailer.playing ? "opacity-100" : "opacity-0"}`}>
      {/* Oversized so YouTube's letterboxing and chrome fall outside the tile. */}
      <div
        ref={holder}
        className={`absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 [&>iframe]:h-full [&>iframe]:w-full ${
          portrait ? "aspect-video h-[118%]" : "h-[136%] w-[136%]"
        }`}
      />
    </div>
  );
}

/** Mute toggle, shown while the trailer plays. Place it outside any link or button. */
export function TileTrailerSound({ trailer, className = "" }: { trailer: Trailer; className?: string }) {
  if (!trailer.playing) return null;
  return (
    <button
      type="button"
      data-hfx-sound=""
      onClick={(e) => {
        e.preventDefault();
        e.stopPropagation();
        trailer.toggleSound();
      }}
      aria-label={trailer.muted ? "Unmute trailer" : "Mute trailer"}
      className={`pointer-events-auto rounded-full bg-black/45 p-2 text-white ring-1 ring-white/20 backdrop-blur-xl transition hover:bg-black/70 ${className}`}
    >
      {trailer.muted ? <VolumeX className="h-4 w-4" /> : <Volume2 className="h-4 w-4" />}
    </button>
  );
}
