"use client";

import { useState } from "react";
import { MessageSquareText, Play, Settings, SkipForward, X } from "lucide-react";
import type { Media } from "@/types/media";
import { getApiUrl } from "@/lib/api";
import NewMoviesPauseSection from "../NewMoviesPauseSection";

const glass = "inline-flex size-11 shrink-0 items-center justify-center rounded-full bg-white/10 ring-1 ring-white/20 backdrop-blur-xl transition hover:bg-white/20";

export default function PauseScreen({
  media, series, logo, time, duration, formatTime, resume, close, settings, subtitles, next, ended,
}: {
  media: Media; series: Media | null; logo?: string; time: number; duration: number;
  formatTime: (seconds: number) => string; resume: () => void; close: () => void;
  settings: () => void; subtitles: () => void; next?: () => void; ended: boolean;
}) {
  const [failedLogo, setFailedLogo] = useState("");
  const episode = media.type === "episode";
  const title = series?.title || media.title;
  const year = series?.year || media.year;
  const rating = series?.rating || media.rating;
  const genre = series?.genre_names?.[0] || media.genre_names?.[0];
  const description = media.description || media.long_desc || media.short_desc || series?.description;
  const poster = series?.tmdb_poster_url || (series?.poster_path && getApiUrl() + "/api/" + series.poster_path)
    || media.poster_url || media.tmdb_poster_url || getApiUrl() + "/api/posters/" + media.id;
  const showLogo = logo && failedLogo !== logo;

  return (
    <section aria-label={ended ? "Playback ended" : "Playback paused"} data-pause-screen=""
      className="absolute inset-0 z-40 flex cursor-default flex-col overflow-y-auto bg-black/65 text-white backdrop-blur-sm"
      style={{
        paddingTop: "max(12px, env(safe-area-inset-top))",
        paddingBottom: "max(16px, env(safe-area-inset-bottom))",
        paddingLeft: "max(5%, env(safe-area-inset-left))",
        paddingRight: "max(5%, env(safe-area-inset-right))",
      }}
      onClick={event => {
        if (!(event.target as Element).closest("button, [data-movie-row]")) resume();
      }}>
      <div className="mx-auto flex w-full max-w-6xl shrink-0 items-center justify-between">
        <span className="text-xs font-semibold uppercase tracking-[0.18em] text-white/70">{ended ? "Finished" : "Paused"}</span>
        <button type="button" aria-label="Close player" className={glass} onClick={close}><X /></button>
      </div>
      <div className="mx-auto my-auto flex w-full max-w-6xl shrink-0 flex-col gap-[clamp(16px,4vh,48px)] py-3">
        <div className="flex items-center justify-between gap-6">
          <div className="flex min-w-0 flex-1 flex-col gap-3 md:max-w-2xl md:gap-4 [@media(max-height:500px)]:gap-2">
            {showLogo && <img src={logo} alt={title} onError={() => setFailedLogo(logo)}
              className="hidden max-h-[11vh] max-w-[70%] self-start object-contain md:block" />}
            <h2 className={`line-clamp-2 break-words text-[clamp(24px,5vw,48px)] font-bold leading-[1.1] tracking-tight [@media(max-height:500px)]:text-2xl ${showLogo ? "md:hidden" : ""}`}>{title}</h2>
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm font-medium text-white/85 md:text-base">
              {!!year && <span>{year}</span>}
              {episode && <span>S{media.season_number} E{media.episode_number}</span>}
              {!!rating && <span className="text-amber-300">★ {rating.toFixed(1)}</span>}
              {genre && <span className="break-words">{genre}</span>}
            </div>
            {episode && media.episode_title && media.episode_title !== title &&
              <h3 className="line-clamp-2 text-base font-semibold">{media.episode_title}</h3>}
            {description && <p className="[@media(min-height:501px)]:line-clamp-3 break-words text-sm leading-relaxed text-white/75 md:text-base [@media(max-height:500px)]:hidden">{description}</p>}
            {duration > 0 && Number.isFinite(duration) && (
              <div className="flex items-center gap-3 text-xs tabular-nums text-white/80 md:text-sm">
                <span>{formatTime(time)}</span>
                <div className="h-1 flex-1 overflow-hidden rounded-full bg-white/25">
                  <div className="h-full bg-red-500" style={{ width: Math.min(time / duration * 100, 100) + "%" }} />
                </div>
                <span>{formatTime(duration)}</span>
              </div>
            )}
            <div className="flex flex-wrap items-center gap-3 pt-1">
              <button type="button" className="inline-flex h-11 items-center justify-center gap-2 rounded-full bg-white px-5 font-semibold text-black hover:bg-white/85" onClick={resume}>
                <Play className="size-5 fill-current" />{ended ? "Replay" : "Resume"}
              </button>
              {next && <button type="button" className={glass} aria-label="Next episode" onClick={next}><SkipForward /></button>}
              <button type="button" className={glass} aria-label="Audio & Subtitles" onClick={subtitles}><MessageSquareText /></button>
              <button type="button" className={glass} aria-label="Settings" onClick={settings}><Settings /></button>
            </div>
          </div>
          <button type="button" aria-label="Play from poster" onClick={resume}
            className="hidden shrink-0 overflow-hidden rounded-2xl shadow-2xl ring-1 ring-white/20 md:block [@media(max-height:650px)]:hidden">
            <img src={poster} alt="" className="aspect-[2/3] w-[min(22vw,23vh)] object-cover"
              onError={e => { e.currentTarget.parentElement?.setAttribute("hidden", ""); e.currentTarget.style.display = "none"; }} />
          </button>
        </div>
        <NewMoviesPauseSection currentMediaId={media.id} currentTime={time} duration={duration} onClose={close} />
      </div>
    </section>
  );
}
