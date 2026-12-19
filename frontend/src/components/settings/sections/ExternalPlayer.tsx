"use client";

import AudioSubtitlesPanel from "../../player/AudioSubtitlesPanel";
import PauseScreen from "../../player/PauseScreen";
import type { Media } from "@/types/media";
import { SubtitleOverlay, Unavailable, useSubtitles } from "../../player/SubtitleOverlay";
import { useMemo, useEffect, useRef, useState } from "react";
import { Button } from "../ui";
import type { Entry } from "./ExternalCatalog";

export type Selection = { item: Entry & { id: number }; preview: boolean };
export type Playback = { url: string; caption: (index: number) => Promise<Blob> };

/** Subtitle errors that are worth showing as they are. */
export const SUBTITLE_MESSAGES = [
  "No exact match for this release.",
  "No subtitles found for this title.",
  "Subtitles are busy right now. Try again in a moment.",
  "Finding subtitles took too long. Try again.",
];

export default function ExternalPlayer({
  selection,
  playback,
  onClose,
  startAt = 0,
  onProgress,
}: {
  selection: Selection;
  playback: Playback;
  onClose: () => void;
  startAt?: number;
  onProgress?: (position: number, duration: number) => void;
}) {
  const { item, preview } = selection;
  const video = useRef<HTMLVideoElement>(null);
  const [panel, setPanel] = useState(false);
  const [controls, setControls] = useState(true);
  const frame = useRef<HTMLDivElement>(null);
  // Preserve server indexes when the language list is filtered or numbered.
  const languages = JSON.stringify(item.captions?.map(c => c.language) ?? []);
  const source = useMemo(() => async () => {
    const list: string[] = JSON.parse(languages);
    return list.map((language, id) => ({
      id, language,
      load: async () => {
        try {
          return await (await playback.caption(id)).text();
        } catch (error) {
          if (error instanceof Error && SUBTITLE_MESSAGES.includes(error.message))
            throw new Unavailable(error.message);
          throw error;
        }
      },
    }));
  }, [languages, playback]);
  const subtitles = useSubtitles(preview ? null : source);
  const [failed, setFailed] = useState(false);
  const [paused, setPaused] = useState(true);
  const [finished, setFinished] = useState(false);
  // The pause screen shows once playback has started, in a player big
  // enough for it (fullscreen, or an inline box at least pauseMinHeight tall).
  const [started, setStarted] = useState(false);
  const [roomy, setRoomy] = useState(false);
  const [clock, setClock] = useState({ time: 0, duration: 0 });
  const start = useRef(0);
  const lastSave = useRef(0);
  const progress = useRef(onProgress);
  useEffect(() => { progress.current = onProgress; });
  useEffect(() => {
    if (preview) return;
    const el = video.current;
    function save() {
      if (el && el.currentTime > 0 && Number.isFinite(el.duration) && el.duration > 0) {
        progress.current?.(Math.floor(el.currentTime), Math.floor(el.duration));
        lastSave.current = Date.now();
      }
    }
    function tick() { if (Date.now() - lastSave.current > 15000) save(); }
    el?.addEventListener("timeupdate", tick);
    el?.addEventListener("pause", save);
    window.addEventListener("pagehide", save);
    return () => {
      save();
      window.removeEventListener("pagehide", save);
      el?.removeEventListener("timeupdate", tick);
      el?.removeEventListener("pause", save);
    };
  }, [preview]);
  useEffect(() => {
    const el = video.current;
    return () => {
      if (el && !el.isConnected) {
        el.pause();
        el.removeAttribute("src");
        el.load();
      }
    };
  }, [playback]);
  useEffect(() => {
    const el = video.current;
    if (!el || preview) return;
    let timer: number;
    const show = () => {
      setControls(true);
      clearTimeout(timer);
      if (!el.paused) timer = window.setTimeout(() => setControls(false), 3000);
    };
    const events = ["pointermove", "pointerdown", "keydown", "play", "pause"];
    events.forEach(name => el.addEventListener(name, show));
    return () => {
      clearTimeout(timer);
      events.forEach(name => el.removeEventListener(name, show));
    };
  }, [preview]);
  useEffect(() => {
    const box = frame.current;
    if (!box || preview) return;
    const check = () => setRoomy(!!document.fullscreenElement || box.clientHeight >= 420);
    const observer = new ResizeObserver(check);
    observer.observe(box);
    document.addEventListener("fullscreenchange", check);
    check();
    return () => { observer.disconnect(); document.removeEventListener("fullscreenchange", check); };
  }, [preview]);
  const extra = item as Entry & { id: number; logo?: string; poster?: string; banner?: string };
  const pausedMedia = useMemo(() => ({
    id: item.id, title: item.title, year: item.year, rating: item.rating, description: item.description,
    type: item.episode != null ? "episode" : "movie", season_number: item.season, episode_number: item.episode,
    tmdb_id: item.tmdb_id, genre_names: item.genres ? item.genres.split(/[,·|]/).map(g => g.trim()).filter(Boolean) : [],
    poster_url: extra.poster || item.poster_path, tmdb_backdrop_url: extra.banner || item.banner_path,
  }) as unknown as Media, [item, extra.poster, extra.banner]);
  const clockText = (seconds: number) => {
    const s = Math.max(0, Math.floor(seconds));
    const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, sec = s % 60;
    return (h ? h + ":" + String(m).padStart(2, "0") : String(m)) + ":" + String(sec).padStart(2, "0");
  };
  const showPause = !preview && started && roomy && (paused || finished) && !panel && !failed;
  return (
    <section className="space-y-2 rounded-xl bg-black p-3" aria-label="ISP player">
      <div className="flex flex-wrap items-center gap-2">
        <strong className="mr-auto break-words">
          {item.title} · {item.quality || "Original"}
          {preview ? " · 12s preview" : ""}
        </strong>
        <Button size="sm" onClick={onClose}>
          Close player
        </Button>
      </div>
      <div ref={frame} className="relative overflow-hidden rounded-lg bg-black [&:fullscreen>video]:h-full [&:fullscreen>video]:max-h-none">
        <video
          ref={video}
          controls={!preview}
          controlsList="nofullscreen"
          muted={preview}
          playsInline
          autoPlay
          crossOrigin="use-credentials"
          preload="metadata"
          className="w-full max-h-[65vh] rounded-lg bg-black aspect-video"
          src={preview && finished ? undefined : playback.url}
          onError={() => setFailed(true)}
          onLoadedMetadata={(e) => {
            const el = e.currentTarget;
            if (!preview && startAt > 0 && startAt < el.duration) el.currentTime = startAt;
            if (preview && Number.isFinite(el.duration)) {
              start.current = Math.max(0, Math.min(el.duration * 0.12, el.duration - 12));
              el.currentTime = start.current;
            }
          }}
          onTimeUpdate={(e) => {
            if (preview && e.currentTarget.currentTime >= start.current + 12) {
              e.currentTarget.pause();
              setFinished(true);
            }
          }}
          onPlay={() => { setPaused(false); setFinished(false); }}
          onPlaying={() => setStarted(true)}
          onPause={(e) => { setPaused(true); setClock({ time: e.currentTarget.currentTime, duration: e.currentTarget.duration || 0 }); }}
          onEnded={(e) => { setFinished(true); setClock({ time: e.currentTarget.currentTime, duration: e.currentTarget.duration || 0 }); }}
        />
        {!preview && <>
          <SubtitleOverlay hidden={paused || finished} video={video} state={subtitles} controls={controls || panel} />
          <div className={`absolute top-2 right-2 z-40 flex gap-2 text-sm text-white ${controls || panel ? "" : "opacity-0 focus-within:opacity-100 hover:opacity-100"}`}>
            <button className="rounded-full bg-white/10 ring-1 ring-white/20 backdrop-blur-xl hover:bg-white/20 px-3 py-2" onClick={() => setPanel(true)}>Subtitles</button>
            {typeof document !== "undefined" && document.fullscreenEnabled && (
              <button className="rounded-full bg-white/10 ring-1 ring-white/20 backdrop-blur-xl hover:bg-white/20 px-3 py-2" onClick={() => {
                if (document.fullscreenElement) void document.exitFullscreen();
                else void frame.current?.requestFullscreen();
              }}>Fullscreen</button>
            )}
          </div>
          <AudioSubtitlesPanel open={panel} onClose={() => setPanel(false)} subtitles={subtitles} />
          {showPause && (
            <PauseScreen media={pausedMedia} series={null} logo={extra.logo} ended={finished}
              time={clock.time} duration={clock.duration} formatTime={clockText}
              close={onClose} subtitles={() => setPanel(true)}
              resume={() => { void video.current?.play().catch(() => {}); }} />
          )}
        </>}
      </div>
      {failed ? (
        <p role="alert" className="text-amber-200">
          Stream unavailable or codec unsupported. Test this version or choose another.
        </p>
      ) : (
        preview && (
          <Button
            size="sm"
            onClick={() => {
              const el = video.current;
              if (!el) return;
              if (finished) {
                setFinished(false);
                return;
              }
              if (!el.paused) el.pause();
              else void el.play().catch(() => setFailed(true));
            }}
          >
            {finished ? "Replay preview" : "Play / pause"}
          </Button>
        )
      )}
    </section>
  );
}
