"use client";

import { Volume2, VolumeX } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { loadYouTubeAPI, YT_STATE } from "@/lib/youtube";
import { getApiUrl } from "@/lib/api";


export function trailerID(key?: string | null) {
  return key && /^[\w-]{11}$/.test(key) ? key : null;
}

// Only resolve verified matches, on detail pages or after hover intent.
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
  return direct || (!path ? null : fallback?.path === path ? fallback.id : undefined);
}

export function TrailerLink({id}: {id: string | null | undefined}) {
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
  const soundRef = useRef<((mute: boolean) => void) | null>(null);
  const [active, setActive] = useState(false);
  const [muted, setMuted] = useState(false);
  const userMuted = useRef(false);
  useEffect(() => {
    if (!active || !muted || userMuted.current) return;
    const unlock = (event: Event) => {
      if (document.hidden || document.querySelector("[data-hfx-main]") || userMuted.current) return;
      if (event.target instanceof Element && event.target.closest("[data-preview-sound]")) return;
      if (soundRef.current) soundRef.current(false);
      else if (video.current && !video.current.paused) video.current.muted = false;
    };
    window.addEventListener("pointerdown", unlock, true);
    window.addEventListener("keydown", unlock, true);
    return () => {
      window.removeEventListener("pointerdown", unlock, true);
      window.removeEventListener("keydown", unlock, true);
    };
  }, [active, muted]);
  const label = muted ? "Unmute" : "Mute";
  return {
    props: { userMuted, soundRef, videoRef: video, onActive: setActive, onMute: setMuted },
    button: active && <button data-preview-sound type="button" title={label} aria-label={label} onClick={() => {
      userMuted.current = !muted;
      if (soundRef.current) return soundRef.current(!muted);
      const el = video.current;
      if (el) el.muted = !el.muted;
    }} className="flex h-10 w-10 items-center justify-center rounded-full border border-white/30 bg-black/40 text-white shadow-lg backdrop-blur-md transition-all duration-200 hover:scale-110 hover:bg-black/60">
      {muted ? <VolumeX className="h-4 w-4"/> : <Volume2 className="h-4 w-4"/>}
    </button>
  };
}

type PreviewProps = {
  src?: string;
  clip?: boolean;
  userMuted?: React.RefObject<boolean>;
  soundRef?: React.RefObject<((mute: boolean) => void) | null>;
  videoRef?: React.RefObject<HTMLVideoElement | null>;
  onActive?: (active: boolean) => void;
  onMute?: (muted: boolean) => void;
};

// The banner stays mounted underneath. No player chrome or watch-history events.
function NativePreview({src, clip, userMuted, videoRef, onActive, onMute}: PreviewProps) {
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
      video.muted = userMuted?.current ?? true;
      onMute?.(video.muted);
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
      video.play().catch(error => {
        if (stopped) return;
        if (error?.name !== "NotAllowedError" || video.muted) return finish();
        video.muted = true;
        onMute?.(true);
        video.play().catch(finish);
      });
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
  }, [src, clip, userMuted, ref, onActive, onMute]);
  return src ? <video ref={ref} aria-hidden="true" muted={!userMuted} playsInline preload="metadata"
    disablePictureInPicture disableRemotePlayback
    className={`pointer-events-none absolute inset-0 h-full w-full object-cover transition-opacity duration-1000 ease-in-out ${visible ? "opacity-100" : "opacity-0"}`} /> : null;
}

// undefined means the verified TMDB lookup is pending. Don't open a second
// connection to a full movie while its trailer is still being resolved.
// hero: the preview fills a title page's background. On phones its YouTube
// trailer is zoomed and cropped the same way the local title pages size their
// trailer (120vw x 120vh, at least 200vh wide and 70vw tall, centred), so it
// fills the tall screen instead of sitting letterboxed. Desktop is unchanged.
export default function StreamPreview({trailer, hero, ...native}: PreviewProps & {trailer: string | null | undefined; hero?: boolean}) {
  const [failed, setFailed] = useState<string>();
  if (trailer === undefined) return null;
  if (!trailer || failed === trailer) return <NativePreview {...native}/>;
  return <TrailerBackground key={trailer} id={trailer} onFailure={setFailed} hero={hero}
    userMuted={native.userMuted} soundRef={native.soundRef} onMute={native.onMute} onActive={native.onActive}/>;
}

const heroFrame = "overflow-hidden md:[&>iframe]:h-full md:[&>iframe]:w-full max-md:[&>iframe]:absolute max-md:[&>iframe]:left-1/2 max-md:[&>iframe]:top-1/2 max-md:[&>iframe]:-translate-x-1/2 max-md:[&>iframe]:-translate-y-1/2 max-md:[&>iframe]:h-[120vh] max-md:[&>iframe]:w-[120vw] max-md:[&>iframe]:min-h-[70vw] max-md:[&>iframe]:min-w-[200vh] max-md:[&>iframe]:max-w-none";

function TrailerBackground({id, onFailure, hero, userMuted, soundRef, onMute, onActive}: PreviewProps & {
  id: string; onFailure: (id: string) => void; hero?: boolean;
}) {
  const host = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState(false);
  useEffect(() => {
    const el = host.current;
    const motion = matchMedia("(prefers-reduced-motion: reduce)");
    if (!el || motion.matches || (navigator as Navigator & {connection?: {saveData?: boolean}}).connection?.saveData) return;
    let player: any;
    let started = false, stopped = false, playing = false, inView = false;
    let startMuted = userMuted?.current ?? true;
    let timer = 0, release = 0;
    const destroy = () => {
      window.clearTimeout(timer);
      window.clearTimeout(release);
      try { player?.destroy(); } catch { /* player may still be initializing */ }
      player = null;
      el.replaceChildren();
    };
    const stop = (failed = false) => {
      if (stopped) return;
      stopped = true;
      window.clearTimeout(timer);
      if (soundRef) soundRef.current = null;
      onActive?.(false);
      setVisible(false);
      try { player?.mute?.(); player?.pauseVideo?.(); } catch { /* API unavailable */ }
      if (failed) {
        destroy();
        onFailure(id);
      } else release = window.setTimeout(destroy, 1000);
    };
    const fail = () => stop(true);
    const update = () => {
      if (stopped) return;
      if (!inView || document.hidden || motion.matches || document.querySelector("[data-hfx-main]")) {
        if (started) stop();
        return;
      }
      if (started) return;
      started = true;
      timer = window.setTimeout(fail, 8500);
      loadYouTubeAPI().then(YT => {
        if (stopped) return;
        const target = document.createElement("div");
        el.appendChild(target);
        player = new YT.Player(target, {
          videoId: id, width: "100%", height: "100%",
          playerVars: {
            autoplay: 0, mute: startMuted ? 1 : 0, controls: 0, disablekb: 1, fs: 0, playsinline: 1,
            rel: 0, start: 10, origin: window.location.origin,
          },
          events: {
            onReady: ({target}: any) => {
              if (stopped) return;
              if (startMuted) target.mute();
              else target.unMute();
              onMute?.(startMuted);
              target.playVideo();
            },
            onStateChange: ({data, target}: any) => {
              if (stopped) return;
              if (data === YT_STATE.PLAYING) {
                window.clearTimeout(timer);
                playing = true;
                onMute?.(target.isMuted());
                if (soundRef) soundRef.current = mute => {
                  if (mute) target.mute();
                  else target.unMute();
                  onMute?.(mute);
                };
                setVisible(true);
                onActive?.(true);
              } else if (data === YT_STATE.ENDED) stop(!playing);
              else if (playing && data === YT_STATE.BUFFERING) {
                window.clearTimeout(timer);
                timer = window.setTimeout(fail, 6000);
              } else if (playing && data === YT_STATE.PAUSED) stop();
            },
            onError: fail,
            onAutoplayBlocked: ({target}: any) => {
              if (stopped || playing) return;
              if (startMuted) return fail();
              startMuted = true;
              target.mute();
              onMute?.(true);
              target.playVideo();
            },
          },
        });
      }).catch(fail);
    };
    const observer = new IntersectionObserver(([entry]) => {
      inView = entry.intersectionRatio >= 0.35;
      update();
    }, {threshold: [0, 0.35]});
    observer.observe(el);
    document.addEventListener("visibilitychange", update);
    motion.addEventListener("change", update);
    return () => {
      stopped = true;
      observer.disconnect();
      document.removeEventListener("visibilitychange", update);
      motion.removeEventListener("change", update);
      if (soundRef) soundRef.current = null;
      onActive?.(false);
      destroy();
    };
  }, [id, onFailure, userMuted, soundRef, onMute, onActive]);

  return <div aria-hidden="true" ref={host}
    className={`pointer-events-none absolute inset-0 h-full w-full transition-opacity duration-1000 ease-in-out ${hero ? heroFrame : "[&>iframe]:h-full [&>iframe]:w-full"} ${visible ? "opacity-100" : "opacity-0"}`} />;
}
