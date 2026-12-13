"use client";

import { useEffect, useRef, useState } from "react";
import { loadYouTubeAPI, YT_STATE } from "@/lib/youtube";

// Keep a ready player mounted even when autoplay is blocked. The Play tap
// must reach playVideo synchronously, while the browser grants activation.
export function useTMDBTrailer(id: string | null) {
  const host = useRef<HTMLDivElement>(null);
  const actions = useRef<{ playPause(): void; sound(): void } | null>(null);
  const [playing, setPlaying] = useState(false);
  const [muted, setMuted] = useState(true);
  const [ready, setReady] = useState(false);
  const [failed, setFailed] = useState(false);
  const [retry, setRetry] = useState(0);

  useEffect(() => {
    const el = host.current;
    setPlaying(false);
    setReady(false);
    setFailed(false);
    setMuted(true);
    if (!id || !el) return;
    let disposed = false;
    let player: any;
    let active = false;
    let visible = false;
    let wantsPlayback = !matchMedia("(prefers-reduced-motion: reduce)").matches &&
      !(navigator as Navigator & {connection?: {saveData?: boolean}}).connection?.saveData;
    let quiet = matchMedia("(pointer: coarse)").matches || navigator.maxTouchPoints > 0;
    const show = (value: boolean) => {
      active = value;
      setPlaying(value);
    };
    const fail = () => {
      if (disposed) return;
      wantsPlayback = false;
      show(false);
      setFailed(true);
      setReady(false);
      actions.current = null;
      player?.destroy?.();
      player = null;
    };
    const update = () => {
      if (!actions.current || disposed) return;
      if (!visible || document.hidden) {
        show(false);
        player.pauseVideo();
      } else if (wantsPlayback) {
        player.playVideo();
      }
    };
    const observer = new IntersectionObserver(([entry]) => {
      visible = entry.intersectionRatio >= 0.25;
      update();
    }, {threshold: [0, 0.25]});
    observer.observe(el);
    document.addEventListener("visibilitychange", update);
    const timeout = window.setTimeout(fail, 18000);
    loadYouTubeAPI().then(YT => {
      if (disposed) return;
      const target = document.createElement("div");
      el.replaceChildren(target);
      player = new YT.Player(target, {
        videoId: id, width: "100%", height: "100%",
        playerVars: {
          autoplay: 0, playsinline: 1, mute: quiet ? 1 : 0, controls: 0,
          disablekb: 1, fs: 0, rel: 0, start: 5, origin: window.location.origin,
          loop: 1, playlist: id,
        },
        events: {
          onReady: () => {
            if (disposed || !player) return;
            window.clearTimeout(timeout);
            const sound = (mute: boolean) => {
              quiet = mute;
              if (mute) player.mute();
              else player.unMute();
              setMuted(mute);
            };
            sound(quiet);
            actions.current = {
              playPause() {
                wantsPlayback = !active;
                if (active) {
                  show(false);
                  player.pauseVideo();
                } else player.playVideo();
              },
              sound() { sound(!quiet); },
            };
            setReady(true);
            update();
          },
          onStateChange: ({data}: {data:number}) => {
            if (disposed || !player) return;
            if (data === YT_STATE.PLAYING) {
              if (document.hidden || !visible || !wantsPlayback) {
                player.pauseVideo();
                return;
              }
              quiet = player.isMuted();
              setMuted(quiet);
              show(true);
            } else if (data === YT_STATE.PAUSED || data === YT_STATE.ENDED) {
              show(false);
            }
          },
          onAutoplayBlocked: () => {
            if (disposed || !player || !wantsPlayback) return;
            show(false);
            if (quiet) {
              wantsPlayback = false;
              return;
            }
            quiet = true;
            setMuted(true);
            player.mute();
            update();
          },
          onError: fail,
        },
      });
    }).catch(fail);
    return () => {
      disposed = true;
      window.clearTimeout(timeout);
      observer.disconnect();
      document.removeEventListener("visibilitychange", update);
      actions.current = null;
      player?.destroy?.();
      el.replaceChildren();
    };
  }, [id, retry]);

  return {
    host, playing, muted, ready, failed,
    playPause: () => failed ? setRetry(n => n + 1) : actions.current?.playPause(),
    sound: () => actions.current?.sound(),
  };
}
