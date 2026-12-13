"use client";

import { useEffect, useRef, useState } from "react";

import { getApiUrl } from "@/lib/api";


export function trailerID(key?: string | null) {
  return key && /^[\w-]{11}$/.test(key) ? key : null;
}

// Only resolve verified matches, on the detail page.
const lookups = new Map<string, { until: number; value: Promise<string | null> }>();
export function useTrailer(key: string | null | undefined, match: number | undefined, tv: boolean) {
  const direct = trailerID(key);
  const path = match && !direct ? (tv ? "tv/" : "movie/") + match : "";
  const [fallback, setFallback] = useState<{path: string; id: string | null}>();
  useEffect(() => {
    if (!path) return;
    let active = true;
    let cached = lookups.get(path);
    if (!cached || cached.until < Date.now()) {
      const value = fetch(getApiUrl() + "/api/tmdb/trailer/" + path, { signal: AbortSignal.timeout(9000) })
        .then(r => r.ok ? r.json() : null)
        .then(data => trailerID(data?.youtube_id))
        .catch(() => null);
      if (lookups.size >= 160) lookups.delete(lookups.keys().next().value!);
      cached = { until: Date.now() + 30 * 60000, value };
      lookups.set(path, cached);
      value.then(id => { if (!id && lookups.get(path)?.value === value) lookups.delete(path); });
    }
    cached.value.then(id => { if (active) setFallback({path,id}); });
    return () => { active = false; };
  }, [path]);
  return direct || (path && fallback?.path === path ? fallback.id : null);
}

export function TrailerLink({id}: {id: string | null}) {
  return id ? <a target="_blank" rel="noopener noreferrer" href={"https://www.youtube.com/watch?v=" + id}
    className="rounded bg-gray-500/40 px-3 py-2 text-xs font-bold text-white backdrop-blur-md hover:bg-gray-500/60 md:px-4 md:text-sm">Trailer</a> : null;
}

// Virtual series IDs are the anchor episode's stream ID plus one.
// Never request a local preview for a virtual item or a series ID as a movie.
export function streamSample(id?: number) {
  if (!id || !Number.isSafeInteger(id) || id < 1600000002 || id > 2147483647) return;
  return getApiUrl() + "/api/stream/" + (id - id % 2);
}

export function usePreviewSound() {
  const video = useRef<HTMLVideoElement>(null);
  const [active, setActive] = useState(false);
  const [muted, setMuted] = useState(true);
  return {
    props: { videoRef: video, onActive: setActive, onMute: setMuted },
    button: active && <button type="button" onClick={() => {
      const el = video.current;
      if (el) el.muted = !el.muted;
    }} className="rounded bg-gray-500/40 px-3 py-2 text-xs font-bold text-white hover:bg-gray-500/60 md:text-sm">
      {muted ? "Sound on" : "Mute"}
    </button>
  };
}

type PreviewProps = {
  src?: string;
  clip?: boolean;
  videoRef?: React.RefObject<HTMLVideoElement | null>;
  onActive?: (active: boolean) => void;
  onMute?: (muted: boolean) => void;
};

// The banner stays mounted underneath. No player chrome or watch-history events.
export default function StreamPreview({src, clip, videoRef, onActive, onMute}: PreviewProps) {
  const own = useRef<HTMLVideoElement>(null);
  const ref = videoRef || own;
  const [visible, setVisible] = useState(false);
  useEffect(() => {
    const video = ref.current;
    const motion = matchMedia("(prefers-reduced-motion: reduce)");
    if (!video || !src || motion.matches || (navigator as Navigator & {connection?: {saveData?: boolean}}).connection?.saveData) return;
    let inView = false, stopped = false, started = false, seeking = false;
    let start = 0, end = 0;
    let timeout = 0, frame = 0, release = 0;
    const clear = () => {
      window.clearTimeout(timeout);
      window.clearTimeout(release);
      if (frame) video.cancelVideoFrameCallback?.(frame);
      video.pause();
      video.removeAttribute("src");
      video.load();
    };
    const finish = () => {
      if (stopped) return;
      stopped = true;
      video.muted = true;
      video.pause();
      setVisible(false);
      onActive?.(false);
      release = window.setTimeout(clear, 1000);
    };
    const update = () => {
      if (stopped) return;
      if (!inView || document.hidden || motion.matches) {
        if (started) finish();
        return;
      }
      if (started || document.querySelector("video[data-hfx-main]")) return;
      started = true;
      video.muted = true;
      onMute?.(true);
      timeout = window.setTimeout(finish, 12000);
      video.src = src;
      video.load();
    };
    video.onloadedmetadata = () => {
      if (stopped) return;
      const duration = video.duration;
      if (!Number.isFinite(duration) || duration < 1) return finish();
      start = clip ? 0 : Math.min(duration * 0.12, Math.max(0, duration - 13));
      end = Math.min(start + 12, duration);
      if (start > 0) {
        seeking = true;
        video.currentTime = start;
      }
      video.play().catch(finish);
    };
    const reveal = () => {
      if (stopped || seeking || video.paused || video.currentTime < start - 0.1) return;
      window.clearTimeout(timeout);
      setVisible(true);
      onActive?.(true);
      timeout = window.setTimeout(finish, 16000);
    };
    const decoded = () => {
      if (stopped || seeking || video.paused) return;
      if (video.requestVideoFrameCallback) frame = video.requestVideoFrameCallback(reveal);
      else reveal();
    };
    video.onseeked = () => { seeking = false; decoded(); };
    video.onplaying = decoded;
    video.ontimeupdate = () => { if (end && video.currentTime >= end) finish(); };
    video.onvolumechange = () => onMute?.(video.muted);
    video.onerror = video.onended = finish;
    const observer = new IntersectionObserver(([entry]) => {
      inView = entry.intersectionRatio >= 0.35;
      update();
    }, {threshold: [0, 0.35]});
    observer.observe(video);
    document.addEventListener("visibilitychange", update);
    motion.addEventListener("change", update);
    return () => {
      stopped = true;
      observer.disconnect();
      document.removeEventListener("visibilitychange", update);
      motion.removeEventListener("change", update);
      video.onvolumechange = video.onloadedmetadata = video.onseeked = video.onplaying = video.ontimeupdate = video.onerror = video.onended = null;
      clear();
      setVisible(false);
      onActive?.(false);
    };
  }, [src, clip, ref, onActive, onMute]);
  return src ? <video ref={ref} aria-hidden="true" muted playsInline preload="metadata"
    disablePictureInPicture disableRemotePlayback
    className={`pointer-events-none absolute inset-0 h-full w-full object-cover transition-opacity duration-1000 ease-in-out ${visible ? "opacity-100" : "opacity-0"}`} /> : null;
}
