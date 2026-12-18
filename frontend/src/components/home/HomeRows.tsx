"use client";

import React, { useEffect, useState } from "react";
import TVShelf from "@/components/tv/TVShelf";
import TVArtworkCard from "@/components/tv/TVArtworkCard";
import { homeBackdrop, homeHref, homeLogo, homePoster, loadHomeFeed, type HomeFeed, type HomeItem, type HomeRow } from "@/lib/homeFeed";

const facts = (it: HomeItem) =>
  it.reason || [it.year, it.genre_names?.[0], it.rating ? "★ " + it.rating.toFixed(1) : null].filter(Boolean).join(" · ");

function Tile({ it, style, rank, priority }: { it: HomeItem; style: HomeRow["style"]; rank: number; priority: boolean }) {
  const href = homeHref(it);
  if (style === "spotlight") {
    const meta = [it.year, it.genre_names?.[0], it.rating ? "★ " + it.rating.toFixed(1) : null].filter(Boolean).join(" · ");
    return (
      <a href={href} aria-label={it.title} className="tv-card group relative block aspect-[16/10] w-[84vw] max-w-[640px] overflow-hidden rounded-[22px] bg-zinc-900 sm:w-[62vw] lg:w-[45vw]">
        <img src={homeBackdrop(it) || homePoster(it)} alt="" loading={priority ? "eager" : "lazy"} className="absolute inset-0 h-full w-full object-cover" />
        <div className="absolute inset-0 bg-gradient-to-t from-black/95 via-black/30 to-transparent" />
        <div className="absolute inset-x-0 bottom-0 p-5 md:p-7">
          <p className="mb-1 text-xs font-medium tracking-wide text-white/80">{meta}</p>
          <h3 className="line-clamp-2 text-2xl font-bold tracking-tight text-white md:text-3xl">{it.title}</h3>
          {it.description && <p className="mt-2 hidden max-w-lg text-sm leading-relaxed text-white/75 sm:line-clamp-2">{it.description}</p>}
        </div>
      </a>
    );
  }
  if (style === "ranked") {
    return (
      <div className="relative pl-10 md:pl-14">
        <TVArtworkCard title={it.title} href={href} variant="poster" image={homePoster(it) || homeBackdrop(it)} caption={facts(it)} priority={priority} />
        <span aria-hidden className="pointer-events-none absolute bottom-[3.3rem] left-0 z-[3] text-[clamp(5.5rem,10vw,9rem)] font-extrabold leading-[.84] tracking-[-.105em] text-[#f5f5f7] [text-shadow:0_4px_18px_rgb(0_0_0/.5)]">
          {rank}
        </span>
      </div>
    );
  }
  return <TVArtworkCard title={it.title} href={href} image={homeBackdrop(it) || homePoster(it)} logo={homeLogo(it)} caption={facts(it)} priority={priority} />;
}

/**
 * The Home rows from GET /api/home/feed: Recommended for you, New releases,
 * Recently added, Series for you and Top rated. Each row holds only what its
 * name says. `only` picks rows by id, in that order; `hover` can wrap a card
 * (the trailer preview on hover).
 */
export default function HomeRows({
  only,
  hover,
  className = "space-y-9 md:space-y-12",
}: {
  only?: string[];
  hover?: (item: HomeItem, card: React.ReactNode) => React.ReactNode;
  className?: string;
}) {
  const [feed, setFeed] = useState<HomeFeed | null>(null);
  useEffect(() => {
    let live = true;
    loadHomeFeed().then((f) => live && setFeed(f));
    return () => {
      live = false;
    };
  }, []);
  if (!feed) return null;
  const rows = only ? only.map((id) => feed.rows.find((r) => r.id === id)).filter((r): r is HomeRow => !!r) : feed.rows;
  if (!rows.length) return null;
  return (
    <div className={className}>
      {rows.map((row, ri) => (
        <TVShelf key={row.id} title={row.title} subtitle={row.subtitle} className="library-mix">
          {row.items.map((it, i) => {
            const card = <Tile it={it} style={row.style} rank={i + 1} priority={ri === 0 && i < 4} />;
            return <React.Fragment key={homeHref(it)}>{hover ? hover(it, card) : card}</React.Fragment>;
          })}
        </TVShelf>
      ))}
    </div>
  );
}
