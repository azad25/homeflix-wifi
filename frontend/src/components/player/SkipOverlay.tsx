"use client";

import React, { useEffect, useRef, useState } from "react";
import { AnimatePresence, motion } from "framer-motion";
import { ChevronsRight, Play, X } from "lucide-react";
import type { Media } from "@/types/media";
import { Cue, NEXT_COUNTDOWN } from "@/lib/playerSegments";

// Bottom-left Skip Intro button and Next Episode badge (docs/SKIP_INTRO.md).
// The badge counts down 10 seconds while the video plays, then starts the
// next episode; X (or Esc) cancels it for this episode.

interface Props {
  cue: Cue;
  nextEpisode: Media | null;
  playing: boolean;
  hidden: boolean;
  autoplay: boolean;
  /** Lift above the control bar while it shows. */
  controlsVisible: boolean;
  onSkip: (to: number) => void;
  onPlayNext: () => void;
  onDismissNext: () => void;
}

export default function SkipOverlay({ cue, nextEpisode, playing, hidden, autoplay, controlsVisible, onSkip, onPlayNext, onDismissNext }: Props) {
  const showNext = cue.kind === "next" && !!nextEpisode;
  const [left, setLeft] = useState(NEXT_COUNTDOWN);
  const fired = useRef(false);
  const playNext = useRef(onPlayNext);
  playNext.current = onPlayNext;

  // A fresh countdown each time the badge appears.
  useEffect(() => {
    setLeft(NEXT_COUNTDOWN);
    fired.current = false;
  }, [showNext, nextEpisode?.id]);

  useEffect(() => {
    if (!showNext || !autoplay || !playing) return;
    const t = setInterval(() => setLeft((s) => Math.max(0, s - 0.25)), 250);
    return () => clearInterval(t);
  }, [showNext, autoplay, playing]);

  useEffect(() => {
    if (showNext && autoplay && left <= 0 && !fired.current) {
      fired.current = true;
      playNext.current();
    }
  }, [left, showNext, autoplay]);

  useEffect(() => {
    if (!showNext || hidden) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopImmediatePropagation();
        onDismissNext();
      }
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [showNext, hidden, onDismissNext]);

  if (hidden) return null;
  const bottom = controlsVisible ? "bottom-[132px]" : "bottom-12";
  const ep = nextEpisode;
  const code = ep?.season_number != null && ep?.episode_number != null ? `S${ep.season_number}:E${ep.episode_number}` : "";
  const name = ep?.episode_title || ep?.title || "";
  const progress = 1 - left / NEXT_COUNTDOWN;

  return (
    <div className={`pointer-events-none absolute left-6 z-[60] transition-[bottom] duration-300 md:left-12 ${bottom}`}>
      <AnimatePresence mode="wait">
        {cue.kind === "skip" && (
          <motion.button
            key={cue.label}
            type="button"
            initial={{ opacity: 0, y: 12 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: 12 }}
            transition={{ duration: 0.2 }}
            onClick={(e) => {
              e.stopPropagation();
              onSkip(cue.to);
            }}
            className="pointer-events-auto inline-flex items-center gap-2 rounded-md border border-white/70 bg-black/55 px-5 py-2.5 text-[15px] font-semibold text-white backdrop-blur-sm transition hover:bg-white hover:text-black focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white"
          >
            {cue.label}
            <ChevronsRight className="h-4 w-4" />
          </motion.button>
        )}
        {showNext && ep && (
          <motion.div
            key="next"
            initial={{ opacity: 0, y: 12 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: 12 }}
            transition={{ duration: 0.2 }}
            className="pointer-events-auto flex max-w-[min(420px,80vw)] items-center gap-3 rounded-lg bg-black/75 p-2.5 pr-3 shadow-2xl ring-1 ring-white/15 backdrop-blur-md"
            onClick={(e) => e.stopPropagation()}
          >
            <button
              type="button"
              onClick={() => {
                fired.current = true;
                onPlayNext();
              }}
              className="relative inline-flex shrink-0 items-center gap-2 overflow-hidden rounded-md bg-white px-4 py-2 text-[14px] font-bold text-black transition hover:bg-white/85 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white"
            >
              {autoplay && (
                <span
                  aria-hidden
                  className="absolute inset-y-0 left-0 bg-black/15"
                  style={{ width: `${Math.min(100, progress * 100)}%`, transition: "width 250ms linear" }}
                />
              )}
              <Play className="relative h-4 w-4 fill-current" />
              <span className="relative">{autoplay ? `Next Episode in ${Math.ceil(left)}` : "Next Episode"}</span>
            </button>
            <span className="min-w-0 flex-1 text-[13px] leading-tight text-white/85">
              {code && <span className="block font-semibold text-white">{code}</span>}
              <span className="block truncate">{name}</span>
            </span>
            <button
              type="button"
              aria-label="Cancel next episode"
              onClick={onDismissNext}
              className="shrink-0 rounded-full p-1.5 text-white/70 transition hover:bg-white/15 hover:text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white"
            >
              <X className="h-4 w-4" />
            </button>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}
