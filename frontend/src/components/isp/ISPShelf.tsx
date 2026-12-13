"use client";

import { useEffect, useState } from "react";
import { ChevronRight } from "lucide-react";
import StreamHover from "./StreamHover";
import TVShelf from "@/components/tv/TVShelf";
import TVArtworkCard from "@/components/tv/TVArtworkCard";
import { ispData, ispHref, ispKey, ispItem, queryString, type ISPPage, type ISPQuery, type ISPTitle } from "@/lib/ispLibrary";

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

export function RelatedStreams({title,genre,kind}:{title:string;genre?:string;kind:"tv"|"movie"}) {
  const data=useISP({surface:"related",kind,genre:genre?.trim()});
  const items=data?.data?.items.filter(v=>v.title.trim().toLowerCase()!==title.trim().toLowerCase());
  if (!items?.length) return data?.data && genre ? <RelatedStreams kind={kind} title={title}/> : null;
  return <TVShelf title="More Like This" className="relative z-10 my-8">
    {items.map(item=><ISPTile key={ispKey(item)} item={item}/>)}
  </TVShelf>;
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
