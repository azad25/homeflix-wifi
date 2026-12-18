"use client";

import { useEffect, useMemo, useState } from "react";
import { getApiUrl } from "@/lib/api";
import { useNavigate } from "@/hooks/useNavigate";
import { ispHref, type ISPTitle } from "@/lib/ispLibrary";
import { mediaBackdropUrl, mediaLogoUrl, mediaMeta, mediaPosterUrl, mediaYouTubeKey } from "@/lib/mediaArt";
import { movieSlides } from "@/lib/movieSlides";
import type { Media } from "@/types/media";
import { libraryRows } from "../widgets/LibraryMix";
import { loadShelf, loadTrailer, type ShelfItem } from "./TMDBShelf";
import TVHero, { type TVHeroSlide } from "./TVHero";

type Slide = TVHeroSlide & { year?: number; tmdb?: number };
const resolve = (id?: number) => id ? () => loadTrailer("movie", id) : undefined;

export default function MoviesHero({ latest, onPlay, paused }: {
  latest: ISPTitle[]; onPlay: (movie: Media) => void; paused: boolean;
}) {
  const navigate = useNavigate();
  const [local, setLocal] = useState<Media[]>([]);
  const [trending, setTrending] = useState<ShelfItem[]>([]);
  useEffect(() => {
    let live = true;
    libraryRows("/api/media/movies").then(rows => {
      if (live) setLocal(rows.filter(m => m.title && m.id)
        .sort((a,b) => (b.year || 0) - (a.year || 0) || b.id - a.id));
    });
    loadShelf("trending-movies").then(({items}) => { if (live) setTrending(items); });
    return () => { live = false; };
  }, []);

  const slides = useMemo(() => movieSlides<Slide>([
    local.map(m => ({
      id: "/movie/" + m.id, title: m.title, year: m.year, tmdb: m.tmdb_id,
      overview: m.description, backdrop: mediaBackdropUrl(m), poster: mediaPosterUrl(m) || null, logo: mediaLogoUrl(m),
      meta: mediaMeta(m), play: () => onPlay(m),
      previewClip: m.preview_clip_path ? getApiUrl() + "/api/preview-clips/" + m.id : null,
      trailerKey: mediaYouTubeKey(m), resolveTrailer: resolve(m.tmdb_id),
    })),
    latest.filter(m => m.title && m.banner && m.season == null).map(m => {
      const href = ispHref(m);
      const id = Number(href.match(/^\/movie\/(\d+)$/)?.[1]);
      return {
        id: href, title: m.title, year: m.year, tmdb: m.trailer_match,
        overview: m.description, backdrop: m.banner, poster: m.poster || null, logo: m.logo,
        meta: [m.year, m.genres?.split(/[,|·]/)[0], m.quality],
        trailerKey: m.trailer || null, resolveTrailer: resolve(m.trailer_match),
        play: id >= 1600000002 && id <= 2147483647
          ? () => onPlay({id, title:m.title, type:"movie", year:m.year, description:m.description, tmdb_backdrop_url:m.banner})
          : undefined,
      };
    }),
    trending.filter(m => m.title && m.media_type === "movie" && m.backdrop_path && !m.local_id).map(m => ({
      id: "/tmdb-movie/" + m.id + "?type=movie", tmdb: m.id, title: m.title,
      year: Number(m.date?.slice(0,4)), overview: m.overview,
      backdrop: "https://image.tmdb.org/t/p/w1280" + m.backdrop_path,
      poster: m.poster_path ? "https://image.tmdb.org/t/p/w342" + m.poster_path : null,
      meta: [m.date?.slice(0,4), m.rating ? "★ " + m.rating.toFixed(1) : null],
      resolveTrailer: resolve(m.id),
    })),
  ]), [local, latest, trending, onPlay]);

  if (!slides.length) return <div className="h-20"/>;
  return <TVHero slides={slides} previews={!paused} onSecondary={slide => navigate.push(slide.id)}/>;
}
