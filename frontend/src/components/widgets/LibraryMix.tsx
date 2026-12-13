"use client";

import { useEffect, useMemo, useState } from "react";
import { apiCall, getApiUrl } from "@/lib/api";
import { mediaBackdropUrl, mediaLogoUrl, mediaPosterUrl } from "@/lib/mediaArt";
import { ispHref, ispItem, type ISPTitle } from "@/lib/ispLibrary";
import { mixLibrary, type LibraryCard, type LibraryKind, type LibraryStyle } from "@/lib/mixLibrary";
import type { Media } from "@/types/media";
import { useISP } from "@/components/isp/ISPShelf";
import StreamHover from "@/components/isp/StreamHover";
import TVArtworkCard from "@/components/tv/TVArtworkCard";
import TVShelf from "@/components/tv/TVShelf";

type Row = Media & {external_href?:string; preview_episode_id?: number; trailer_match?: number};
const pending = new Map<string,Promise<Row[]>>();
export function libraryRows(path: string) {
  const existing = pending.get(path);
  if (existing) return existing;
  const request = apiCall(path).then(data => Array.isArray(data) ? data : [])
    .catch(() => []).finally(() => pending.delete(path));
  pending.set(path, request);
  return request;
}

export function libraryCard(m: Row, series = m.type === "series" || m.type === "tv"): LibraryCard {
  return {
    id:m.id, series, title:m.title, year:m.year, rating:m.rating,
    href: m.external_href && /^\/movie\/\d+$/.test(m.external_href) ? m.external_href : (series ? "/tv-series/" : "/movie/")+m.id,
    genre:m.genre_names?.[0] || m.genres?.[0]?.name, overview:m.description,
    banner: series ? m.tmdb_backdrop_url || getApiUrl()+"/api/series/"+m.id+"/backdrop" : mediaBackdropUrl(m),
    poster:mediaPosterUrl(m), logo:mediaLogoUrl(m), trailer:m.tmdb_trailer_url || m.trailer_url,
    match:m.trailer_match, previewId:m.preview_episode_id,
  };
}

function streamCard(item: ISPTitle): LibraryCard {
  return {
    id:item.id, title:item.title, series:item.episode != null || item.season != null,
    year:item.year, genre:item.genres?.split(/[,|·]/)[0], rating:item.rating,
    overview:item.description, href:ispHref(item), poster:item.poster, banner:item.banner,
    logo:item.logo, trailer:item.trailer, match:item.trailer_match, stream:ispItem(item)+"/stream",
  };
}

export function LibraryTile({item, style, rank, grid=false}: {
  item: LibraryCard; style:LibraryStyle; rank?:number; grid?:boolean;
}) {
  const portrait = style==="poster" || style==="ranked";
  const facts = [item.year, item.genre, item.rating ? "★ "+item.rating.toFixed(1) : null].filter(Boolean).join(" · ");
  return <StreamHover {...item} image={item.banner || item.poster} mediaId={item.stream ? undefined : item.id}>
    {style==="spotlight" ?
      <a href={item.href} aria-label={item.title} className="tv-card group relative block aspect-[16/10] w-[84vw] max-w-[640px] overflow-hidden rounded-[22px] bg-zinc-900 sm:w-[62vw] lg:w-[45vw]">
        <img src={item.banner || item.poster} alt="" loading="lazy" className="absolute inset-0 h-full w-full object-cover"/>
        <div className="absolute inset-0 bg-gradient-to-t from-black/95 via-black/30 to-transparent"/>
        <div className="absolute inset-x-0 bottom-0 p-5 md:p-7">
          <p className="mb-1 text-xs font-medium tracking-wide text-white/80">{facts}</p>
          <h3 className="line-clamp-2 text-2xl font-bold tracking-tight text-white md:text-3xl">{item.title}</h3>
          {item.overview && <p className="mt-2 hidden max-w-lg text-sm leading-relaxed text-white/75 sm:line-clamp-2">{item.overview}</p>}
        </div>
      </a> :
      <div className={style==="ranked" ? "relative pl-10 md:pl-14" : ""}>
        <TVArtworkCard key={item.href} title={item.title} href={item.href} variant={portrait?"poster":"landscape"}
          image={portrait ? item.poster || item.banner : item.banner || item.poster}
          logo={portrait ? undefined : item.logo} caption={facts}
          className={grid ? "!w-full !max-w-none" : ""}/>
        {style==="ranked" && <span aria-hidden className="mix-position">{rank}</span>}
      </div>}
  </StreamHover>;
}

export default function LibraryMix({title, subtitle, kind="mixed", style="landscape", limit=14, genre, onLatest, exclude=[]}: {
  title:string; subtitle?:string; kind?:LibraryKind; style?:LibraryStyle; limit?:number; genre?:string; exclude?:number[]; onLatest?:(items:ISPTitle[])=>void;
}) {
  const [local,setLocal] = useState<LibraryCard[]>([]);
  const ranking = style==="ranked";
  const external = useISP({surface:"latest",sort:ranking?"rating":undefined,kind:kind==="mixed"?undefined:kind,genre});
  useEffect(()=>{ if(external?.data?.items) onLatest?.(external.data.items); },[external?.data,onLatest]);
  useEffect(()=>{
    let live=true;
    const matches=(m:Row)=>!genre || [...(m.genre_names||[]),...(m.genres||[]).map(g=>g.name)]
      .some(g=>g?.toLowerCase()===genre.toLowerCase());
    Promise.all([kind==="tv"?[]:libraryRows("/api/media/movies"),kind==="movie"?[]:libraryRows("/api/series")])
      .then(([movies,shows])=>{
        if (!live) return;
        const cards = [...movies.filter(matches).map(m=>libraryCard(m,false)),...shows.filter(matches).map(m=>libraryCard(m,true))];
        cards.sort((a,b)=> (ranking ? (b.rating||0)-(a.rating||0) : 0) || (b.year||0)-(a.year||0) || b.id-a.id);
        setLocal(cards);
      });
    return ()=>{live=false;};
  },[kind,genre,ranking]);
  const remote=useMemo(()=> (external?.data?.items || []).map(streamCard),[external?.data]);
  const keep=(m:LibraryCard)=>!exclude.includes(Number(m.href.split("/").pop()));
  const cards=mixLibrary(local.filter(keep),remote.filter(keep),limit,ranking);
  if (!cards.length) return null;
  return <TVShelf title={title} subtitle={subtitle} className="library-mix">
    {cards.map((item,i)=><LibraryTile key={i} item={item} style={style} rank={i+1}/>)}
  </TVShelf>;
}
