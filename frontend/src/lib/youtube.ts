// Shared YouTube IFrame API loader.
//
// Several components used to assign window.onYouTubeIframeAPIReady directly,
// clobbering each other's callback so whichever mounted last "won" and the
// others never got a ready signal. This loader resolves a single shared
// promise and chains any callback that was already installed.

import { withPrivacyHost } from "@/lib/privacy";

declare global {
  interface Window {
    YT: any;
    onYouTubeIframeAPIReady: () => void;
  }
}

let ytPromise: Promise<any> | null = null;

// ---------------------------------------------------------------------------
// Audio focus: only ONE trailer may be audible at a time.
//
// Home and Library show several trailer players at once (hero slider, video
// widgets, hover previews...), each autoplaying with sound. Every YT.Player is
// wrapped once here, whichever component creates it:
// - when a player starts playing unmuted, or is unmuted, all others are muted;
// - a player scrolled mostly out of view is muted, and gets its sound back
//   when it is scrolled into view again (if it was audible before).
//
// Trailer zones: a page can mark its secondary trailers with
// [data-hfx-trailer] and its hero with [data-hfx-hero] (Home does). Inside a
// trailer zone, outside the hero:
// - a trailer always plays muted, even when it (or its sound button) tries
//   to unmute it: on Home only the hero is ever audible;
// - it never gets its sound back on scroll (only the hero does);
// - it plays only while it is on screen: it is paused when scrolled away and
//   starts again (muted) when scrolled back to.
// ---------------------------------------------------------------------------
const players = new Set<any>();
const autoMuted = new WeakSet<any>();
let observer: IntersectionObserver | null = null;
const byFrame = new WeakMap<Element, any>();

/** Share of a trailer that must be on screen for it to play. */
const TRAILER_VISIBLE = 0.35;
const autoPaused = new WeakSet<object>();
const ratioOf = new WeakMap<Element, number>();
const watchedMedia = new Set<HTMLMediaElement>();

function inHero(el?: Element | null): boolean {
  return !!el && typeof el.closest === "function" && !!el.closest("[data-hfx-hero]");
}

function inTrailerZone(el?: Element | null): boolean {
  if (!el || typeof el.closest !== "function") return false;
  return !!el.closest("[data-hfx-trailer]") && !el.closest("[data-hfx-hero]");
}

function safe<T>(fn: () => T): T | undefined {
  try {
    return fn();
  } catch {
    return undefined;
  }
}

function silenceOthers(owner: any) {
  if (owner && players.has(owner) && mainPlaying()) {
    safe(() => owner.mute()); // a trailer never talks over the full player
    autoMuted.add(owner);
    return;
  }
  players.forEach((p) => {
    if (p === owner) return;
    if (safe(() => p.isMuted?.()) === false) {
      safe(() => p.mute());
      autoMuted.add(p);
    }
  });
  silenceMedia(owner);
}

// The same rule for <video>/<audio> elements: hover previews in the rows
// (Latest Releases, genre rows…), Coming Soon trailers, etc. They unmute
// themselves once loaded, which used to leave the hero trailer and a row's
// preview both playing with sound. The full player (data-hfx-main) is never
// muted by a trailer; when it plays, every trailer goes quiet.
const isMain = (el: Element) => !!el.closest?.("[data-hfx-main]") || el.hasAttribute("data-hfx-main");
const audible = (m: HTMLMediaElement) => !m.paused && !m.muted && m.volume > 0;

function silenceMedia(owner: any) {
  if (typeof document === "undefined") return;
  document.querySelectorAll<HTMLMediaElement>("video, audio").forEach((m) => {
    if (m === owner || isMain(m) || !audible(m)) return;
    m.muted = true;
  });
}

function watchMedia(m: HTMLMediaElement) {
  if (watchedMedia.has(m)) return;
  const io = visibilityObserver();
  if (!io) return;
  watchedMedia.add(m);
  io.observe(m);
}

function mediaTookFocus(e: Event) {
  const m = e.target as HTMLMediaElement;
  if (!(m instanceof HTMLMediaElement)) return;
  if (!isMain(m) && inHero(m)) watchMedia(m); // muted while scrolled away
  if (!isMain(m) && inTrailerZone(m)) {
    watchMedia(m);
    // Started while scrolled away: wait until it's on screen.
    const ratio = ratioOf.get(m);
    if (e.type !== "volumechange" && ratio !== undefined && ratio < TRAILER_VISIBLE && !m.paused) {
      m.muted = true;
      m.pause();
      autoPaused.add(m);
      return;
    }
    // A secondary trailer never plays with sound.
    if (audible(m)) {
      m.muted = true;
      return;
    }
  }
  if (!audible(m)) return;
  if (!isMain(m) && mainPlaying()) {
    m.muted = true; // the full player keeps the sound
    return;
  }
  silenceOthers(m);
}

function mainPlaying() {
  const v = document.querySelector<HTMLVideoElement>("video[data-hfx-main]");
  return !!v && !v.paused;
}

if (typeof document !== "undefined") {
  document.addEventListener("play", mediaTookFocus, true);
  document.addEventListener("playing", mediaTookFocus, true);
  document.addEventListener("volumechange", mediaTookFocus, true);
}

// Hero <video>: muted while scrolled mostly away, sound back when it returns.
// Trailer-zone <video>/<audio>: play on screen (muted), pause when away.
function mediaVisibility(m: HTMLMediaElement, ratio: number) {
  if (!m.isConnected || isMain(m)) return;
  if (inHero(m)) {
    if (ratio < TRAILER_VISIBLE) {
      if (audible(m)) {
        m.muted = true;
        autoMuted.add(m);
      }
    } else if (ratio >= 0.6 && autoMuted.has(m)) {
      autoMuted.delete(m);
      if (!m.paused && !mainPlaying()) m.muted = false; // volumechange hands it the focus
    }
    return;
  }
  if (!inTrailerZone(m)) return;
  if (ratio < TRAILER_VISIBLE) {
    m.muted = true;
    if (!m.paused) {
      m.pause();
      autoPaused.add(m);
    }
  } else if (autoPaused.has(m)) {
    autoPaused.delete(m);
    m.muted = true;
    m.play().catch(() => undefined);
  }
}

function visibilityObserver(): IntersectionObserver | null {
  if (observer || typeof IntersectionObserver === "undefined") return observer;
  observer = new IntersectionObserver(
    (entries) => {
      for (const e of entries) {
        ratioOf.set(e.target, e.intersectionRatio);
        if (e.target instanceof HTMLMediaElement) {
          mediaVisibility(e.target, e.intersectionRatio);
          continue;
        }
        const p = byFrame.get(e.target);
        if (!p || !players.has(p)) continue;
        const state = safe(() => p.getPlayerState?.());
        const playing = state === 1;
        if (inTrailerZone(e.target)) {
          // Secondary trailer: muted, and only playing while on screen.
          if (e.intersectionRatio < TRAILER_VISIBLE) {
            safe(() => p.mute());
            if (state === 1 || state === 3) {
              safe(() => p.pauseVideo());
              autoPaused.add(p);
            }
          } else if (autoPaused.has(p)) {
            autoPaused.delete(p);
            safe(() => p.mute());
            safe(() => p.playVideo());
          }
          continue;
        }
        if (e.intersectionRatio < 0.35) {
          if (safe(() => p.isMuted?.()) === false) {
            safe(() => p.mute());
            autoMuted.add(p);
          }
        } else if (e.intersectionRatio >= 0.6 && autoMuted.has(p) && playing) {
          autoMuted.delete(p);
          silenceOthers(p);
          safe(() => p.unMute());
        }
      }
    },
    { threshold: [0, 0.35, 0.6, 1] }
  );
  return observer;
}

function installAudioFocus(YT: any) {
  if (!YT?.Player || YT.Player.__hfxAudioFocus) return;
  const Original = YT.Player;
  function Player(this: any, el: any, opts: any = {}) {
    const events = { ...(opts.events || {}) };
    const userReady = events.onReady;
    const userState = events.onStateChange;
    let self: any = null;
    events.onReady = (e: any) => {
      const p = e.target;
      // Unmuting through the component's own toggle takes the focus too.
      const unMute = p.unMute?.bind(p);
      if (unMute && !p.__hfxWrapped) {
        p.__hfxWrapped = true;
        p.unMute = () => {
          // A secondary trailer never gets sound.
          if (inTrailerZone(safe(() => p.getIframe?.()))) {
            safe(() => p.mute());
            return;
          }
          silenceOthers(p);
          // While the full player plays, silenceOthers() has just muted this
          // trailer: don't unmute it straight back behind the player.
          if (mainPlaying()) return;
          autoMuted.delete(p);
          return unMute();
        };
      }
      const frame = safe(() => p.getIframe?.());
      if (frame) {
        byFrame.set(frame, p);
        visibilityObserver()?.observe(frame);
        if (inTrailerZone(frame)) safe(() => p.mute());
      }
      userReady?.(e);
    };
    events.onStateChange = (e: any) => {
      const p = e.target;
      if (e.data === 1) {
        let quiet = false;
        const frame = safe(() => p.getIframe?.());
        if (inTrailerZone(frame)) {
          safe(() => p.mute());
          quiet = true;
          // Started while scrolled away: wait until it's on screen.
          const ratio = frame ? ratioOf.get(frame) : undefined;
          if (ratio !== undefined && ratio < TRAILER_VISIBLE) {
            safe(() => p.mute());
            safe(() => p.pauseVideo());
            autoPaused.add(p);
            quiet = true;
          }
        }
        if (!quiet && safe(() => p.isMuted?.()) === false) silenceOthers(p);
      }
      userState?.(e);
    };
    // Privacy guard: youtube-nocookie.com unless switched off in Settings.
    self = new Original(el, withPrivacyHost({ ...opts, events }));
    players.add(self);
    const destroy = self.destroy?.bind(self);
    self.destroy = () => {
      players.delete(self);
      const frame = safe(() => self.getIframe?.());
      if (frame) observer?.unobserve(frame);
      return destroy?.();
    };
    return self;
  }
  Player.prototype = Original.prototype;
  (Player as any).__hfxAudioFocus = true;
  YT.Player = Player;
}

// Players whose iframe left the page without destroy() (component unmounted).
if (typeof window !== "undefined") {
  setInterval(() => {
    players.forEach((p) => {
      const frame = safe(() => p.getIframe?.());
      if (!frame || !frame.isConnected) {
        safe(() => p.stopVideo?.());
        players.delete(p);
        if (frame) observer?.unobserve(frame);
      }
    });
    watchedMedia.forEach((m) => {
      if (!m.isConnected) {
        observer?.unobserve(m);
        watchedMedia.delete(m);
      }
    });
  }, 3000);
}

/** Mute every trailer on the page (e.g. when a video pop-up opens). */
export function muteAllTrailers() {
  silenceOthers(null);
}

export function loadYouTubeAPI(): Promise<any> {
  if (typeof window === "undefined") return Promise.reject(new Error("no window"));
  if (window.YT && window.YT.Player) {
    installAudioFocus(window.YT);
    return Promise.resolve(window.YT);
  }
  if (ytPromise) return ytPromise;

  ytPromise = new Promise((resolve, reject) => {
    const previous = window.onYouTubeIframeAPIReady;
    window.onYouTubeIframeAPIReady = () => {
      try {
        previous?.();
      } catch (e) {
        console.warn("Previous onYouTubeIframeAPIReady handler failed:", e);
      }
      installAudioFocus(window.YT);
      resolve(window.YT);
    };

    // Another component may already have injected the script; poll as a
    // fallback in case its ready event fired before we hooked in.
    const poll = setInterval(() => {
      if (window.YT && window.YT.Player) {
        clearInterval(poll);
        installAudioFocus(window.YT);
        resolve(window.YT);
      }
    }, 200);
    setTimeout(() => {
      clearInterval(poll);
      if (!(window.YT && window.YT.Player)) {
        ytPromise = null; // allow a retry later
        reject(new Error("YouTube IFrame API failed to load"));
      }
    }, 15000);

    if (!document.querySelector('script[src*="youtube.com/iframe_api"]')) {
      const tag = document.createElement("script");
      tag.src = "https://www.youtube.com/iframe_api";
      tag.async = true;
      document.head.appendChild(tag);
    }
  });

  return ytPromise;
}

export const YT_STATE = {
  UNSTARTED: -1,
  ENDED: 0,
  PLAYING: 1,
  PAUSED: 2,
  BUFFERING: 3,
  CUED: 5,
} as const;

export const extractYouTubeKey = (url?: string | null): string | null => {
  if (!url) return null;
  const patterns = [
    /(?:youtube(?:-nocookie)?\.com\/(?:watch\?v=|embed\/|shorts\/)|youtu\.be\/)([a-zA-Z0-9_-]{11})/,
    /^([a-zA-Z0-9_-]{11})$/,
  ];
  for (const pattern of patterns) {
    const match = url.match(pattern);
    if (match) return match[1];
  }
  return null;
};
