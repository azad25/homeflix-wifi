"use client";

import { useEffect, useState, type RefObject } from "react";
import { getApiUrl } from "@/lib/api";
import { activeText, labelTracks, parseSubtitles, sizes, type Size } from "./subtitles";

type Track = {
  id: number;
  language: string;
  manualKey?: string;
  is_default?: boolean;
  is_forced?: boolean;
  load: (signal: AbortSignal) => Promise<string>;
};

type Preferences = { manualKey?: string; enabled: boolean; size: Size; label: string };
const key = "homeflix.subtitles.v1";
function preferences(): Preferences {
  try {
    const saved = JSON.parse(localStorage.getItem(key) || "{}");
    return {
      manualKey: saved.manualKey,
      enabled: saved.enabled === true,
      size: Object.hasOwn(sizes, saved.size) ? saved.size : "Medium",
      label: typeof saved.label === "string" ? saved.label : "",
    };
  } catch {
    return { enabled: false, size: "Medium", label: "" };
  }
}

export class Unavailable extends Error {}

// Extraction can return a pending response while the video is already playing.
async function request(url: string, signal: AbortSignal) {
  const response = await fetch(url, { signal, cache: "no-store" });
  if (response.status === 202 || response.status === 204) throw new Error();
  if ([401, 403, 429].includes(response.status)) throw new Unavailable();
  if (!response.ok) throw new Error();
  return response;
}

export async function mediaTracks(id: number, signal: AbortSignal, next = 0): Promise<Track[]> {
  const root = getApiUrl() + "/api/media/" + id + "/subtitles";
  const data = await (await request(root, signal)).json();
  if (data === null) return [];
  if (!Array.isArray(data)) throw new Error();
  return data.filter(t => Number.isInteger(t?.id)).map(t => ({
    ...t,
    // Restore a download only for a title where the viewer chose it.
    manualKey: t.on_demand && t.id < 1100000 ? id + ":" + t.id : undefined,
    load: async (signal: AbortSignal) => {
      const query = !t.on_demand ? "" : next ? "?next=" + next + "&exact=1" : "?exact=1";
      const url = root + "/" + t.id + "/file" + query;
      if (!t.on_demand) return (await request(url, signal)).text();
      const response = await fetch(url, { signal, cache: "no-store" });
      if (response.status === 404) throw new Unavailable("No subtitles found for this title.");
      if (response.status === 429) throw new Unavailable("Subtitles are busy. Try again later.");
      if (response.status === 202 || response.status === 504) throw new Error();
      if (!response.ok) throw new Unavailable();
      return response.text();
    },
  }));
}

async function retry<T>(signal: AbortSignal, read: () => Promise<T>): Promise<T> {
  for (let attempt = 0; ; attempt++) {
    if (signal.aborted) throw new Error();
    try {
      return await read();
    } catch (error) {
      if (signal.aborted || error instanceof Unavailable || attempt >= 4) throw error;
      await new Promise(resolve => setTimeout(resolve, 1000 * 2 ** attempt));
    }
  }
}

type Loader = (signal: AbortSignal) => Promise<Track[]>;
type List = { source: Loader; tracks: ReturnType<typeof labelTracks<Track>>; failed?: boolean };

export function useSubtitles(source: Loader | null) {
  const [prefs, setPrefs] = useState(preferences);
  const [list, setList] = useState<List>();
  const [revision, reload] = useState(0);
  const [file, setFile] = useState<{ track: Track; cues: ReturnType<typeof parseSubtitles>; error?: string }>();
  const current = list?.source === source ? list : undefined;
  const tracks = current?.tracks ?? [];
  const automatic = tracks.filter(t => !t.manualKey);
  const selected = prefs.enabled ? tracks.find(t => t.manualKey && t.manualKey === prefs.manualKey)
    ?? automatic.find(t => t.label === prefs.label)
    ?? automatic.find(t => t.language === prefs.label.replace(/ \d+$/, ""))
    ?? automatic.find(t => t.is_default) ?? automatic.find(t => t.is_forced) ?? automatic[0] : undefined;

  useEffect(() => {
    setList(undefined);
    if (!source) return;
    setPrefs(preferences());
    const controller = new AbortController();
    const { signal } = controller;
    const timeout = window.setTimeout(() => {
      controller.abort();
      setList({ source, tracks: [], failed: true });
    }, 60000);
    retry(signal, () => source(signal)).then(rows => {
      if (!signal.aborted) setList({ source, tracks: labelTracks(rows) });
    }).catch(() => {
      if (!signal.aborted) setList({ source, tracks: [], failed: true });
    }).finally(() => clearTimeout(timeout));
    return () => { clearTimeout(timeout); controller.abort(); };
  }, [source, revision]);

  useEffect(() => {
    setFile(undefined);
    if (!selected) return;
    const controller = new AbortController();
    const { signal } = controller;
    const timeout = window.setTimeout(() => {
      controller.abort();
      setFile({ track: selected, cues: [], error: "Subtitle request timed out." });
    }, 90000);
    retry(signal, async () => {
      const cues = parseSubtitles(await selected.load(signal));
      if (!cues.length) throw new Error();
      return cues;
    }).then(cues => {
      if (!signal.aborted) setFile({ track: selected, cues });
    }).catch(error => {
      if (!signal.aborted) setFile({ track: selected, cues: [],
        error: error instanceof Unavailable && error.message || "Could not load subtitles." });
    }).finally(() => clearTimeout(timeout));
    return () => { clearTimeout(timeout); controller.abort(); };
  }, [selected]);

  function save(change: Partial<Preferences>) {
    const next = { ...prefs, ...change };
    setPrefs(next);
    try { localStorage.setItem(key, JSON.stringify(next)); } catch { /* private browsing */ }
  }
  const result = selected && file?.track === selected ? file : undefined;
  const error = current?.failed ? "Could not load subtitle tracks." : result?.error;
  const status = error || (!current ? "Loading subtitle tracks…" : !tracks.length ? "No subtitles available"
    : prefs.enabled && !selected ? "Choose a subtitle track to load it."
    : selected && !result ? "Loading subtitles…" : "");
  return {
    tracks, selected, status, error, cues: result?.cues, ...prefs,
    retry: () => reload(n => n + 1),
    toggle: () => save({ enabled: !prefs.enabled }),
    select: (label: string) => save({ enabled: true, label, manualKey: tracks.find(t => t.label === label)?.manualKey }),
    resize: (size: Size) => save({ size }),
  };
}

export type SubtitleState = ReturnType<typeof useSubtitles>;

export function SubtitleOverlay({ video, state, controls, offset = 0 }: {
  video: RefObject<HTMLVideoElement | null>; state: SubtitleState; controls: boolean; offset?: number;
}) {
  const { cues, size } = state;
  const [height, setHeight] = useState(0);
  const [line, setLine] = useState({ cues, text: "" });
  useEffect(() => {
    const el = video.current;
    if (!el) return;
    const measure = () => setHeight(el.videoWidth
      ? Math.min(el.clientHeight, el.clientWidth * el.videoHeight / el.videoWidth)
      : el.clientHeight);
    const observer = new ResizeObserver(measure);
    observer.observe(el);
    measure();
    const hideNative = () => {
      for (const track of Array.from(el.textTracks)) {
        if (["subtitles", "captions"].includes(track.kind) && track.mode === "showing")
          track.mode = "hidden";
      }
    };
    hideNative();
    el.textTracks.addEventListener("addtrack", hideNative);
    el.textTracks.addEventListener("change", hideNative);
    el.addEventListener("resize", measure);
    el.addEventListener("loadedmetadata", measure);
    return () => {
      observer.disconnect();
      el.textTracks.removeEventListener("addtrack", hideNative);
      el.textTracks.removeEventListener("change", hideNative);
      el.removeEventListener("resize", measure);
      el.removeEventListener("loadedmetadata", measure);
    };
  }, [video]);

  useEffect(() => {
    const el = video.current;
    if (!el || !cues) return;
    let previous: string | undefined;
    const sync = () => {
      const text = el.ended ? "" : activeText(cues, el.currentTime - offset);
      if (text !== previous) setLine({ cues, text });
      previous = text;
    };
    sync();
    const events = ["seeking", "seeked", "timeupdate", "loadedmetadata", "ended"];
    events.forEach(event => el.addEventListener(event, sync));
    const timer = window.setInterval(() => { if (!el.paused) sync(); }, 50);
    return () => {
      clearInterval(timer);
      events.forEach(event => el.removeEventListener(event, sync));
    };
  }, [video, cues, offset]);

  return <>
    {cues && line.cues === cues && line.text && (
      <div dir="auto" className="pointer-events-none absolute inset-x-[5%] z-20 whitespace-pre-line text-center font-semibold text-white transition-[bottom] duration-200"
        style={{
          bottom: `max(calc(50% - ${height * (0.5 - 0.055)}px), ${controls ? "min(120px, 32%)" : "0px"})`,
          fontSize: height * sizes[size], lineHeight: 1.2, overflowWrap: "anywhere",
          textShadow: "-1px -1px 1px black, 1px -1px 1px black, -1px 1px 1px black, 1px 1px 1px black, 0 2px 4px black",
        }}>{line.text}</div>
    )}
    {state.enabled && state.status && (
      <div role="status" className="absolute top-[15%] inset-x-0 z-30 text-center text-sm text-white drop-shadow-lg pointer-events-none">
        {state.status}
        {state.error && <button className="pointer-events-auto ml-3 underline" onClick={state.retry}>Retry</button>}
      </div>
    )}
  </>;
}
