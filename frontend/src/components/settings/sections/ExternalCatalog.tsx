"use client";

import { useState } from "react";
import { Button, Field, inputClass } from "../ui";

export type Entry = {
  title: string;
  path: string;
  quality?: string;
  season?: number;
  episode?: number;
  tmdb_id?: number;
  year?: number;
};
type Item = Entry & { id: number };
type Metadata = {
  name: string;
  overview: string;
  poster: string;
  backdrop: string;
  still: string;
  rating: number;
  genres: string;
  runtime: number;
  language: string;
  date: string;
};
type Card = { key: string; versions: Item[]; local: boolean; metadata?: Metadata };
export type Page = { cards: Card[]; page: number; pages: number; total: number };
export type Filter = { q: string; kind: string };
export const initialFilter = { q: "", kind: "" };

function image(path: string | undefined, size: "w185" | "w780") {
  return path && /^\/[A-Za-z0-9_-]+\.(jpg|png|webp)$/.test(path)
    ? "https://image.tmdb.org/t/p/" + size + path
    : undefined;
}

export default function ExternalCatalog({
  page,
  enabled,
  filter,
  browse,
  refresh,
  probe,
}: {
  page: Page;
  enabled: boolean;
  filter: Filter;
  browse: (filter: Filter, page: number) => void;
  refresh: (id: number) => void;
  probe: (id: number, title: string) => void;
}) {
  const [draft, setDraft] = useState(filter);
  const [expanded, setExpanded] = useState("");
  return (
    <div className="space-y-3">
      <div className="flex gap-2 flex-wrap">
        <input
          aria-label="Search external titles"
          placeholder="Search titles and episode names"
          className={inputClass + " min-w-0 flex-1"}
          type="search"
          maxLength={128}
          value={draft.q}
          onChange={(e) => setDraft({ ...draft, q: e.target.value })}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              browse(draft, 1);
            }
          }}
        />
        <select
          aria-label="Media type"
          className="rounded-xl bg-neutral-800 px-3"
          value={draft.kind}
          onChange={(e) => setDraft({ ...draft, kind: e.target.value })}
        >
          <option value="">All types</option>
          <option value="movie">Movies</option>
          <option value="episode">Episodes</option>
        </select>
        <Button onClick={() => browse(draft, 1)}>Search</Button>
        {(filter.q || filter.kind) && (
          <Button
            variant="ghost"
            onClick={() => {
              setDraft(initialFilter);
              browse(initialFilter, 1);
            }}
          >
            Reset
          </Button>
        )}
      </div>
      <div className="flex gap-2 items-center text-white/60 text-xs">
        <span className="mr-auto">
          {page.total} titles {page.pages > 0 && "· Page " + page.page + " of " + page.pages}
        </span>
        <Button size="sm" disabled={page.page <= 1} onClick={() => browse(filter, page.page - 1)}>
          Previous
        </Button>
        <Button size="sm" disabled={page.page >= page.pages} onClick={() => browse(filter, page.page + 1)}>
          Next
        </Button>
      </div>
      <div className="max-h-[55vh] overflow-auto space-y-2">
        {page.cards.map((card) => {
          const item = card.versions[0],
            m = card.metadata;
          const poster = image(m?.poster, "w185"),
            backdrop = image(m?.still || m?.backdrop, "w780");
          const active = expanded === card.key;
          return (
            <div key={card.key} className="rounded-xl bg-black/20 p-3">
              <button
                type="button"
                className="flex w-full gap-3 text-left items-center"
                aria-expanded={active}
                onClick={() => setExpanded(active ? "" : card.key)}
              >
                <span
                  className="shrink-0 rounded-md w-12 h-[72px] bg-white/10 bg-cover bg-center grid place-items-center text-lg"
                  style={poster ? { backgroundImage: "url(" + poster + ")" } : {}}
                >
                  {!poster && item.title.slice(0, 1)}
                </span>
                <span className="min-w-0 flex-1">
                  <strong className="block break-words">
                    {item.title} {item.episode ? "S" + item.season + " E" + item.episode : ""}{" "}
                    {item.year ? "(" + item.year + ")" : ""}
                  </strong>
                  {m && (
                    <span className="block text-white/70">
                      {m.name} · {m.date} {m.runtime > 0 && " · " + m.runtime + " min"}
                    </span>
                  )}
                  <span className="text-xs text-white/60">
                    {card.versions.length} {card.versions.length === 1 ? "version" : "versions"}
                    {item.tmdb_id ? " · TMDB " + item.tmdb_id : " · Unmatched"}
                  </span>
                  {card.local && <span className="ml-2 text-xs text-emerald-300">Also in local library</span>}
                </span>
                <span className="text-xs text-white/60">{active ? "Hide" : "Details"}</span>
              </button>
              {active && (
                <div className="mt-3 space-y-3">
                  {backdrop && (
                    <div
                      className="rounded-lg aspect-video max-w-lg bg-cover bg-center"
                      role="img"
                      aria-label={item.title + " artwork"}
                      style={{ backgroundImage: "url(" + backdrop + ")" }}
                    />
                  )}
                  {m && (
                    <>
                      <p className="text-xs text-white/65">
                        {[m.genres, m.language, m.rating > 0 ? m.rating.toFixed(1) + "/10" : ""]
                          .filter(Boolean)
                          .join(" · ")}
                      </p>
                      <p>{m.overview}</p>
                    </>
                  )}
                  {enabled && !!item.tmdb_id && (
                    <Button size="sm" onClick={() => refresh(item.id)}>
                      {m ? "Refresh" : "Load"} TMDB details
                    </Button>
                  )}
                  {card.versions.map((v) => (
                    <div className="flex gap-2 items-center" key={v.id}>
                      <div className="mr-auto min-w-0">
                        <strong>{v.quality || "Original"}</strong>
                        <p className="break-all text-xs text-white/60">{v.path}</p>
                      </div>
                      {enabled && (
                        <Button size="sm" onClick={() => probe(v.id, v.title)}>
                          Test stream
                        </Button>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

export function ManualEntry({ review }: { review: (entry: Entry) => void }) {
  const [title, setTitle] = useState("");
  const [path, setPath] = useState("");
  const [tmdb, setTmdb] = useState("");
  const [quality, setQuality] = useState("");
  const [episode, setEpisode] = useState(false);
  const [season, setSeason] = useState("1");
  const [number, setNumber] = useState("1");
  const valid =
    title.trim() &&
    path.startsWith("/") &&
    !path.startsWith("//") &&
    (!tmdb || /^[1-9]\d{0,8}$/.test(tmdb)) &&
    (!episode || (/^\d{1,4}$/.test(season) && /^[1-9]\d{0,4}$/.test(number)));
  return (
    <details className="rounded-xl bg-white/5 p-3">
      <summary className="cursor-pointer">Add one movie or episode</summary>
      <div className="grid gap-3 mt-3 md:grid-cols-2">
        <Field label="Title">
          <input className={inputClass} value={title} onChange={(e) => setTitle(e.target.value)} />
        </Field>
        <Field label="Video path on this server">
          <input
            className={inputClass}
            placeholder="/movies/sample.mp4"
            value={path}
            onChange={(e) => setPath(e.target.value)}
          />
        </Field>
        <Field label={episode ? "Series TMDB ID (optional)" : "Movie TMDB ID (optional)"}>
          <input
            className={inputClass}
            inputMode="numeric"
            value={tmdb}
            onChange={(e) => setTmdb(e.target.value)}
          />
        </Field>
        <Field label="Quality (optional)">
          <input
            className={inputClass}
            placeholder="1080p"
            value={quality}
            onChange={(e) => setQuality(e.target.value)}
          />
        </Field>
        {episode && (
          <>
            <Field label="Season">
              <input
                className={inputClass}
                inputMode="numeric"
                value={season}
                onChange={(e) => setSeason(e.target.value)}
              />
            </Field>
            <Field label="Episode">
              <input
                className={inputClass}
                inputMode="numeric"
                value={number}
                onChange={(e) => setNumber(e.target.value)}
              />
            </Field>
          </>
        )}
        <label className="flex gap-2 items-center">
          <input type="checkbox" checked={episode} onChange={(e) => setEpisode(e.target.checked)} />
          TV episode
        </label>
        <Button
          disabled={!valid}
          onClick={() =>
            review({
              title: title.trim(),
              path,
              quality,
              tmdb_id: Number(tmdb),
              ...(episode ? { season: Number(season), episode: Number(number) } : {}),
            })
          }
        >
          Review this entry
        </Button>
      </div>
    </details>
  );
}
