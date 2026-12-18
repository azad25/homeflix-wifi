"use client";

import React from "react";
import TVShelf from "@/components/tv/TVShelf";
import TVArtworkCard from "@/components/tv/TVArtworkCard";
import { getApiUrl } from "@/lib/api";
import { mediaBackdropUrl } from "@/lib/mediaArt";
import { useContinueWatching, type ContinueItem } from "@/lib/continueWatching";
import type { Media } from "@/types/media";

interface Props {
  title?: string;
  /** "tv" shows episodes only, "movie" everything else. */
  kind?: "tv" | "movie";
  /** Plays the title from where it was left, on any device. */
  onPlay: (media: Media, at: number) => void;
  className?: string;
}

const art = (it: ContinueItem) => {
  const m = it.media as any;
  const api = getApiUrl();
  if (m.type === "episode") {
    if (m.episode_still_path) return `${api}/api/episode-stills/${m.id}`;
    if (m.tmdb_backdrop_url) return m.tmdb_backdrop_url;
    return `${api}/api/series/${m.series_id || m.id}/backdrop`;
  }
  return mediaBackdropUrl(m);
};

const caption = (it: ContinueItem) => {
  const m = it.media as any;
  const left = Math.max(0, (it.duration_seconds || 0) - (it.progress_seconds || 0));
  return (
    [
      m.type === "episode" && m.season_number && m.episode_number ? `S${m.season_number}:E${m.episode_number}` : null,
      left > 60 ? `${Math.round(left / 60)} min left` : null,
    ]
      .filter(Boolean)
      .join(" · ") || (m.type === "episode" ? m.episode_title : undefined)
  );
};

/** The shared, live Continue Watching row (same list on every device). */
export default function ContinueWatchingShelf({ title = "Continue Watching", kind, onPlay, className }: Props) {
  const list = useContinueWatching(kind);
  if (list.length === 0) return null;
  return (
    <TVShelf title={title} className={className}>
      {list.slice(0, 20).map((it, i) => {
        const m = it.media as any;
        return (
          <TVArtworkCard
            key={`cw-${it.media_id}`}
            title={m.type === "episode" ? m.series_title || m.series?.title || m.title : m.title}
            image={art(it)}
            caption={caption(it)}
            progress={it.duration_seconds ? it.progress_seconds / it.duration_seconds : undefined}
            priority={i < 4}
            onSelect={() => onPlay(it.media, it.progress_seconds || 0)}
          />
        );
      })}
    </TVShelf>
  );
}
