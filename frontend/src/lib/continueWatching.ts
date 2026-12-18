"use client";

// One Continue Watching list for every screen and every device. The server
// keeps a single place per title for all devices and tells open pages the
// moment it changes (GET /api/playback/events), so a title paused on the TV
// shows its new place here within a few seconds, and the other way round.
import { useEffect, useState } from "react";
import { getApiUrl } from "@/lib/api";
import type { Media } from "@/types/media";

export interface ContinueItem {
  media_id: number;
  last_watched_at?: string;
  progress_seconds: number;
  duration_seconds: number;
  media: Media & { series_title?: string; series?: { title?: string } };
}

type Listener = (items: ContinueItem[]) => void;

let items: ContinueItem[] | null = null;
let loading: Promise<void> | null = null;
let events: EventSource | null = null;
let refetchTimer: ReturnType<typeof setTimeout> | null = null;
const listeners = new Set<Listener>();

const showKey = (m: ContinueItem["media"]) => (m.type === "episode" ? `s${m.series_id || m.id}` : `m${m.id}`);

const at = (r: ContinueItem) => Date.parse(r.last_watched_at || "") || 0;

// Newest first, one entry per show (its latest episode), only titles that
// are started and not finished.
function tidy(rows: ContinueItem[]): ContinueItem[] {
  const seen = new Set<string>();
  return rows
    .filter((r) => r && r.media && r.duration_seconds > 0 && r.progress_seconds > 0)
    .sort((a, b) => at(b) - at(a))
    .filter((r) => {
      const k = showKey(r.media);
      if (seen.has(k)) return false;
      seen.add(k);
      return true;
    });
}

function load(): Promise<void> {
  if (loading) return loading;
  loading = fetch(`${getApiUrl()}/api/playback/recently-watched?limit=40`, { headers: { "X-User-ID": "1" }, cache: "no-store" })
    .then((r) => (r.ok ? r.json() : null))
    .then((rows) => {
      if (!Array.isArray(rows)) return;
      items = tidy(rows);
      listeners.forEach((l) => l(items!));
    })
    .catch(() => undefined)
    .finally(() => {
      loading = null;
    });
  return loading;
}

// Several changes in a row (one per save while something plays) make one fetch.
function refetchSoon() {
  if (refetchTimer) clearTimeout(refetchTimer);
  refetchTimer = setTimeout(() => {
    refetchTimer = null;
    load();
  }, 1500);
}

const onVisible = () => {
  if (document.visibilityState === "visible") refetchSoon();
};

function start() {
  if (typeof window === "undefined") return;
  if (!events && typeof EventSource !== "undefined") {
    events = new EventSource(`${getApiUrl()}/api/playback/events`);
    events.addEventListener("progress", refetchSoon);
  }
  document.addEventListener("visibilitychange", onVisible);
  window.addEventListener("focus", refetchSoon);
}

function stop() {
  events?.close();
  events = null;
  document.removeEventListener("visibilitychange", onVisible);
  window.removeEventListener("focus", refetchSoon);
  if (refetchTimer) clearTimeout(refetchTimer);
  refetchTimer = null;
}

/** Live Continue Watching list. kind "tv" keeps episodes, "movie" the rest. */
export function useContinueWatching(kind?: "tv" | "movie"): ContinueItem[] {
  const [list, setList] = useState<ContinueItem[]>(items || []);
  useEffect(() => {
    const l: Listener = (next) => setList(next);
    listeners.add(l);
    if (listeners.size === 1) start();
    if (items) setList(items);
    load();
    return () => {
      listeners.delete(l);
      if (listeners.size === 0) stop();
    };
  }, []);
  if (!kind) return list;
  return list.filter((it) => (kind === "tv" ? it.media.type === "episode" : it.media.type !== "episode"));
}
