"use client";

/*
 * Sound for hero trailers (Movies, TV Shows, Channels, Trailers), the way the
 * TMDB title page does it: try to play with sound, fall back to muted when the
 * browser refuses, and turn the sound on at the first click, tap or key press.
 *
 * Browsers only allow sound without a click once the person has interacted
 * with the site in this tab. Moving between pages inside the app keeps that,
 * so a trailer usually starts with sound after the person clicks through to a
 * page; opening a page fresh (typing the address, a bookmark, a reload) starts
 * muted until the first click or key press. The mute button's choice is kept.
 */

const KEY = "homeflix-trailer-sound";

/** The person's choice: sound on unless they muted a trailer. */
export function soundWanted(): boolean {
  try {
    return localStorage.getItem(KEY) !== "off";
  } catch {
    return true;
  }
}

export function rememberSound(on: boolean) {
  try {
    localStorage.setItem(KEY, on ? "on" : "off");
  } catch {
    /* private mode */
  }
}

/** Whether the browser will probably let a trailer start with sound now. */
export function soundAllowed(): boolean {
  if (typeof navigator === "undefined") return false;
  const activation = (navigator as Navigator & { userActivation?: { hasBeenActive: boolean } }).userActivation;
  if (activation) return activation.hasBeenActive;
  // No way to ask (older Safari): try on desktops, not on touch devices.
  return !matchMedia("(pointer: coarse)").matches && navigator.maxTouchPoints === 0;
}

/** Start with sound? The person wants it and the browser should allow it. */
export function startWithSound(): boolean {
  return soundWanted() && soundAllowed();
}

/**
 * Runs fn once, on the next click, tap or key press anywhere on the page, so
 * a trailer that had to start muted gets its sound. A press of the mute
 * button (marked data-hfx-sound) or the M key doesn't count: that is the
 * person choosing. Returns a function that cancels it.
 */
export function onFirstGesture(fn: () => void): () => void {
  const events = ["pointerdown", "keydown", "touchend"] as const;
  const handler = (e: Event) => {
    const target = e.target as Element | null;
    if (target?.closest?.("[data-hfx-sound]")) return;
    if (e instanceof KeyboardEvent && (e.key === "m" || e.key === "M" || e.repeat)) return;
    cancel();
    if (soundWanted()) fn();
  };
  const cancel = () => events.forEach((name) => window.removeEventListener(name, handler, true));
  events.forEach((name) => window.addEventListener(name, handler, true));
  return cancel;
}
