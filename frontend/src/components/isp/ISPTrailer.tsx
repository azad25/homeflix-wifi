"use client";

import { useEffect, useRef, useState } from "react";
import { Volume2, VolumeX } from "lucide-react";
import { getApiUrl } from "@/lib/api";
import { loadYouTubeAPI } from "@/lib/youtube";

export function trailerID(key?: string | null) {
  return key && /^[\w-]{11}$/.test(key) ? key : null;
}

// Only resolve verified matches, after a detail visit or an intentional hover.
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

type Player = {
  playVideo(): void;
  pauseVideo(): void;
  mute(): void;
  unMute(): void;
  isMuted(): boolean;
  getVolume(): number;
  setVolume(level: number): void;
  getIframe(): HTMLIFrameElement;
  destroy(): void;
};

// Keep native YouTube controls available even when scripted playback is denied.
export default function ISPTrailer({ videoId, title, preview = false }: { videoId: string; title: string; preview?: boolean }) {
  const host = useRef<HTMLDivElement>(null);
  const player = useRef<Player | null>(null);
  const [ready, setReady] = useState(false);
  const [failed, setFailed] = useState(false);
  const [audible, setAudible] = useState(false);
  const [blocked, setBlocked] = useState(false);

  useEffect(() => {
    const node = host.current;
    if (!node || failed) return;
    let disposed = false, visible = false, started = false, playing = false;
    let instance: Player | undefined;
    let resume = false;
    let sync: number | undefined;
    const fail = () => { if (!disposed) setFailed(true); };
    const timeout = window.setTimeout(fail, 18000);
    const update = () => {
      const p = player.current;
      if (!p || disposed) return;
      if (document.hidden || !visible) {
        if (playing) { resume = true; p.pauseVideo(); }
        return;
      }
      if (resume) { resume = false; p.mute(); p.playVideo(); return; }
      if (!started) {
        started = true;
        if (!window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
          p.mute();
          p.playVideo();
        }
      }
    };
    const observer = new IntersectionObserver(([entry]) => {
      visible = entry.intersectionRatio >= 0.5;
      update();
    }, { threshold: [0, 0.5] });
    observer.observe(node);
    document.addEventListener("visibilitychange", update);
    loadYouTubeAPI().then(YT => {
      if (disposed) return;
      const target = document.createElement("div");
      node.replaceChildren(target);
      instance = new YT.Player(target, {
        videoId, width: "100%", height: "100%",
        playerVars: { controls: 1, playsinline: 1, start: preview ? 12 : 0, mute: 1, autoplay: 0, rel: 0, origin: window.location.origin },
        events: {
          onReady: ({ target: p }: {target: Player}) => {
            if (disposed) return;
            window.clearTimeout(timeout);
            player.current = p;
            p.getIframe().allow = "autoplay; encrypted-media; fullscreen; picture-in-picture";
            p.getIframe().title = title + " trailer";
            setReady(true);
            update();
            // The iframe also has its own volume control.
            sync = window.setInterval(() => {
              if (!document.hidden && visible) setAudible(playing && !p.isMuted() && p.getVolume() > 0);
            }, 500);
          },
          onStateChange: ({data}: {data: number}) => {
            if (disposed) return;
            playing = data === 1;
            if (playing) {
              started = true;
              setBlocked(false);
              update();
            } else setAudible(false);
          },
          onAutoplayBlocked: () => { if (!disposed) setBlocked(true); },
          onError: fail,
        }
      });
    }).catch(fail);
    return () => {
      disposed = true;
      observer.disconnect();
      document.removeEventListener("visibilitychange", update);
      window.clearInterval(sync);
      window.clearTimeout(timeout);
      player.current = null;
      instance?.destroy();
      node.replaceChildren();
    };
  }, [videoId, title, failed, preview]);

  function sound() {
    const p = player.current;
    if (!p) return;
    if (audible) {
      p.mute();
      setAudible(false);
      return;
    }
    // Keep both calls synchronous with the tap for mobile Safari and Chrome.
    if (p.getVolume() === 0) p.setVolume(65);
    p.unMute();
    p.playVideo();
  }

  return <div data-hfx-hero={preview ? undefined : true} className="relative z-[21] mx-auto w-full max-w-[min(100%,134svh)] text-white">
    {!failed && <div ref={host} className={`aspect-video min-h-[200px] w-full transition-opacity duration-500 motion-reduce:transition-none ${ready ? "opacity-100" : "opacity-0"}`} />}
    {!preview && <div className="flex min-h-14 flex-wrap items-center justify-between gap-2 px-4 py-1">
      <span role="status" className="text-sm">{failed ? "Trailer unavailable here" : blocked ? "Tap play inside the video if needed" : "Trailer"}</span>
      {failed ? <a href={"https://www.youtube.com/watch?v=" + videoId} target="_blank" rel="noopener noreferrer" className="underline">Watch on YouTube</a> :
        <button type="button" disabled={!ready} onClick={sound} className="inline-flex min-h-11 items-center gap-2 rounded-full bg-white px-4 text-sm font-semibold text-black disabled:opacity-50">
          {audible ? <VolumeX size={18}/> : <Volume2 size={18}/>}
          {audible ? "Mute" : "Play with sound"}
        </button>}
    </div>}
  </div>;
}
