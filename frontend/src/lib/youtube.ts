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
// A title page marks its rows with [data-hfx-trailer="user"]: the same rules,
// except that the user's own tap on a row trailer's sound button is honoured.
// The hero goes quiet while that trailer talks and gets its sound back once
// that trailer is muted again or closed.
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
/** Zone trailers the user unmuted with their own sound button. */
const userSound = new WeakSet<any>();
/** Media we muted ourselves, so its volumechange isn't read as the user's. */
const silencing = new WeakSet<HTMLMediaElement>();

function inHero(el?: Element | null): boolean {
  return !!el && typeof el.closest === "function" && !!el.closest("[data-hfx-hero]");
}

function inTrailerZone(el?: Element | null): boolean {
  if (!el || typeof el.closest !== "function") return false;
  return !!el.closest("[data-hfx-trailer]") && !el.closest("[data-hfx-hero]");
}

// The last press on a trailer's own sound button ([data-hfx-sound]).
let soundTap = 0;
if (typeof document !== "undefined") {
  const tap = (e: Event) => {
    const t = e.target as Element | null;
    if (t && typeof t.closest === "function" && t.closest("[data-hfx-sound]")) soundTap = Date.now();
  };
  document.addEventListener("pointerdown", tap, true);
  document.addEventListener("keydown", tap, true);
}
const userTap = () => Date.now() - soundTap < 1500;

/** A zone where the user's own unmute is honoured (title pages). */
function userZone(el?: Element | null): boolean {
  return inTrailerZone(el) && el!.closest("[data-hfx-trailer]")?.getAttribute("data-hfx-trailer") === "user";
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
    silencing.add(m);
    m.muted = true;
    if (inHero(m)) autoMuted.add(m);
  });
}

// When the trailer the user chose to hear goes quiet (muted again, closed),
// the hero that we muted for it gets its sound back, if it's on screen.
function restoreHero() {
  if (typeof document === "undefined" || mainPlaying()) return;
  let busy = false;
  players.forEach((p) => {
    const frame = safe(() => p.getIframe?.());
    if (!inHero(frame) && safe(() => p.isMuted?.()) === false && safe(() => p.getPlayerState?.()) === 1) busy = true;
  });
  document.querySelectorAll<HTMLMediaElement>("video, audio").forEach((m) => {
    if (!inHero(m) && !isMain(m) && audible(m)) busy = true;
  });
  if (busy) return;
  players.forEach((p) => {
    const frame = safe(() => p.getIframe?.());
    if (!autoMuted.has(p) || !inHero(frame) || (ratioOf.get(frame) ?? 1) < 0.6) return;
    if (safe(() => p.getPlayerState?.()) !== 1) return;
    autoMuted.delete(p);
    safe(() => p.unMute());
  });
  document.querySelectorAll<HTMLMediaElement>("video, audio").forEach((m) => {
    if (!autoMuted.has(m) || !inHero(m) || m.paused || (ratioOf.get(m) ?? 1) < 0.6) return;
    autoMuted.delete(m);
    m.muted = false;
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
  if (e.type === "volumechange" && m.muted) {
    // Muted by us: keep it marked for restoreHero(). Muted by the user: theirs.
    if (silencing.has(m)) silencing.delete(m);
    else autoMuted.delete(m);
  }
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
        silencing.add(m);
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

// ---------------------------------------------------------------------------
// Plain background video.
//
// Every player made with controls: 0 is a background player (hero, rows,
// hover trailers, widgets, notifications...). It must look like our own video,
// never like YouTube:
// - no captions (even when the viewer's YouTube settings turn them on), no
//   annotations or cards, no related videos;
// - the frame is only visible while it plays: unstarted, paused, cued or
//   ended frames (YouTube's title, play button, "More videos" overlay, end
//   screen) are hidden, so whatever the page shows behind it shows instead;
// - it never reaches YouTube's end screen: END_GUARD_S seconds before the end
//   a looping player starts again, any other gets its "ended" event then and
//   is paused out of sight;
// - clicks pass through the frame to the page, so YouTube's own UI can't open.
// ---------------------------------------------------------------------------
const PLAIN_VARS = { controls: 0, cc_load_policy: 0, iv_load_policy: 3, rel: 0, modestbranding: 1, playsinline: 1, disablekb: 1, fs: 0 };
/** Seconds before the end at which a background trailer counts as finished. */
export const END_GUARD_S = 5;
const background = new WeakSet<any>();
const guardEnded = new WeakSet<any>();
const guardPaused = new WeakSet<any>();
const played = new WeakSet<any>();
const plainInfo = new WeakMap<any, { loop: boolean; start: number; onState?: (e: any) => void }>();

function captionsOff(p: any) {
  safe(() => p.unloadModule?.("captions"));
  safe(() => p.unloadModule?.("cc"));
  safe(() => p.setOption?.("captions", "track", {}));
}

function showFrame(frame: HTMLElement | null | undefined, on: boolean) {
  if (!frame) return;
  frame.style.pointerEvents = "none";
  if (!frame.style.transition) frame.style.transition = "opacity 0.4s ease";
  frame.style.opacity = on ? "" : "0";
}

function plainVisibility(p: any, state?: number) {
  const s = state ?? safe(() => p.getPlayerState?.());
  const on = !guardEnded.has(p) && (s === 1 || (s === 3 && played.has(p)));
  showFrame(safe(() => p.getIframe?.()), on);
}

/** Runs every half second for each background player. */
function guardEnd(p: any) {
  const info = plainInfo.get(p);
  if (!info) return;
  const state = safe(() => p.getPlayerState?.());
  const dur = Number(safe(() => p.getDuration?.())) || 0;
  const t = Number(safe(() => p.getCurrentTime?.())) || 0;
  const near = dur > END_GUARD_S * 3 && t >= dur - END_GUARD_S;
  if (!near) guardEnded.delete(p);
  if (state === 1 && near && !guardEnded.has(p)) {
    if (info.loop) {
      safe(() => p.seekTo(Math.min(info.start, Math.max(0, dur - END_GUARD_S * 3)), true));
    } else {
      guardEnded.add(p);
      showFrame(safe(() => p.getIframe?.()), false);
      safe(() => info.onState?.({ target: p, data: 0 }));
      // The page didn't start it again or move on: stop it out of sight,
      // before YouTube's end screen.
      setTimeout(() => {
        const t2 = Number(safe(() => p.getCurrentTime?.())) || 0;
        const d2 = Number(safe(() => p.getDuration?.())) || 0;
        if (safe(() => p.getPlayerState?.()) === 1 && d2 > 0 && t2 >= d2 - END_GUARD_S - 0.5) {
          guardPaused.add(p);
          safe(() => p.pauseVideo());
        }
      }, 300);
    }
  }
  plainVisibility(p, state);
}

/**
 * The same rules for a YouTube iframe a page builds itself (src with
 * enablejsapi=1 and loop), read from the messages the iframe already sends
 * once the page has asked it to ("listening"). Returns a cleanup.
 */
export function plainBackgroundIframe(ref: { current: HTMLIFrameElement | null }, start = 0): () => void {
  if (typeof window === "undefined") return () => {};
  let dur = 0;
  let t = 0;
  let state = -1;
  let hasPlayed = false;
  let lastSeek = 0;
  let src = "";
  const command = (func: string, args: any = "") =>
    safe(() => ref.current?.contentWindow?.postMessage(JSON.stringify({ event: "command", func, args }), "*"));
  const onMessage = (e: MessageEvent) => {
    const frame = ref.current;
    if (!frame || e.source !== frame.contentWindow || typeof e.data !== "string") return;
    if (frame.src !== src) {
      src = frame.src;
      hasPlayed = false;
      state = -1;
      dur = 0;
      t = 0;
    }
    let data: any;
    try {
      data = JSON.parse(e.data);
    } catch {
      return;
    }
    if (data?.event === "onStateChange" && typeof data.info === "number") state = data.info;
    if (data?.event === "infoDelivery" && data.info) {
      if (typeof data.info.playerState === "number") state = data.info.playerState;
      if (typeof data.info.duration === "number") dur = data.info.duration;
      if (typeof data.info.currentTime === "number") t = data.info.currentTime;
    }
    if (state === 1 && !hasPlayed) {
      hasPlayed = true;
      command("unloadModule", ["captions"]);
      command("unloadModule", ["cc"]);
    }
    if (state === 1 && dur > END_GUARD_S * 3 && t >= dur - END_GUARD_S && Date.now() - lastSeek > 2000) {
      lastSeek = Date.now();
      command("seekTo", [Math.min(start, Math.max(0, dur - END_GUARD_S * 3)), true]);
    }
    showFrame(frame, state === 1 || (state === 3 && hasPlayed));
  };
  window.addEventListener("message", onMessage);
  // Ask the iframe for its state too, in case the page never does; stop once
  // it answers (an iframe that changed video is asked again).
  let heard = "";
  const ask = setInterval(() => {
    const frame = ref.current;
    const w = frame?.contentWindow;
    if (!frame || !w || frame.src === heard) return;
    safe(() => w.postMessage(JSON.stringify({ event: "listening", id: "hfx-plain" }), "*"));
  }, 1000);
  const mark = (e: MessageEvent) => {
    const frame = ref.current;
    if (frame && e.source === frame.contentWindow) heard = frame.src;
  };
  window.addEventListener("message", mark);
  return () => {
    clearInterval(ask);
    window.removeEventListener("message", onMessage);
    window.removeEventListener("message", mark);
  };
}

function installAudioFocus(YT: any) {
  if (!YT?.Player || YT.Player.__hfxAudioFocus) return;
  const Original = YT.Player;
  function Player(this: any, el: any, opts: any = {}) {
    const vars = opts.playerVars || {};
    const plain = Number(vars.controls) === 0;
    // Background players: plain video. Players with controls: no captions or
    // annotations by default (the viewer can still turn captions on).
    opts = { ...opts, playerVars: plain ? { ...vars, ...PLAIN_VARS } : { cc_load_policy: 0, iv_load_policy: 3, rel: 0, ...vars } };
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
        const mute = p.mute?.bind(p);
        p.unMute = () => {
          const frame = safe(() => p.getIframe?.());
          // A secondary trailer never gets sound, except on a title page when
          // the user taps its own sound button (TileTrailer's toggle).
          if (inTrailerZone(frame) && !(userZone(frame) && userTap())) {
            safe(() => mute?.());
            return;
          }
          silenceOthers(p);
          // While the full player plays, silenceOthers() has just muted this
          // trailer: don't unmute it straight back behind the player.
          if (mainPlaying()) return;
          autoMuted.delete(p);
          if (inTrailerZone(frame)) userSound.add(p);
          return unMute();
        };
        if (mute) {
          p.mute = () => {
            const hadSound = userSound.delete(p);
            // A mute from the page or the user is theirs to keep: restoreHero()
            // leaves it alone. Our own mutes mark autoMuted right after this.
            autoMuted.delete(p);
            const r = mute();
            if (hadSound) setTimeout(restoreHero, 0);
            return r;
          };
        }
      }
      const frame = safe(() => p.getIframe?.());
      if (plain) {
        captionsOff(p);
        plainVisibility(p);
      }
      if (frame) {
        byFrame.set(frame, p);
        visibilityObserver()?.observe(frame);
        if (inTrailerZone(frame)) safe(() => p.mute());
      }
      userReady?.(e);
    };
    events.onStateChange = (e: any) => {
      const p = e.target;
      if (plain) {
        // Our own pause before the end screen, and the real end after the
        // early "ended" we already sent, are not the page's business.
        if (e.data === 2 && guardPaused.has(p)) {
          guardPaused.delete(p);
          plainVisibility(p, 2);
          return;
        }
        if (e.data === 0 && guardEnded.has(p)) {
          plainVisibility(p, 0);
          return;
        }
        if (e.data === 1) {
          played.add(p);
          captionsOff(p);
        }
        plainVisibility(p, e.data);
      }
      if (e.data === 1) {
        let quiet = false;
        const frame = safe(() => p.getIframe?.());
        if (inTrailerZone(frame)) {
          if (!userSound.has(p)) safe(() => p.mute());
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
    if (plain) {
      background.add(self);
      showFrame(safe(() => self.getIframe?.()), false);
      plainInfo.set(self, { loop: Number(vars.loop) === 1, start: Number(vars.start) || 0, onState: userState });
    }
    const destroy = self.destroy?.bind(self);
    self.destroy = () => {
      const loud = safe(() => self.isMuted?.()) === false;
      players.delete(self);
      const frame = safe(() => self.getIframe?.());
      if (frame) observer?.unobserve(frame);
      const r = destroy?.();
      if (loud) setTimeout(restoreHero, 0);
      return r;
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
      if (background.has(p)) guardEnd(p);
    });
  }, 500);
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
