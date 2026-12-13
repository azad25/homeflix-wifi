"use client";

import { useEffect, useRef, useState } from "react";
import { Volume2, VolumeX } from "lucide-react";
import { loadYouTubeAPI } from "@/lib/youtube";

export function trailerID(key?: string | null) {
  return key && /^[\w-]{11}$/.test(key) ? key : null;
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
export default function ISPTrailer({ videoId, title }: { videoId: string; title: string }) {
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
    let sync: number | undefined;
    const fail = () => { if (!disposed) setFailed(true); };
    const timeout = window.setTimeout(fail, 18000);
    const update = () => {
      const p = player.current;
      if (!p || disposed) return;
      if (document.hidden || !visible) {
        if (playing) p.pauseVideo();
        return;
      }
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
        playerVars: { controls: 1, playsinline: 1, autoplay: 0, rel: 0, origin: window.location.origin },
        events: {
          onReady: ({ target: p }: {target: Player}) => {
            if (disposed) return;
            window.clearTimeout(timeout);
            player.current = p;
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
  }, [videoId, title, failed]);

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

  return <div data-hfx-hero className="relative z-[21] mx-auto w-full max-w-[min(100%,96svh)] text-white">
    {!failed && <div ref={host} className={`aspect-video min-h-[200px] w-full transition-opacity duration-500 motion-reduce:transition-none ${ready ? "opacity-100" : "opacity-0"}`} />}
    <div className="flex min-h-14 flex-wrap items-center justify-between gap-2 px-4 py-1">
      <span role="status" className="text-sm">{failed ? "Trailer unavailable here" : blocked ? "Tap play inside the video if needed" : "Trailer"}</span>
      {failed ? <a href={"https://www.youtube.com/watch?v=" + videoId} target="_blank" rel="noopener noreferrer" className="underline">Watch on YouTube</a> :
        <button type="button" disabled={!ready} onClick={sound} className="inline-flex min-h-11 items-center gap-2 rounded-full bg-white px-4 text-sm font-semibold text-black disabled:opacity-50">
          {audible ? <VolumeX size={18}/> : <Volume2 size={18}/>}
          {audible ? "Mute" : "Play with sound"}
        </button>}
    </div>
  </div>;
}
