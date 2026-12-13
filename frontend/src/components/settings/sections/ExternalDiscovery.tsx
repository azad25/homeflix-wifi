"use client";

import { useState, useRef, useEffect } from "react";
import { Button, Field, inputClass } from "../ui";
import { scanPages, type ScanStatus, type Result } from "@/lib/ispScan";
import type { Entry } from "./ExternalCatalog";

type Discovery = Result<Entry>;
type Props = {
  scan: (path: string, signal: AbortSignal) => Promise<Discovery>;
  review: (entries: Entry[]) => void;
  progress: (status: ScanStatus, controller: AbortController) => void;
};
export default function ExternalDiscovery({ scan, review, progress }: Props) {
  const [path, setPath] = useState("/");
  const [result, setResult] = useState<Discovery | null>(null);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  const current = useRef<AbortController | null>(null);
  const visited = useRef(new Set<string>());
  useEffect(
    () => () => {
      current.current?.abort();
      current.current = null;
    },
    [],
  );
  async function inspect(value: string, linked = false) {
    if (current.current) return;
    const ctrl = new AbortController();
    current.current = ctrl;
    const initial =
      linked && result ? result : { page: value.trim(), entries: [], pages: [], title: "", limited: false };
    if (!linked) {
      visited.current.clear();
      setPath(value);
      setResult(null);
      setSelected(new Set());
    }
    setLoading(true);
    setError("");
    try {
      const outcome = await scanPages(initial, linked, visited.current, ctrl, scan, (status) => {
        if (current.current === ctrl) progress(status, ctrl);
      });
      if (current.current !== ctrl) return;
      if (linked || (!ctrl.signal.aborted && !outcome.failures.length)) setResult(outcome.result);
      if (outcome.failures.length) setError((linked ? "Failed pages · " : "") + outcome.failures.join(", "));
    } finally {
      if (current.current === ctrl) {
        current.current = null;
        setLoading(false);
      }
    }
  }
  return (
    <section className="space-y-3 rounded-xl bg-black/20 p-3">
      <fieldset disabled={loading} className="space-y-3">
        <Field
          label="Discover videos on this server"
          hint="Enter a page or direct video URL from this server. Review and approve before adding."
        >
          <input
            value={path}
            className={inputClass}
            placeholder="/movies"
            onChange={(e) => {
              setPath(e.target.value);
              setError("");
              setResult(null);
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter" && path.trim()) {
                e.preventDefault();
                void inspect(path);
              }
            }}
          />
        </Field>
        <div className="flex flex-wrap items-center gap-2">
          <Button disabled={!path.trim()} loading={loading} onClick={() => inspect(path)}>
            Scan page
          </Button>
          {["/movies", "/tv-series"].map((value) => (
            <Button key={value} size="sm" variant="ghost" onClick={() => inspect(value)}>
              {value}
            </Button>
          ))}
        </div>
        {error && (
          <p role="alert" className="text-amber-200">
            {error}
          </p>
        )}
        {result && (
          <div className="space-y-3">
            <div role="status" className="break-words">
              <strong>{result.title || result.page}</strong>
              <p className="text-xs text-white/60">
                {result.entries.length} candidate videos · {result.pages.length} linked pages
                {result.limited && " · Results limited to 100 per list"}
              </p>
            </div>
            {result.pages.length > 0 && (
              <details open={!result.entries.length}>
                <summary className="cursor-pointer">Scan linked pages</summary>
                <Button
                  size="sm"
                  disabled={loading || result.entries.length >= 100}
                  onClick={() => void inspect(path, true)}
                >
                  Scan up to 10 linked pages
                </Button>
                <div className="max-h-40 overflow-auto">
                  {result.pages.map((link) => (
                    <button
                      type="button"
                      key={link}
                      onClick={() => inspect(link)}
                      className="block break-all py-1 text-left text-xs text-sky-200 hover:underline"
                    >
                      {link}
                    </button>
                  ))}
                </div>
              </details>
            )}
            {!result.entries.length ? (
              <p className="text-xs text-white/70">
                No direct videos found in the server response. A player that loads through JavaScript may
                require a provider feed or a direct video URL.
              </p>
            ) : (
              <>
                <div className="flex gap-3">
                  <Button size="sm" onClick={() => setSelected(new Set(result.entries.map((e) => e.path)))}>
                    Select all
                  </Button>
                  <Button size="sm" variant="ghost" onClick={() => setSelected(new Set())}>
                    Clear
                  </Button>
                </div>
                <div className="max-h-56 overflow-auto">
                  {result.entries.map((entry) => (
                    <label className="flex items-start gap-2 py-2" key={entry.path}>
                      <input
                        type="checkbox"
                        className="mt-1"
                        checked={selected.has(entry.path)}
                        onChange={(event) => {
                          const next = new Set(selected);
                          if (event.target.checked) next.add(entry.path);
                          else next.delete(entry.path);
                          setSelected(next);
                        }}
                      />
                      <span className="min-w-0 break-words">
                        {entry.title} {entry.episode ? "S" + entry.season + " E" + entry.episode : ""}{" "}
                        {entry.quality}
                        <span className="block break-all text-xs text-white/60">{entry.path}</span>
                      </span>
                    </label>
                  ))}
                </div>
                <Button
                  disabled={!selected.size}
                  onClick={() => review(result.entries.filter((e) => selected.has(e.path)))}
                >
                  Review selected ({selected.size})
                </Button>
              </>
            )}
          </div>
        )}
      </fieldset>
    </section>
  );
}
