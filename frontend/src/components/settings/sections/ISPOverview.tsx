"use client";

import { useEffect, useState } from "react";
import { Badge, Group } from "../ui";

interface Scan {
  phase: string;
  movie_page: number;
  movie_pages: number;
  series_page: number;
  series_pages: number;
  shows: number;
  total_shows: number;
  movies: number;
  episodes: number;
  added: number;
  skipped: number;
  failed: number;
  current: string;
  problem: string;
  updated_at: string;
}
interface Counts {
  movies: number;
  series: number;
  episodes: number;
  versions: number;
  matched: number;
  waiting: number;
  no_match: number;
  hidden: number;
  trailers: number;
  logos: number;
}
interface Source {
  id: number;
  name: string;
  enabled: boolean;
  published: boolean;
  offline: boolean;
  health_at: number;
  daily: boolean;
  enrich: boolean;
  preference: string;
  last_import?: string | null;
  scan?: Scan | null;
  library: Counts;
}
interface Overview {
  configured: boolean;
  sources: Source[];
}

const n = (v: number) => (v || 0).toLocaleString();
const pct = (part: number, whole: number) => (whole > 0 ? Math.min(100, (part / whole) * 100) : 0);
const when = (iso?: string | null) => {
  if (!iso) return "";
  const t = new Date(iso);
  return isNaN(t.getTime()) || t.getFullYear() < 2000 ? "" : t.toLocaleString();
};

function Bar({ value, label }: { value: number; label: string }) {
  return (
    <div>
      <div className="h-2 overflow-hidden rounded-full bg-white/10" role="progressbar" aria-label={label} aria-valuenow={Math.round(value)} aria-valuemin={0} aria-valuemax={100}>
        <div className="h-full rounded-full bg-white transition-[width] duration-700" style={{ width: `${value}%` }} />
      </div>
      <p className="mt-1.5 text-[12px] tabular-nums text-white/50">{label}</p>
    </div>
  );
}

function Tile({ k, v, sub }: { k: string; v: string; sub?: string }) {
  return (
    <div className="rounded-xl bg-white/[0.05] px-4 py-3">
      <p className="text-[12px] text-white/45">{k}</p>
      <p className="mt-1 text-[22px] font-bold tabular-nums tracking-[-0.02em] text-white">{v}</p>
      {sub && <p className="text-[11px] text-white/40">{sub}</p>}
    </div>
  );
}

function SourceStatus({ src, configured }: { src: Source; configured: boolean }) {
  const lib = src.library;
  const titles = lib.movies + lib.series;
  const scan = src.scan;
  const scanning = scan?.phase === "Scanning";
  const matching = configured && src.enrich && src.preference !== "isp_only";
  const state = !src.enabled ? ["Disabled", "neutral"] : src.offline ? ["Offline", "danger"] : ["Online", "success"];
  const scanPages = scan ? scan.movie_pages + scan.series_pages : 0;
  const scanDone = scan ? Math.min(scan.movie_page, scan.movie_pages) + Math.min(scan.series_page, scan.series_pages) : 0;
  return (
    <div className="space-y-6 p-5 md:p-6">
      <div className="flex flex-wrap items-center gap-2">
        <p className="mr-auto text-[17px] font-semibold text-white">{src.name}</p>
        <Badge tone={state[1] as "neutral" | "danger" | "success"}>{state[0]}</Badge>
        {scan?.phase && <Badge tone={scanning ? "info" : scan.phase === "Failed" ? "warning" : "neutral"}>Scan: {scan.phase}</Badge>}
      </div>

      {scan && (
        <div className="space-y-3">
          {scanning && scanPages > 0 && <Bar value={pct(scanDone, scanPages)} label={`${n(scanDone)} of ${n(scanPages)} catalog pages read`} />}
          <div className="grid grid-cols-2 gap-2 text-[13px] text-white/60 sm:grid-cols-5">
            {[
              ["Movies read", scan.movies],
              ["Episodes read", scan.episodes],
              ["Added", scan.added],
              ["Skipped", scan.skipped],
              ["Failed", scan.failed],
            ].map(([k, v]) => (
              <span key={k as string}>
                <strong className="block text-[16px] tabular-nums text-white">{n(v as number)}</strong>
                {k}
              </span>
            ))}
          </div>
          {scanning && scan.current && <p className="truncate font-mono text-[12px] text-white/45">{scan.current}</p>}
          {scan.problem && <p className="text-[13px] text-amber-200">{scan.problem}</p>}
          <p className="text-[12px] text-white/45">
            {when(scan.updated_at) && `Scan updated ${when(scan.updated_at)}`}
            {when(src.last_import) && ` · Last import ${when(src.last_import)}`}
            {src.daily ? " · Refreshes daily" : ""}
          </p>
        </div>
      )}

      <div className="grid grid-cols-2 gap-2 md:grid-cols-4">
        <Tile k="Movies" v={n(lib.movies)} />
        <Tile k="Shows" v={n(lib.series)} sub={`${n(lib.episodes)} episodes`} />
        <Tile k="Matched to TMDB" v={n(lib.matched)} sub={titles ? `${Math.round(pct(lib.matched, titles))}% of titles` : undefined} />
        <Tile k="Hidden" v={n(lib.hidden)} sub="no poster or banner yet" />
      </div>

      <div className="space-y-3">
        <Bar value={pct(lib.matched, titles)} label={`TMDB matching · ${n(lib.matched)} matched · ${n(lib.waiting)} waiting · ${n(lib.no_match)} without a clear match`} />
        <p className="text-[12px] text-white/45">
          {n(lib.trailers)} with trailers · {n(lib.logos)} with title logos · {n(lib.versions)} files in total
        </p>
        {!configured && <p className="text-[13px] text-amber-200">TMDB matching is off because the server has no TMDB key.</p>}
        {configured && !matching && src.preference !== "isp_only" && (
          <p className="text-[13px] text-amber-200">Turn on “Automatically match titles with TMDB” for this server in Settings › Storage to fill in artwork and details.</p>
        )}
        {matching && lib.waiting > 0 && <p className="text-[12px] text-white/45">Matching runs in the background, newest titles first. Hidden titles appear once they get artwork.</p>}
      </div>
    </div>
  );
}

/** Settings > Scanner: read-only overview of ISP libraries. Managed in Storage. */
export default function ISPOverview() {
  const [data, setData] = useState<Overview | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    const refresh = async () => {
      try {
        const response = await fetch("/api/admin/external-overview", { cache: "no-store", signal: controller.signal });
        if (!controller.signal.aborted) setData(response.ok ? await response.json() : null);
      } catch {
        /* keep the last overview */
      }
    };
    void refresh();
    const timer = setInterval(refresh, 15000);
    return () => {
      controller.abort();
      clearInterval(timer);
    };
  }, []);
  if (!data || !Array.isArray(data.sources) || data.sources.length === 0) return null;
  return (
    <Group title="ISP Library" description="What the ISP servers hold and how far TMDB matching has got. Manage them in Settings › Storage.">
      {data.sources.map((src) => (
        <SourceStatus key={src.id} src={src} configured={data.configured} />
      ))}
    </Group>
  );
}
