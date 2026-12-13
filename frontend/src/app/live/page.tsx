"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Heart, Search, Tv, Play, Radio, X, ChevronDown, Keyboard } from "lucide-react";
import Navbar from "@/components/Navbar";
import { usePageTitle } from "@/hooks/usePageTitle";
import { getApiUrl } from "@/lib/api";
import LivePlayer, { LiveChannel } from "@/components/live/LivePlayer";

interface Facet {
  code: string;
  count: number;
}

const flag = (cc: string) =>
  cc.length === 2 && cc !== "ZZ"
    ? String.fromCodePoint(...cc.toUpperCase().split("").map((c) => 0x1f1e6 + c.charCodeAt(0) - 65))
    : cc === "INT"
      ? "🌐"
      : "📺";

let regionNames: Intl.DisplayNames | null = null;
const countryName = (cc: string) => {
  if (cc === "ZZ") return "My Channels";
  if (cc === "INT") return "International";
  try {
    regionNames = regionNames || new Intl.DisplayNames(["en"], { type: "region" });
    return regionNames.of(cc) || cc;
  } catch {
    return cc;
  }
};
const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

const LS_LAST = "homeflix_live_last";
const LS_FAVS = "homeflix_live_favs";
const readLS = (k: string) => {
  try {
    return window.localStorage.getItem(k);
  } catch {
    return null;
  }
};
const writeLS = (k: string, v: string) => {
  try {
    window.localStorage.setItem(k, v);
  } catch {
    /* private mode */
  }
};

export default function LiveTVPage() {
  usePageTitle("Live TV");
  const [all, setAll] = useState<LiveChannel[] | null>(null);
  const [countries, setCountries] = useState<Facet[]>([]);
  const [categories, setCategories] = useState<Facet[]>([]);
  const [enabled, setEnabled] = useState(true);
  const [syncing, setSyncing] = useState(false);
  const [error, setError] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [favoritesOnly, setFavoritesOnly] = useState(false);
  const [country, setCountry] = useState<string>("");
  const [category, setCategory] = useState<string>("");
  const [query, setQuery] = useState("");
  const [favs, setFavs] = useState<string[]>([]);
  const [current, setCurrent] = useState<LiveChannel | null>(null);
  const playerRef = useRef<HTMLElement>(null);
  const listRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    let alive = true;
    let timer: number | undefined;
    setError(false);
    const load = async () => {
      try {
        // The web guide keeps channel-number order and has its own Favorites
        // filter; the TV app gets favourites first from the plain endpoint.
        const res = await fetch(`${getApiUrl()}/api/livetv/channels?order=number`, { cache: "no-store" });
        if (!res.ok) throw new Error();
        const d = await res.json();
        if (!alive) return;
        let serverFavs: string[] = d.favorites || [];
        // Favourites used to live only in this browser: move them to the
        // server once, so the TV app sees them too.
        let local: string[] = [];
        try {
          local = JSON.parse(readLS(LS_FAVS) || "[]");
        } catch {
          /* ignore */
        }
        const missing = local.filter((id) => !serverFavs.includes(id));
        if (missing.length) {
          const r = await fetch(`${getApiUrl()}/api/livetv/favorites`, {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ ids: missing }),
          }).catch(() => null);
          if (r?.ok) {
            serverFavs = (await r.json()).favorites || serverFavs;
            writeLS(LS_FAVS, "[]");
          }
        } else if (local.length) {
          writeLS(LS_FAVS, "[]");
        }
        if (!alive) return;
        setFavs(serverFavs);
        setEnabled(d.enabled !== false);
        setSyncing(!!d.syncing);
        setAll(d.channels || []);
        setCountries(d.countries || []);
        setCategories(d.categories || []);
        if (d.syncing && !(d.channels || []).length) timer = window.setTimeout(load, 5000); // first sync in progress
      } catch {
        if (alive) { setAll([]); setError(true); }
      }
    };
    load();
    return () => {
      alive = false;
      window.clearTimeout(timer);
    };
  }, [attempt]);

  // Resume the last channel, like a TV does.
  useEffect(() => {
    if (!all || current || !enabled) return;
    const last = readLS(LS_LAST);
    const ch = all.find((c) => c.id === last) || null;
    if (ch) setCurrent(ch);
  }, [all, current, enabled]);

  const visible = useMemo(() => {
    if (!all) return [];
    const q = query.trim().toLowerCase();
    return all.filter(
      (c) =>
        (!favoritesOnly || favs.includes(c.id)) && (!country || c.country === country) &&
        (!category || (c.categories || []).includes(category)) &&
        (!q || c.name.toLowerCase().includes(q) || String(c.number).startsWith(q))
    );
  }, [all, country, category, query, favs, favoritesOnly]);

  const tune = useCallback((ch: LiveChannel | null) => {
    if (!ch) return;
    setCurrent(ch);
    if (playerRef.current && playerRef.current.getBoundingClientRect().top < 0) {
      playerRef.current.scrollIntoView({ block: "start" });
    }
    writeLS(LS_LAST, ch.id);
  }, []);

  // Favourites are saved on the server (shared with the TV app).
  const toggleFav = (id: string) => {
    const on = !favs.includes(id);
    setFavs((f) => (on ? [...f, id] : f.filter((x) => x !== id))); // optimistic
    fetch(`${getApiUrl()}/api/livetv/favorites/${encodeURIComponent(id)}`, { method: on ? "PUT" : "DELETE" })
      .then((r) => (r.ok ? r.json() : Promise.reject()))
      .then((d) => setFavs(d.favorites || []))
      .catch(() => setFavs((f) => (on ? f.filter((x) => x !== id) : [...f, id]))); // roll back
  };

  // Scroll only the guide. Tuning a channel must not move the video offscreen.
  useEffect(() => {
    const list = listRef.current;
    if (!list) return;
    const row = current && list.querySelector<HTMLElement>(`[data-ch="${CSS.escape(current.id)}"]`);
    if (!row) { list.scrollTop = 0; return; }
    const box = list.getBoundingClientRect();
    const rect = row.getBoundingClientRect();
    if (rect.top < box.top) list.scrollTop += rect.top - box.top;
    else if (rect.bottom > box.bottom) list.scrollTop += rect.bottom - box.bottom;
  }, [current, visible]);

  const featured = visible.find(ch => favs.includes(ch.id)) || visible[0];
  const reset = () => { setCountry(""); setCategory(""); setQuery(""); setFavoritesOnly(false); };
  const message = error ? "Couldn’t load channels." : !enabled ? "Live TV is off in Settings."
    : syncing && !all?.length ? "Updating the channel guide…"
    : !all?.length ? "No channels available."
    : favoritesOnly && !favs.length ? "Select a heart to save a channel."
    : "No matching channels.";
  const filter = (label: string, options: Facet[], value: string, set: (code:string)=>void) => (
    <div className="relative min-w-0">
      <select aria-label={label} value={value} onChange={event => set(event.target.value)}
        className="tv-focus h-10 w-full appearance-none truncate rounded-xl bg-white/[.07] pl-3 pr-7 text-sm text-white/85">
        <option className="bg-zinc-900" value="">All {label.toLowerCase()}</option>
        {options.map(({code}) => <option className="bg-zinc-900" key={code} value={code}>
          {label === "Countries" ? countryName(code) : cap(code)}
        </option>)}
      </select>
      <ChevronDown className="pointer-events-none absolute right-2 top-3 h-4 w-4 text-white/60"/>
    </div>
  );

  return (
    <div className="min-h-screen bg-black text-white">
      <Navbar/>
      <main className="tv-gutter mx-auto max-w-[2000px] pb-16 pt-20 md:pt-24">
        <header className="mb-5 flex items-center justify-between gap-3">
          <h1 className="text-3xl font-bold tracking-tight md:text-5xl">Live TV</h1>
          {!!all?.length && <span className="text-sm text-white/60">{all.length} channels · {countries.length} regions</span>}
        </header>
        <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(344px,30%)] xl:gap-7">
          <section ref={playerRef} className="min-w-0 scroll-mt-20" aria-label="Live player">
            <div className={current ? "" : "hidden"}>
              <LivePlayer channel={current} channels={enabled ? (visible.length ? visible : all || []) : []}
                onTune={tune} favorites={favs} onToggleFavorite={toggleFav}/>
            </div>
            {current ? <>
              <div className="mt-4 flex items-center gap-4">
                <div className="min-w-0 grow">
                  <h2 className="truncate text-xl font-semibold tracking-tight md:text-2xl">{current.name}</h2>
                  <p className="mt-1 text-sm text-white/60">{["CH " + current.number, countryName(current.country), current.quality].filter(Boolean).join(" · ")}</p>
                </div>
                <button className="tv-focus grid h-11 w-11 shrink-0 place-items-center rounded-full bg-white/10 hover:bg-white/20"
                  aria-label="Favorite current channel" aria-pressed={favs.includes(current.id)} onClick={()=>toggleFav(current.id)}>
                  <Heart size={20} className={favs.includes(current.id) ? "fill-rose-400 text-rose-400" : ""}/>
                </button>
              </div>
            </> : (
              <div className="relative isolate flex aspect-video min-h-52 flex-col justify-end overflow-hidden rounded-3xl bg-[#10141e] p-5 ring-1 ring-inset ring-white/10 md:p-10">
                <div className="absolute inset-0 -z-10 bg-[radial-gradient(ellipse_at_80%_35%,#355d80,transparent_55%),linear-gradient(125deg,#10141e,#1b2639)]"/>
                <Radio aria-hidden className="absolute right-[5%] top-[10%] -z-10 h-4/5 w-2/5 text-white/10" strokeWidth={0.65}/>
                {all === null ? <span className="animate-pulse">Loading channels…</span> : featured && enabled ? <>
                  <p className="mb-2 text-sm font-medium text-white/70">CH {featured.number} · {countryName(featured.country)}</p>
                  <h2 className="line-clamp-2 text-2xl font-bold tracking-tight md:text-5xl">{featured.name}</h2>
                  <button onClick={()=>tune(featured)} className="tv-btn tv-btn-primary mt-5 self-start">
                    <Play size={16} fill="currentColor"/> Watch live
                  </button>
                </> : <span>{message}</span>}
              </div>
            )}
            {current && <div className="mt-5 hidden flex-wrap items-center gap-4 text-xs text-white/50 lg:flex">
              <Keyboard size={18}/><span>F · Full screen</span><span>PgUp / PgDn · Channel</span><span>M · Mute</span><span>Backspace · Last channel</span>
            </div>}
          </section>
          <aside className="flex min-h-0 min-w-0 flex-col rounded-3xl bg-[#121214] p-3 ring-1 ring-inset ring-white/10 lg:h-[clamp(480px,calc(100dvh-13rem),850px)]" aria-label="Channel guide">
            <div className="flex items-center justify-between px-2 py-2">
              <h2 className="text-lg font-semibold tracking-tight">Channel guide</h2>
              <span className="text-sm tabular-nums text-white/50" aria-live="polite">{visible.length}</span>
            </div>
            <div className="mb-3 mt-1 flex rounded-full bg-white/[.07] p-1">
              {["All channels","Favorites"].map((label,i)=><button key={label} aria-pressed={favoritesOnly===!!i}
                onClick={()=>setFavoritesOnly(!!i)} className="tv-focus flex flex-1 items-center justify-center gap-2 rounded-full py-2 text-sm font-semibold text-white/70 aria-pressed:bg-white aria-pressed:text-black">
                {i===1 && <Heart size={14}/>}{label}
              </button>)}
            </div>
            <div className="relative">
              <Search className="pointer-events-none absolute left-3 top-3 h-4 w-4 text-white/50"/>
              <input value={query} onChange={e=>setQuery(e.target.value)} aria-label="Search channels" placeholder="Channel name or number"
                className="tv-focus h-10 w-full rounded-xl bg-white/[.07] px-10 text-base placeholder:text-white/40"/>
              {query && <button aria-label="Clear search" className="absolute right-0 top-0 p-3" onClick={()=>setQuery("")}><X size={16}/></button>}
            </div>
            <div className="my-2 grid grid-cols-2 gap-2">
              {filter("Countries",countries,country,setCountry)}
              {filter("Categories",categories,category,setCategory)}
            </div>
            <div ref={listRef} className="mt-1 min-h-0 max-h-[55dvh] overflow-y-auto overscroll-contain scrollbar-thin lg:max-h-none lg:flex-1">
              {all === null ? <div className="h-48 animate-pulse rounded-2xl bg-white/5"/> :
                !visible.length || !enabled ? <div className="py-12 text-center text-sm text-white/65">
                  {message}
                  {error ? <button className="mx-auto mt-3 block text-white" onClick={()=>setAttempt(n=>n+1)}>Retry</button>
                    : !!all.length && enabled && <button className="mx-auto mt-3 block text-white" onClick={reset}>Reset filters</button>}
                </div> : visible.map(ch=>{
                  const active = current?.id === ch.id;
                  const saved = favs.includes(ch.id);
                  return <div key={ch.id} data-ch={ch.id} className={`flex items-center rounded-2xl transition-colors ${active ? "bg-white/[.14]" : "hover:bg-white/[.06]"}`}>
                    <button className="tv-focus flex min-w-0 flex-1 items-center gap-3 rounded-xl py-3 pl-1 text-left" onClick={()=>tune(ch)} aria-current={active || undefined}>
                      <span className="w-8 shrink-0 text-right text-xs tabular-nums text-white/50">{ch.number}</span>
                      <span className="grid h-10 w-12 shrink-0 place-items-center overflow-hidden rounded-lg bg-white/95">
                        {ch.logo ? <img src={ch.logo} alt="" loading="lazy" className="h-10 w-12 object-contain p-1"/> : <Tv className="text-black/60" size={19}/>}
                      </span>
                      <span className="min-w-0">
                        <span className="flex items-center gap-1.5 text-sm font-semibold">
                          {active && <Radio className="shrink-0 text-rose-400" size={15}/>}<span className="truncate">{ch.name}</span>
                        </span>
                        <span className="mt-0.5 block truncate text-xs text-white/55">{flag(ch.country)} {[countryName(ch.country),ch.categories?.[0] && cap(ch.categories[0]),ch.quality].filter(Boolean).join(" · ")}</span>
                      </span>
                    </button>
                    <button aria-label={"Favorite "+ch.name} aria-pressed={saved} onClick={()=>toggleFav(ch.id)} className="tv-focus grid h-11 w-11 shrink-0 place-items-center rounded-full text-white/40 hover:text-white">
                      <Heart size={17} className={saved?"fill-rose-400 text-rose-400":""}/>
                    </button>
                  </div>;
                })}
            </div>
          </aside>
        </div>
      </main>
    </div>
  );
}
