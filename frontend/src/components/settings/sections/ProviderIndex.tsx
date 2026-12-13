"use client";

import { useEffect, useRef, useState } from "react";
import { Button } from "../ui";

type Job = {
  phase: "Scanning" | "Stopped" | "Completed" | "Partial" | "Failed";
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
};

export default function ProviderIndex({ request, refresh }: {
  request: (method: string) => Promise<Job>;
  refresh: () => Promise<void>;
}) {
  const [job, setJob] = useState<Job>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const api = useRef({ request, refresh });
  useEffect(() => { api.current = { request, refresh }; });
  const sequence = useRef(0);
  const lastRefresh = useRef(0);
  const active = job?.phase === "Scanning";

  async function update(method: string) {
    const id = ++sequence.current;
    if (method !== "GET") setBusy(true);
    try {
      const next = await api.current.request(method);
      if (id !== sequence.current) return;
      setJob(next);
      setError("");
      const now = Date.now();
      if (next.phase !== "Scanning" || now - lastRefresh.current > 15000) {
        lastRefresh.current = now;
        await api.current.refresh();
      }
    } catch (err) {
      if (id === sequence.current) setError(err instanceof Error ? err.message : "Could not read discovery status");
    } finally {
      if (id === sequence.current) setBusy(false);
    }
  }

  useEffect(() => {
    void update("GET");
    return () => { sequence.current = -1; };
  }, []);
  useEffect(() => {
    if ((!active && !error) || busy) return;
    const timer = setInterval(() => void update("GET"), error ? 10000 : 4000);
    return () => clearInterval(timer);
  }, [active, busy, error]);

  return (
    <section aria-label="ISP scan status" className="space-y-3 rounded-xl border border-white/10 bg-black/20 p-4">
      <div className="flex flex-wrap items-center gap-3">
        <h4 className="mr-auto font-medium">ISP scan status</h4>
        <span role="status">{job?.phase ?? "Checking status…"}</span>
        {job && <Button size="sm" disabled={busy} variant={active ? "danger" : "primary"}
          onClick={() => void update(active ? "DELETE" : "POST")}>
          {active ? "Stop scan" : job.phase === "Stopped" || job.phase === "Failed" ? "Resume scan" : "Rescan catalog"}
        </Button>}
      </div>
      {job && <>
        {active && <progress className="block h-1 w-full accent-sky-400" aria-label="Catalog requests"
          max={job.movie_pages + job.series_pages + job.total_shows || 1}
          value={job.total_shows ? job.movie_page + job.series_page + job.shows : undefined} />}
        <div className="grid grid-cols-2 gap-3 text-xs text-white/70 sm:grid-cols-4">
          {[
            ["Movies found", job.movies], ["Episodes found", job.episodes],
            ["New versions", job.added], ["Series checked", job.shows + " / " + (job.total_shows || "…")],
            ["Movie pages", job.movie_page + " / " + (job.movie_pages || "…")],
            ["Series pages", job.series_page + " / " + (job.series_pages || "…")],
            ["Unsupported", job.skipped], ["Failed", job.failed],
          ].map(([label, value]) => <span key={label}>
            <strong className="block text-base tabular-nums text-white">{value}</strong>{label}
          </span>)}
        </div>
        <p className="text-xs text-white/70">{job.current} · Updated {new Date(job.updated_at).toLocaleString()}</p>
        {job.problem && <p className="text-amber-200">{job.problem}</p>}
      </>}
      {error && <p role="alert" className="text-amber-200">{error}</p>}
      <p className="text-xs text-white/65">
        HomeFlix indexes movies and episodes in this ISP library automatically, even with this tab closed.
        It skips existing paths and leaves local media unchanged. Videos stream on demand.
      </p>
    </section>
  );
}
