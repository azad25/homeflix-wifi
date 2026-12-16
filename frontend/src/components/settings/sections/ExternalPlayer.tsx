"use client";

import { useEffect, useRef, useState } from "react";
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
  exactStart = Infinity,
  autoSubs = false,
  playback,
  onClose,
  startAt = 0,
  onProgress,
}: {
  selection: Selection;
  exactStart?: number;
  /** OpenSubtitles tracks also match by title, not only the exact file. */
  autoSubs?: boolean;
  playback: Playback;
  onClose: () => void;
  startAt?: number;
  onProgress?: (position: number, duration: number) => void;
}) {
  const { item, preview } = selection;
  const video = useRef<HTMLVideoElement>(null);
  const [caption, setCaption] = useState(-1);
  const [track, setTrack] = useState("");
  const [warning, setWarning] = useState("");
  const [failed, setFailed] = useState(false);
  const [finished, setFinished] = useState(false);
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
    setTrack("");
    setWarning("");
    if (caption < 0) return;
    let disposed = false;
    let url = "";
    playback
      .caption(caption)
      .then((blob) => {
        if (disposed) return;
        url = URL.createObjectURL(blob);
        setTrack(url);
      })
      .catch((error) => {
        if (!disposed) setWarning(SUBTITLE_MESSAGES.includes(error?.message) ? error.message : "Could not load this subtitle track.");
      });
    return () => {
      disposed = true;
      if (url) URL.revokeObjectURL(url);
    };
  }, [caption, playback]);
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
      <video
        ref={video}
        controls={!preview}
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
        onEnded={() => setFinished(true)}
      >
        {track && (
          <track
            key={track}
            src={track}
            kind="subtitles"
            label={item.captions?.[caption]?.language}
            srcLang={item.captions?.[caption]?.language}
            default
            onLoad={(e) => {
              e.currentTarget.track.mode = "showing";
            }}
          />
        )}
      </video>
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
      {!preview && !!item.captions?.length && (
        <label className="flex items-center gap-3">
          Subtitles
          <select
            className="rounded-lg bg-neutral-800 p-2"
            value={caption}
            onChange={(e) => setCaption(Number(e.target.value))}
          >
            <option value={-1}>Off</option>
            {item.captions.map((v, i) => (
              <option key={i} value={i}>
                {v.language}{i >= exactStart ? (autoSubs ? " · OpenSubtitles" : " · OpenSubtitles (exact match only)") : ""}
              </option>
            ))}
          </select>
        </label>
      )}
      {warning && <p role="alert">{warning}</p>}
    </section>
  );
}
