"use client";

import { useState, useEffect, useRef } from "react";
import type { Selection } from "./ExternalPlayer";
import { Button, Field, inputClass } from "../ui";

export type Entry = {
  title: string;
  captions?: { path: string; language: string }[];
  path: string;
  quality?: string;
  season?: number;
  episode?: number;
  tmdb_id?: number;
  year?: number;
  description?: string;
  genres?: string;
  language?: string;
  runtime?: number;
  rating?: number;
  poster_path?: string;
  banner_path?: string;
};
type Item = Entry & { id: number; checked_at?: string; range_ok: boolean };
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
export type Page = {
  source: {
    preference: string;
    last_import?: string;
    last_added: number;
    last_skipped: number;
    connected?: string;
  };
  summary: {
    movies: number;
    episodes: number;
    versions: number;
    passed: number;
    failed: number;
    posters: number;
    banners: number;
    descriptions: number;
  };
  cards: Card[];
  page: number;
  pages: number;
  total: number;
};
export type Filter = { q: string; kind: string };
export const initialFilter = { q: "", kind: "" };

function image(path: string | undefined, size: "w185" | "w780") {
  return path && /^\/[A-Za-z0-9_-]+\.(jpg|png|webp)$/.test(path)
    ? "https://image.tmdb.org/t/p/" + size + path
    : undefined;
}

type ArtLoader = (id: number, asset: string) => Promise<Blob>;
function Art({
  remote,
  tmdb,
  ispFirst,
  asset,
  load,
  initial,
}: {
  remote?: number;
  tmdb?: string;
  ispFirst: boolean;
  asset: "poster" | "banner";
  load: ArtLoader;
  initial: string;
}) {
  const box = useRef<HTMLSpanElement>(null);
  const [picture, setPicture] = useState<{ url: string; source: string } | null>(null);
  const [failed, setFailed] = useState(false);
  const loader = useRef(load);
  useEffect(() => {
    loader.current = load;
  }, [load]);
  useEffect(() => {
    let stopped = false,
      objectURL = "";
    const primary = ispFirst ? "ISP" : "TMDB";
    async function attempt(source: string) {
      if (stopped) return false;
      try {
        let url = tmdb;
        if (source === "ISP") {
          if (!remote) return false;
          const blob = await loader.current(remote, asset);
          if (stopped) return false;
          objectURL = URL.createObjectURL(blob);
          url = objectURL;
        }
        if (!url) return false;
        const img = new Image();
        img.src = url;
        await img.decode();
        if (!stopped) setPicture({ url, source });
        return true;
      } catch {
        return false;
      }
    }
    async function start() {
      if (!(await attempt(primary)) && !(await attempt(ispFirst ? "TMDB" : "ISP")) && !stopped)
        setFailed(true);
    }
    const observer = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting)) {
        observer.disconnect();
        void start();
      }
    });
    if (box.current) observer.observe(box.current);
    return () => {
      stopped = true;
      observer.disconnect();
      if (objectURL) URL.revokeObjectURL(objectURL);
    };
  }, [remote, tmdb, ispFirst, asset]);
  const poster = asset === "poster";
  if (failed && !poster) return null;
  return (
    <span
      ref={box}
      role="img"
      aria-label={(picture?.source || "No") + " " + asset}
      className={
        "relative grid place-items-center rounded-lg bg-cover bg-center bg-white/10 " +
        (poster ? "w-14 h-20 shrink-0" : "aspect-video max-w-lg")
      }
      style={picture ? { backgroundImage: "url(" + picture.url + ")" } : {}}
    >
      {picture ? (
        <span className="absolute bottom-1 left-1 rounded bg-black/75 px-1 text-[10px] text-white">
          {picture.source}
        </span>
      ) : (
        initial
      )}
    </span>
  );
}
function Status({ page }: { page: Page }) {
  const { summary: s, source } = page;
  const known = s.movies + s.episodes;
  return (
    <div className="space-y-2">
      <div className="grid grid-cols-3 gap-2">
        {[
          ["Movies", s.movies],
          ["Episodes", s.episodes],
          ["Versions", s.versions],
        ].map(([label, count]) => (
          <div className="rounded-xl bg-black/20 p-3" key={label}>
            <div className="text-lg font-semibold tabular-nums">{count.toLocaleString()}</div>
            <span className="text-xs text-white/60">{label}</span>
          </div>
        ))}
      </div>
      <div className="text-xs text-white/65">
        {source.connected && "HTTPS verified at setup · " + new Date(source.connected).toLocaleString()}
      </div>
      <div className="text-xs text-white/65">
        {source.last_import
          ? "Last approved scan · " +
            new Date(source.last_import).toLocaleString() +
            " · " +
            source.last_added +
            " added · " +
            source.last_skipped +
            " skipped"
          : "No recorded approved scan"}
      </div>
      <h4 className="pt-2 font-medium">Content status</h4>
      <p className="flex flex-wrap gap-x-4 gap-y-1 text-xs">
        <span className="text-emerald-300">{s.passed} range checks passed</span>
        <span className="text-amber-200">{s.failed} failed</span>
        <span>{s.versions - s.passed - s.failed} untested versions</span>
      </p>
      <p className="text-xs text-white/65">
        Available references across {known} titles · {s.posters} posters · {s.banners} banners ·{" "}
        {s.descriptions} descriptions
      </p>
    </div>
  );
}
export default function ExternalCatalog({
  page,
  enabled,
  filter,
  browse,
  refresh,
  probe,
  play,
  artwork,
  preference,
}: {
  page: Page;
  enabled: boolean;
  filter: Filter;
  browse: (filter: Filter, page: number) => void;
  refresh: (id: number) => void;
  artwork: ArtLoader;
  preference: (v: string) => void;
  play: (selection: Selection) => void;
  probe: (id: number, title: string) => void;
}) {
  const mode = page.source.preference || "tmdb";
  const [draft, setDraft] = useState(filter);
  const [expanded, setExpanded] = useState("");
  return (
    <div className="space-y-3">
      <Status page={page} />
      <label className="flex items-center justify-between flex-wrap gap-2 text-sm">
        Artwork and metadata
        <select
          className="rounded-xl bg-neutral-800 px-3 py-2"
          value={mode}
          onChange={(e) => preference(e.target.value)}
        >
          <option value="tmdb">TMDB first</option>
          <option value="isp">ISP first</option>
          <option value="isp_only">ISP only</option>
        </select>
      </label>
      <h4 className="font-medium pt-2">Scanned library</h4>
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
          const ispPoster = enabled ? card.versions.find((v) => v.poster_path)?.id : undefined;
          const ispBanner = enabled ? card.versions.find((v) => v.banner_path)?.id : undefined;
          const desc = card.versions.find((v) => v.description)?.description;
          const useISP = !!desc && (mode !== "tmdb" || !m?.overview);
          const overview = useISP ? desc : m?.overview;
          const prefer = (isp?: string | number, tmdb?: string | number) => {
            const useRemote = isp && (mode !== "tmdb" || !tmdb);
            const value = useRemote ? isp : tmdb;
            return value ? { value, origin: useRemote ? "ISP" : "TMDB" } : null;
          };
          const title = prefer(item.title, !item.episode ? m?.name : undefined);
          const facts = [
            [prefer(item.genres, m?.genres), ""],
            [prefer(item.language, m?.language), ""],
            [prefer(item.runtime, m?.runtime), " min"],
            [prefer(item.rating, m?.rating), "/10"],
          ] as const;
          const active = expanded === card.key;
          return (
            <div key={card.key} className="rounded-xl bg-black/20 p-3">
              <button
                type="button"
                className="flex w-full gap-3 text-left items-center"
                aria-expanded={active}
                onClick={() => setExpanded(active ? "" : card.key)}
              >
                <Art
                  key={"poster-" + ispPoster + poster}
                  remote={ispPoster}
                  load={artwork}
                  tmdb={poster}
                  asset="poster"
                  ispFirst={mode !== "tmdb"}
                  initial={item.title.slice(0, 1)}
                />
                <span className="min-w-0 flex-1">
                  <strong className="block break-words">
                    {title?.value} {item.episode ? "S" + item.season + " E" + item.episode : ""}{" "}
                    {item.year ? "(" + item.year + ")" : ""}
                  </strong>
                  {m && (
                    <span className="block text-white/70">
                      {item.episode ? m.name : title?.origin === "TMDB" ? item.title : m.name} · {m.date}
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
                  {(ispBanner || backdrop) && (
                    <Art
                      key={"banner-" + ispBanner + backdrop}
                      remote={ispBanner}
                      load={artwork}
                      tmdb={backdrop}
                      asset="banner"
                      ispFirst={mode !== "tmdb"}
                      initial=""
                    />
                  )}
                  {overview && (
                    <p>
                      <span className="mr-2 rounded bg-white/10 px-1.5 py-0.5 text-xs">
                        {useISP ? "ISP" : "TMDB"}
                      </span>
                      {overview}
                    </p>
                  )}
                  <div className="flex flex-wrap gap-2 text-xs text-white/75">
                    {facts.map(
                      ([fact, suffix], i) =>
                        fact && (
                          <span key={i} className="rounded bg-white/5 px-2 py-1">
                            {fact.value}
                            {suffix} · {fact.origin}
                          </span>
                        ),
                    )}
                  </div>
                  {enabled && mode !== "isp_only" && !!item.tmdb_id && (
                    <Button size="sm" onClick={() => refresh(item.id)}>
                      {m ? "Refresh" : "Load"} TMDB details
                    </Button>
                  )}
                  {card.versions.map((v) => (
                    <div className="flex flex-wrap gap-2 items-center" key={v.id}>
                      <div className="mr-auto min-w-0">
                        <strong>{v.quality || "Original"}</strong>
                        <p className="text-xs text-white/70">
                          {v.checked_at
                            ? (v.range_ok ? "Range check passed" : "Range check failed") +
                              " · " +
                              new Date(v.checked_at).toLocaleString()
                            : "Untested"}
                        </p>
                        <p className="break-all text-xs text-white/60">{v.path}</p>
                      </div>
                      {enabled && (
                        <>
                          <Button
                            size="sm"
                            variant="primary"
                            onClick={() => play({ item: v, preview: false })}
                          >
                            Play
                          </Button>
                          <Button size="sm" onClick={() => play({ item: v, preview: true })}>
                            Preview
                          </Button>
                          <Button size="sm" onClick={() => probe(v.id, v.title)}>
                            Test stream
                          </Button>
                        </>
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
  const [details, setDetails] = useState({ poster_path: "", banner_path: "", description: "" });
  const [captionPath, setCaptionPath] = useState("");
  const [language, setLanguage] = useState("en");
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
        {(["poster_path", "banner_path", "description"] as const).map((key, i) => (
          <Field
            key={key}
            label={
              ["ISP poster path (optional)", "ISP banner path (optional)", "ISP description (optional)"][i]
            }
          >
            <input
              className={inputClass}
              value={details[key]}
              onChange={(e) => setDetails({ ...details, [key]: e.target.value })}
            />
          </Field>
        ))}
        <Field label="Subtitle path (optional)">
          <input
            className={inputClass}
            placeholder="/subtitles/example.srt"
            value={captionPath}
            onChange={(e) => setCaptionPath(e.target.value)}
          />
        </Field>
        {captionPath && (
          <Field label="Subtitle language code">
            <input
              className={inputClass}
              placeholder="bn"
              value={language}
              onChange={(e) => setLanguage(e.target.value)}
            />
          </Field>
        )}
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
              ...details,
              ...(captionPath ? { captions: [{ path: captionPath.trim(), language: language.trim() }] } : {}),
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
