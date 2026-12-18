"use client";

import { useEffect, useState } from "react";
import { ChevronRight } from "lucide-react";
import StreamHover from "./StreamHover";
import TVShelf from "@/components/tv/TVShelf";
import TVArtworkCard from "@/components/tv/TVArtworkCard";
import { ispData, ispHref, ispKey, ispItem, queryString, type ISPPage, type ISPQuery, type ISPTitle } from "@/lib/ispLibrary";
import { TileTrailerLayer, TileTrailerSound, useTileTrailer } from "@/components/tv/TileTrailer";

export function useISP(query: ISPQuery) {
  const params = queryString(query);
  const [result, set] = useState<{ key: string; data?: ISPPage; failed?: boolean }>();
  useEffect(() => {
    const controller = new AbortController();
    const timer = setTimeout(() => {
      ispData<ISPPage>("titles?" + params, controller.signal)
        .then(data => { if (!controller.signal.aborted) set({ key: params, data }); })
        .catch(() => { if (!controller.signal.aborted) set({ key: params, failed: true }); });
    }, query.q ? 300 : 0);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [params, query.q]);
  return result?.key === params ? result : undefined;
}

export function ISPTile({ item, resume = false, grid = false }: { item: ISPTitle; resume?: boolean; grid?: boolean }) {
  const tv = item.episode != null;
  const caption = [
    resume && tv ? "S" + item.season + " E" + item.episode : tv ? "TV Series" : "Movie",
    item.year || "", !tv && item.quality, item.rating ? "★ " + item.rating.toFixed(1) : "",
  ].filter(Boolean).join(" · ");
  return <StreamHover title={item.title} href={ispHref(item)} image={item.banner || item.poster} series={tv} trailer={item.trailer} match={item.trailer_match}
    stream={ispItem(item) + "/stream"}>
    <TVArtworkCard
    title={item.title}
    href={ispHref(item)}
    className={grid ? "!w-full !max-w-none min-w-0" : ""}
    variant={resume ? "landscape" : "poster"}
    image={resume ? item.banner || item.poster : item.poster || item.banner}
    caption={caption}
    progress={resume && item.duration ? item.position / item.duration : undefined}
    logo={resume ? item.logo : undefined}
  /></StreamHover>;
}

/**
 * "More Like This" for a title on the ISP catalog, as a bento grid: one large
 * tile, a pair of wide ones, the rest posters. The server picks the titles:
 * the same kind (films with films, series with series), sharing genres, cast
 * or director, with the best rated of the same kind when few share anything.
 * `item` is the catalog row or the virtual id the regular pages use.
 */
export function RelatedStreams({ item }: { item: number | string }) {
  const [items, setItems] = useState<ISPTitle[] | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    setItems(null);
    ispData<ISPPage>("related/" + encodeURIComponent(String(item)), controller.signal)
      .then(d => { if (!controller.signal.aborted) setItems(d.items || []); })
      .catch(() => { if (!controller.signal.aborted) setItems([]); });
    return () => controller.abort();
  }, [item]);
  if (!items?.length) return null;
  // Its hover trailers stay muted and never take the title's hero sound,
  // unless the user taps a tile's own sound button.
  return <section data-hfx-trailer="user" className="tv-gutter relative z-10 my-10">
    <h2 className="tv-shelf-title">More Like This</h2>
    <div className="mt-4 grid grid-flow-row-dense grid-cols-2 auto-rows-[7.5rem] gap-2.5 sm:grid-cols-4 sm:auto-rows-[8.5rem] md:gap-3 lg:grid-cols-6 lg:auto-rows-[9.5rem]">
      {items.map((v, i) => <BentoTile key={ispKey(v)} item={v} shape={i === 0 ? "large" : i === 5 || i === 6 || i === 13 || i === 14 ? "wide" : "poster"} />)}
    </div>
  </section>;
}

type BentoShape = "large" | "wide" | "poster";

function BentoTile({ item, shape }: { item: ISPTitle; shape: BentoShape }) {
  const tv = item.episode != null || item.season != null;
  const landscape = shape !== "poster";
  const images = (landscape ? [item.banner, item.poster] : [item.poster, item.banner]).filter(Boolean) as string[];
  const [idx, setIdx] = useState(0);
  const src = images[idx];
  const trailer = useTileTrailer({ trailer: item.trailer || null, tmdb: item.trailer_match || null, series: tv });
  const caption = [item.year || "", tv ? "TV Series" : "Movie", item.rating ? "★ " + item.rating.toFixed(1) : ""].filter(Boolean).join(" · ");
  const span = shape === "large" ? "col-span-2 row-span-2" : shape === "wide" ? "col-span-2 row-span-1" : "col-span-1 row-span-2";
  return <div className={"relative " + span} onMouseEnter={trailer.start} onMouseLeave={trailer.stop} onFocus={trailer.start} onBlur={trailer.stop}>
    <a href={ispHref(item)} title={item.title} aria-label={[item.title, caption].filter(Boolean).join(", ")}
      className="group absolute inset-0 block overflow-hidden rounded-lg bg-[#1b1b1d] outline-none ring-white transition-transform duration-200 hover:z-10 hover:scale-[1.03] hover:ring-[3px] focus-visible:z-10 focus-visible:scale-[1.03] focus-visible:ring-[3px]">
      {src
        ? <img src={src} alt="" loading="lazy" decoding="async" onError={() => setIdx(n => n + 1)} className="absolute inset-0 h-full w-full object-cover" />
        : <div className="absolute inset-0 flex items-center justify-center bg-gradient-to-br from-zinc-800 to-zinc-900 p-3 text-center text-sm font-semibold text-white/60">{item.title}</div>}
      <TileTrailerLayer trailer={trailer} portrait={!landscape} />
      <div className={"pointer-events-none absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/90 via-black/50 to-transparent p-2.5 pt-10 transition-opacity duration-200 " + (shape === "poster" ? "opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100" : "")}>
        <p className={"line-clamp-2 font-semibold leading-tight text-white " + (shape === "large" ? "text-lg md:text-xl" : "text-[13px]")}>{item.title}</p>
        <p className="mt-0.5 truncate text-[11px] text-white/70">{caption}</p>
      </div>
    </a>
    <TileTrailerSound trailer={trailer} className="absolute right-1.5 top-1.5 z-20" />
  </div>;
}

type LatestHandler = (items: ISPTitle[]) => void;

export default function ISPShelf({ title, onItems, ...query }: ISPQuery & { title: string; onItems?: LatestHandler }) {
  const result = useISP(query);
  const items = result?.data?.items;
  useEffect(() => { if (items) onItems?.(items); }, [items, onItems]);
  if (!items?.length) return null;
  const params = queryString(query);
  return <TVShelf title={title} className="relative z-10 my-8"
    action={<a className="inline-flex shrink-0 items-center text-sm font-semibold text-white/75 hover:text-white" href={"/isp?" + params}>
      See all <ChevronRight size={16} />
    </a>}>
    {items.map(i => <ISPTile key={ispKey(i)} item={i} resume={query.surface === "continue" || query.surface === "episodes"} />)}
  </TVShelf>;
}

export function ISPHome({onLatest}: {onLatest?: LatestHandler}) {
  // Continue Watching and My List already include these titles.
  return <>
    <ISPShelf onItems={onLatest} title="New Releases to Stream" surface="latest" kind="movie" />
    <ISPShelf title="English-Language Movies" surface="latest" language="en" kind="movie" />
    <ISPShelf title="Recently Added Movies to Stream" surface="home" kind="movie" />
    <ISPShelf title="New Episodes to Stream" surface="episodes" kind="tv" />
    <ISPShelf title="English-Language Series" surface="latest" language="en" kind="tv" />
    <ISPShelf title="TV Shows to Stream" surface="home" kind="tv" />
    <ISPShelf title="Top Rated to Stream" surface="recommended" />
  </>;
}
