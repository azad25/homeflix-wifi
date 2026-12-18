"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import { getPreferences } from "@/lib/preferences";
import { AnimatePresence, motion } from "framer-motion";
import { Info, Play, Volume2, VolumeX } from "lucide-react";
import { onFirstGesture, rememberSound, startWithSound } from "@/lib/trailerSound";
import { loadYouTubeAPI, YT_STATE } from "@/lib/youtube";
import HeroIndicators, { useHeroNav } from "./HeroIndicators";

export interface TVHeroSlide {
  id: string;
  title: string;
  overview?: string;
  backdrop?: string | null;
  logo?: string | null;
  /** Short facts shown under the title, e.g. ["2024", "Drama", "TV-MA"]. */
  meta?: (string | number | null | undefined)[];
  /** Poster (2:3) for the slide indicator's peek card. */
  poster?: string | null;
  /** Small label above the title, e.g. a provider logo or "New Episode". */
  eyebrow?: React.ReactNode;
  /** YouTube key, or a resolver called lazily when the slide becomes active. */
  trailerKey?: string | null;
  resolveTrailer?: () => Promise<string | null>;
  /** Local preview clip URL (e.g. a show's latest episode). Preferred over the
   *  YouTube trailer; the trailer is used if the clip can't play. */
  previewClip?: string | null;
  /** Present only for a playable slide in a mixed discovery carousel. */
  play?: () => void;
}

interface TVHeroProps {
  slides: TVHeroSlide[];
  onPrimary?: (slide: TVHeroSlide, index: number) => void;
  onSecondary?: (slide: TVHeroSlide, index: number) => void;
  primaryLabel?: string;
  secondaryLabel?: string;
  primaryIcon?: React.ReactNode;
  secondaryIcon?: React.ReactNode;
  /** Rotation interval when no trailer is playing. */
  interval?: number;
  /** Play trailer previews in the background (with sound where allowed). */
  previews?: boolean;
  /** Content rendered at the top of the hero (e.g. a back button). */
  topSlot?: React.ReactNode;
  className?: string;
}

const PREVIEW_DELAY_MS = 2500;

/**
 * Apple TV app style hero: full-bleed artwork, title treatment, two pill
 * buttons, page indicators, and an optional muted trailer preview that fades
 * in over the artwork. One YouTube player is created and reused.
 */
export default function TVHero({
  slides,
  onPrimary,
  onSecondary,
  primaryLabel = "Play",
  secondaryLabel = "Details",
  primaryIcon,
  secondaryIcon,
  interval = 9000,
  previews = true,
  topSlot,
  className = "",
}: TVHeroProps) {
  const [index, setIndex] = useState(0);
  // Starts muted for the server render; the first effect turns sound on.
  const [muted, setMuted] = useState(true);
  const mutedRef = useRef(true);
  mutedRef.current = muted;
  const gestureRef = useRef<(() => void) | null>(null);
  // Muted because the browser refused sound: the next click or key turns it on.
  const soundOnGesture = () => {
    gestureRef.current?.();
    gestureRef.current = onFirstGesture(() => setMuted(false));
  };
  useEffect(() => {
    if (startWithSound()) setMuted(false);
    else soundOnGesture();
    return () => gestureRef.current?.();
  }, []);
  const [trailerKey, setTrailerKey] = useState<string | null>(null);
  const [clip, setClip] = useState<string | null>(null);
  const clipRef = useRef<HTMLVideoElement>(null);
  const [playing, setPlaying] = useState(false);
  const [paused, setPaused] = useState(false); // hover/focus pauses rotation

  const hostRef = useRef<HTMLDivElement>(null);
  const sizerRef = useRef<HTMLDivElement>(null);
  const playerRef = useRef<any>(null);
  const readyRef = useRef(false);
  const pendingKeyRef = useRef<string | null>(null);
  const slidesRef = useRef(slides);
  slidesRef.current = slides;

  const count = slides.length;
  const slide = slides[Math.min(index, Math.max(0, count - 1))];

  const go = useCallback(
    (i: number) => {
      const n = slidesRef.current.length;
      if (n) setIndex(((i % n) + n) % n);
    },
    []
  );

  // Clamp the index if the slide list shrinks.
  useEffect(() => {
    if (index >= count && count > 0) setIndex(0);
  }, [count, index]);

  // Auto-rotate unless a trailer is playing or the user is interacting. The
  // time a slide has been up is kept across a hover, so its indicator bar
  // holds still and then carries on instead of starting over.
  const elapsedRef = useRef(0);
  const sinceRef = useRef<number | null>(null);
  useEffect(() => {
    elapsedRef.current = 0;
    sinceRef.current = null;
  }, [index]);
  const rotating = count > 1 && !playing && !paused;
  useEffect(() => {
    if (!rotating) return;
    sinceRef.current = performance.now();
    const t = setInterval(() => {
      const now = performance.now();
      if (!document.hidden && sinceRef.current != null) elapsedRef.current += now - sinceRef.current;
      sinceRef.current = now;
      if (elapsedRef.current >= interval) go(index + 1);
    }, 200);
    return () => {
      clearInterval(t);
      if (sinceRef.current != null && !document.hidden) elapsedRef.current += performance.now() - sinceRef.current;
      sinceRef.current = null;
    };
  }, [rotating, index, interval, go]);

  // Resolve the active slide's trailer after a short dwell.
  useEffect(() => {
    setTrailerKey(null);
    setClip(null);
    setPlaying(false);
    if (!previews || !getPreferences().autoplayPreviews || !slide) return;
    if (typeof window !== "undefined" && window.matchMedia?.("(prefers-reduced-motion: reduce)").matches) return;
    let cancelled = false;
    const t = setTimeout(async () => {
      if (slide.previewClip) {
        if (!cancelled) setClip(slide.previewClip);
        return;
      }
      const key = slide.trailerKey ?? (slide.resolveTrailer ? await slide.resolveTrailer() : null);
      if (!cancelled && key) setTrailerKey(key);
    }, PREVIEW_DELAY_MS);
    return () => {
      cancelled = true;
      clearTimeout(t);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [slide?.id, previews]);

  // The clip failed (missing file, still generating...): use the trailer.
  const clipFailed = async () => {
    const s = slide;
    setClip(null);
    setPlaying(false);
    if (!s) return;
    const key = s.trailerKey ?? (s.resolveTrailer ? await s.resolveTrailer() : null);
    if (key && slidesRef.current[index]?.id === s.id) setTrailerKey(key);
  };

  const loadKey = (key: string | null) => {
    const p = playerRef.current;
    if (!p || !readyRef.current) {
      pendingKeyRef.current = key;
      return;
    }
    if (key && !document.hidden) p.loadVideoById({ videoId: key, startSeconds: 3 });
    else p.stopVideo?.();
  };

  // Create the player lazily the first time a trailer is needed.
  useEffect(() => {
    if (!trailerKey) {
      loadKey(null);
      return;
    }
    if (playerRef.current) {
      loadKey(trailerKey);
      return;
    }
    pendingKeyRef.current = trailerKey;
    let cancelled = false;
    loadYouTubeAPI()
      .then((YT) => {
        if (cancelled || playerRef.current || !sizerRef.current) return;
        const target = document.createElement("div");
        sizerRef.current.appendChild(target);
        playerRef.current = new YT.Player(target, {
          width: "100%",
          height: "100%",
          playerVars: {
            autoplay: 0, mute: 1, controls: 0, disablekb: 1, fs: 0, iv_load_policy: 3,
            modestbranding: 1, playsinline: 1, rel: 0, origin: window.location.origin,
          },
          events: {
            onReady: () => {
              readyRef.current = true;
              if (mutedRef.current) playerRef.current.mute();
              else playerRef.current.unMute();
              loadKey(pendingKeyRef.current);
            },
            onStateChange: (e: any) => {
              if (e.data === YT_STATE.PLAYING) setPlaying(true);
              if (e.data === YT_STATE.ENDED) {
                setPlaying(false);
                setTrailerKey(null);
                if (slidesRef.current.length > 1) setIndex((i) => (i + 1) % slidesRef.current.length);
              }
            },
            onAutoplayBlocked: () => {
              // No sound allowed yet: play muted, sound at the first click.
              setMuted(true);
              soundOnGesture();
              try {
                playerRef.current?.mute();
                playerRef.current?.playVideo();
              } catch {
                /* player gone */
              }
            },
            onError: () => {
              setPlaying(false);
              setTrailerKey(null);
            },
          },
        });
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [trailerKey]);

  // A library preview clip with sound may be refused too: fall back to muted.
  useEffect(() => {
    const v = clipRef.current;
    if (!v || !clip) return;
    v.muted = mutedRef.current;
    v.play().catch(() => {
      if (!v.isConnected) return;
      v.muted = true;
      setMuted(true);
      soundOnGesture();
      v.play().catch(() => undefined);
    });
  }, [clip]);

  useEffect(() => {
    if (clipRef.current) clipRef.current.muted = muted;
    const p = playerRef.current;
    if (!p || !readyRef.current) return;
    if (muted) p.mute();
    else p.unMute();
  }, [muted, playing]);

  useEffect(() => {
    const onVis = () => {
      const v = clipRef.current;
      if (v) {
        if (document.hidden) v.pause();
        else v.play().catch(() => undefined);
      }
      const p = playerRef.current;
      if (!p || !readyRef.current) return;
      if (document.hidden) p.pauseVideo();
      else if (trailerKey) p.playVideo();
    };
    document.addEventListener("visibilitychange", onVis);
    return () => document.removeEventListener("visibilitychange", onVis);
  }, [trailerKey]);

  useEffect(
    () => () => {
      try {
        playerRef.current?.destroy();
      } catch {
        /* gone */
      }
      playerRef.current = null;
      readyRef.current = false;
    },
    []
  );

  // Cover-fit the 16:9 iframe, overscanned to crop YouTube chrome.
  useEffect(() => {
    const host = hostRef.current;
    const sizer = sizerRef.current;
    if (!host || !sizer) return;
    const fit = () => {
      const { width: w, height: h } = host.getBoundingClientRect();
      let vw = w;
      let vh = (w * 9) / 16;
      if (vh < h) {
        vh = h;
        vw = (h * 16) / 9;
      }
      sizer.style.width = `${vw * 1.2}px`;
      sizer.style.height = `${vh * 1.2}px`;
    };
    fit();
    const ro = new ResizeObserver(fit);
    ro.observe(host);
    return () => ro.disconnect();
  }, []);

  // How far the current slide is: through its trailer or clip while one
  // plays, otherwise through its turn.
  const progress = useCallback(() => {
    if (playing) {
      const v = clipRef.current;
      if (clip && v && v.duration > 0) return v.currentTime / v.duration;
      try {
        const p = playerRef.current;
        const d = p?.getDuration?.() || 0;
        return d > 0 ? (p.getCurrentTime() - 3) / (d - 3) : 0;
      } catch {
        return 0;
      }
    }
    const e = elapsedRef.current + (sinceRef.current != null ? performance.now() - sinceRef.current : 0);
    return e / interval;
  }, [playing, clip, interval]);

  const rootRef = useRef<HTMLElement>(null);
  useHeroNav({ rootRef, count, onPrev: () => go(index - 1), onNext: () => go(index + 1) });

  if (!slide) return null;

  const meta = (slide.meta || []).filter((m) => m !== null && m !== undefined && m !== "");

  return (
    <section
      ref={rootRef}
      className={`relative h-[72vh] min-h-[480px] w-full touch-pan-y overflow-hidden md:h-[86vh] md:max-h-[920px] ${className}`}
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
      onFocus={() => setPaused(true)}
      onBlur={() => setPaused(false)}
      aria-roledescription="carousel"
    >
      <AnimatePresence initial={false}>
        <motion.div
          key={slide.id}
          className="absolute inset-0"
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.9, ease: [0.2, 0.8, 0.2, 1] }}
        >
          {slide.backdrop ? (
            <motion.img
              src={slide.backdrop}
              alt=""
              className="h-full w-full object-cover"
              initial={{ scale: 1.06 }}
              animate={{ scale: 1 }}
              transition={{ duration: 9, ease: "linear" }}
            />
          ) : (
            <div className="h-full w-full bg-gradient-to-br from-zinc-800 via-zinc-900 to-black" />
          )}
        </motion.div>
      </AnimatePresence>

      {clip && (
        <video
          ref={clipRef}
          key={clip}
          src={clip}
          aria-hidden="true"
          autoPlay
          muted={muted}
          playsInline
          preload="auto"
          onPlaying={() => setPlaying(true)}
          onEnded={() => {
            setPlaying(false);
            setClip(null);
            if (slidesRef.current.length > 1) setIndex((i) => (i + 1) % slidesRef.current.length);
          }}
          onError={clipFailed}
          className={`pointer-events-none absolute inset-0 h-full w-full object-cover transition-opacity duration-1000 ${
            playing ? "opacity-100" : "opacity-0"
          }`}
        />
      )}

      <div
        ref={hostRef}
        aria-hidden="true"
        className={`pointer-events-none absolute inset-0 overflow-hidden transition-opacity duration-1000 ${
          playing && !clip ? "opacity-100" : "opacity-0"
        }`}
      >
        <div
          ref={sizerRef}
          className="absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 [&>iframe]:h-full [&>iframe]:w-full"
        />
      </div>

      {/* Scrims: Apple TV keeps artwork bright and darkens only the text area. */}
      <div className="pointer-events-none absolute inset-0 bg-gradient-to-r from-black/80 via-black/25 to-transparent" />
      <div className="pointer-events-none absolute inset-x-0 bottom-0 h-3/5 bg-[linear-gradient(to_top,#000_0%,#000_8%,rgba(0,0,0,0.78)_30%,rgba(0,0,0,0.4)_62%,transparent_100%)]" />
      <div className="pointer-events-none absolute inset-x-0 top-0 h-36 bg-gradient-to-b from-black/60 to-transparent" />

      {topSlot && <div className="tv-gutter absolute inset-x-0 top-20 z-10 md:top-24">{topSlot}</div>}

      <div className="tv-gutter relative z-10 flex h-full flex-col justify-end pb-14 md:pb-20">
        <AnimatePresence mode="wait">
          <motion.div
            key={slide.id}
            initial={{ opacity: 0, y: 14 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: -8 }}
            transition={{ duration: 0.45, ease: [0.2, 0.8, 0.2, 1] }}
            className="max-w-[min(42rem,100%)]"
          >
            {slide.eyebrow && <div className="mb-4">{slide.eyebrow}</div>}
            {slide.logo ? (
              <img
                src={slide.logo}
                alt={slide.title}
                className="mb-5 max-h-24 w-auto max-w-[75%] object-contain object-left drop-shadow-[0_4px_20px_rgba(0,0,0,0.5)] md:max-h-36"
              />
            ) : (
              <h1 className="mb-4 text-4xl font-bold leading-[1.02] tracking-[-0.03em] drop-shadow-[0_2px_16px_rgba(0,0,0,0.5)] md:text-6xl">
                {slide.title}
              </h1>
            )}
            {meta.length > 0 && (
              <p className="text-[15px] font-medium text-white/80">{meta.join("  ·  ")}</p>
            )}
            {slide.overview && (
              <p className="mt-3 line-clamp-3 max-w-xl text-[15px] leading-relaxed text-white/75 md:text-[17px]">
                {slide.overview}
              </p>
            )}
            <div className="mt-6 flex flex-wrap items-center gap-3">
              {(slide.play || onPrimary) && (
                <button type="button" className="tv-btn tv-btn-primary" onClick={slide.play ?? (() => onPrimary?.(slide, index))}>
                  {primaryIcon ?? <Play className="h-[18px] w-[18px] fill-current" />}
                  {primaryLabel}
                </button>
              )}
              {onSecondary && (
                <button type="button" className="tv-btn tv-btn-secondary" onClick={() => onSecondary(slide, index)}>
                  {secondaryIcon ?? <Info className="h-[18px] w-[18px]" />}
                  {secondaryLabel}
                </button>
              )}
              {(trailerKey || clip) && (
                <button
                  type="button"
                  data-hfx-sound=""
                  className="tv-btn tv-btn-secondary tv-btn-icon"
                  aria-label={muted ? "Unmute preview" : "Mute preview"}
                  onClick={() => setMuted((m) => {
                    rememberSound(m);
                    if (!m) gestureRef.current?.();
                    return !m;
                  })}
                >
                  {muted ? <VolumeX className="h-5 w-5" /> : <Volume2 className="h-5 w-5" />}
                </button>
              )}
            </div>
          </motion.div>
        </AnimatePresence>
      </div>

      {count > 1 && (
        <div className="pointer-events-none absolute bottom-4 right-4 z-10 md:bottom-7 md:right-12 xl:right-16">
          <HeroIndicators
            items={slides.map((s) => ({ id: s.id, title: s.title, poster: s.poster ?? s.backdrop }))}
            active={index}
            progress={progress}
            onSelect={go}
          />
        </div>
      )}
    </section>
  );
}
