"use client";

import { useState } from "react";
import { Button, Field, inputClass } from "../ui";
import type { Entry } from "./ExternalCatalog";

type Discovery = {
  page: string;
  title: string;
  pages: string[];
  entries: Entry[];
  limited: boolean;
};

type Props = {
  scan: (path: string) => Promise<Discovery>;
  review: (entries: Entry[]) => void;
};

export default function ExternalDiscovery({ scan, review }: Props) {
  const [path, setPath] = useState("/");
  const [result, setResult] = useState<Discovery | null>(null);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  async function inspect(value: string) {
    setPath(value);
    setResult(null);
    setError("");
    setSelected(new Set());
    setLoading(true);
    try {
      setResult(await scan(value.trim()));
    } catch (e) {
      setError(e instanceof Error ? e.message : "Unable to inspect this page.");
    } finally {
      setLoading(false);
    }
  }

  return (
    <section className="space-y-3 rounded-xl bg-black/20 p-3">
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
              <summary className="cursor-pointer">Scan a linked page</summary>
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
    </section>
  );
}
