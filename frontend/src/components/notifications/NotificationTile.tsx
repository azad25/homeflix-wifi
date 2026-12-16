"use client";

import React, { useState, useEffect, useLayoutEffect, useRef, useMemo } from 'react';
import { Star, Volume2, VolumeX } from 'lucide-react';
import { Notification } from '@/types/notifications';
import { getApiUrl } from '@/lib/api';
import { loadYouTubeAPI } from '@/lib/youtube';
import { tileContentLayout, TileKind } from '@/lib/notificationMosaic';

interface NotificationTileProps {
  notification: Notification;
  size: TileKind;
  className?: string;
  onTrailerEnd?: () => void;
  onTrailerStart?: () => void;
  onTileClick?: () => void;
  /** @deprecated no longer used */
  autoPlayAudio?: boolean;
  /** Hero and large tiles may play a trailer or preview clip when allowed. */
  canPlayVideo?: boolean;
}

// Declare global YouTube types
declare global {
  interface Window {
    YT: any;
    onYouTubeIframeAPIReady: () => void;
    __initializedYTPlayers?: Set<string>;
  }
}

const useIsoLayoutEffect = typeof window !== 'undefined' ? useLayoutEffect : useEffect;

const TYPE_LABEL: Record<string, string> = {
  new_movies: 'New in Library',
  new_episodes: 'New Episodes',
  recently_added: 'Just Added',
  download_complete: 'Ready to Watch',
  movie_suggestion: 'For You',
  single_movie_suggestion: 'For You',
  genre_based: 'For You',
  watch_again: 'Watch Again',
  continue_watching: 'Continue Watching',
  tmdb_trending: 'Trending',
  local_trending: 'Popular at Home',
  tmdb_now_playing: 'In Theaters',
  tmdb_upcoming: 'Coming Soon',
  tmdb_coming_soon: 'Coming Soon',
  coming_soon: 'Coming Soon',
  tmdb_upcoming_tv: 'Coming to TV',
  tmdb_now_airing_tv: 'Now Airing',
};

// One accent colour per kind of update, used for the small dot in the caption.
const ACCENT: Record<string, string> = {
  trending: '#ff9f0a',
  new: '#30d158',
  recommended: '#ff375f',
  watchlist: '#64d2ff',
};

const clamp = (min: number, value: number, max: number) => Math.min(max, Math.max(min, value));

function formatTimestamp(timestamp: number) {
  const diff = Date.now() / 1000 - timestamp;
  if (diff < 60) return 'Just now';
  if (diff < 3600) return `${Math.floor(diff / 60)}m ago`;
  if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`;
  return `${Math.floor(diff / 86400)}d ago`;
}

const uniq = (urls: (string | null | undefined)[]) =>
  urls.filter((u, i, a): u is string => !!u && !!u.trim() && a.indexOf(u) === i);

// IDs from here up are ISP titles (the server's TV id space), not library media.
const ISP_ID_BASE = 1600000000;

function localId(n: Notification): number | null {
  if (n.movie_ids?.length && n.movie_ids[0] > 0) return n.movie_ids[0] < ISP_ID_BASE ? n.movie_ids[0] : null;
  const first = n.media_details?.[0];
  if (first?.source_type === 'local' && first.id && first.id < ISP_ID_BASE) return first.id;
  return null;
}

/** The server checks every tile's poster and backdrop (a title's own image,
 * not a stand-in). Guessed library asset paths are only for older feeds that
 * came with no artwork at all, so a tile never shows a wrong guess first. */
const hasServerArt = (n: Notification) =>
  !!(n.poster_url || n.backdrop_url || n.media_details?.[0]?.poster_url || n.media_details?.[0]?.backdrop_url);

/** Wide artwork, best first. */
function backdropCandidates(n: Notification, apiUrl: string): string[] {
  const id = hasServerArt(n) ? null : localId(n);
  return uniq([
    n.backdrop_url,
    n.media_details?.[0]?.backdrop_url,
    id ? `${apiUrl}/api/backdrops/${id}` : null,
    id ? `${apiUrl}/api/thumbnails/${id}` : null,
  ]);
}

/** Portrait artwork, best first. */
function posterCandidates(n: Notification, apiUrl: string): string[] {
  const id = hasServerArt(n) ? null : localId(n);
  return uniq([
    n.poster_url,
    n.media_details?.[0]?.poster_url,
    id ? `${apiUrl}/api/posters/${id}` : null,
  ]);
}

function logoCandidates(n: Notification, apiUrl: string): string[] {
  const id = localId(n);
  return uniq([n.logo_url, id ? `${apiUrl}/api/admin/assets/logo_${id}.png` : null]);
}

function isTVSeries(n: Notification) {
  return n.type === 'tmdb_upcoming_tv' || n.type === 'tmdb_now_airing_tv' || n.type === 'new_episodes' || !!n.series_id;
}

/** The tile's real size in CSS pixels (ignores hover and layout transforms). */
function useBoxSize(ref: React.RefObject<HTMLElement | null>) {
  const [size, setSize] = useState({ w: 0, h: 0 });
  useIsoLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const update = () => {
      const w = el.offsetWidth;
      const h = el.offsetHeight;
      setSize(s => (Math.abs(s.w - w) < 1 && Math.abs(s.h - h) < 1 ? s : { w, h }));
    };
    update();
    const observer = new ResizeObserver(update);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);
  return size;
}

const NotificationTile: React.FC<NotificationTileProps> = ({
  notification,
  size,
  className = '',
  onTrailerEnd,
  onTrailerStart,
  onTileClick,
  canPlayVideo = true,
}) => {
  const apiUrl = getApiUrl();
  const rootRef = useRef<HTMLDivElement>(null);
  const box = useBoxSize(rootRef);
  const measured = box.w > 0 && box.h > 0;
  const { layout, portrait } = tileContentLayout(box.w, box.h);

  // Callbacks live in refs so the player is never re-created by a re-render.
  const onTrailerEndRef = useRef(onTrailerEnd);
  const onTrailerStartRef = useRef(onTrailerStart);
  const onTileClickRef = useRef(onTileClick);
  useEffect(() => {
    onTrailerEndRef.current = onTrailerEnd;
    onTrailerStartRef.current = onTrailerStart;
    onTileClickRef.current = onTileClick;
  }, [onTrailerEnd, onTrailerStart, onTileClick]);

  // --- Artwork: posters for tall tiles, backdrops for wide ones -------------
  const artwork = useMemo(() => {
    const wide = backdropCandidates(notification, apiUrl);
    const tall = posterCandidates(notification, apiUrl);
    return portrait ? uniq([...tall, ...wide]) : uniq([...wide, ...tall]);
  }, [notification, apiUrl, portrait]);
  const artworkKey = artwork.join('|');
  const [artIndex, setArtIndex] = useState(0);
  const [artLoaded, setArtLoaded] = useState(false);
  useEffect(() => {
    setArtIndex(0);
    setArtLoaded(false);
  }, [artworkKey]);
  // Wait for the first measurement so a tall tile doesn't load the wide art first.
  const artUrl = measured ? artwork[artIndex] ?? null : null;

  const logos = useMemo(() => logoCandidates(notification, apiUrl), [notification, apiUrl]);
  const [logoIndex, setLogoIndex] = useState(0);
  const [logoLoaded, setLogoLoaded] = useState(false);
  const logoUrl = logos[logoIndex] ?? null;

  // --- Video (hero and large tiles only) ------------------------------------
  const videoAllowed = canPlayVideo && (size === 'hero' || size === 'large');
  const trailerKey = videoAllowed ? notification.trailer_key : undefined;
  const clipId = localId(notification) ?? notification.media_details?.[0]?.id ?? null;
  const previewVideoUrl = videoAllowed && clipId ? `${apiUrl}/api/preview-clips/${clipId}?quality=medium&format=mp4` : null;

  const [isMuted, setIsMuted] = useState(true);
  const [ytReady, setYtReady] = useState(false);
  const [videoReady, setVideoReady] = useState(false);
  const [usePreviewVideo, setUsePreviewVideo] = useState(false);
  const [previewVideoLoaded, setPreviewVideoLoaded] = useState(false);
  const playerRef = useRef<any>(null);
  const videoRef = useRef<HTMLVideoElement>(null);
  const hasPlayedRef = useRef(false);
  const startedRef = useRef(false);
  const endCheckRef = useRef<ReturnType<typeof setInterval> | null>(null);
  const containerIdRef = useRef(`yt-player-${notification.id}-${Math.random().toString(36).slice(2, 8)}`);
  const isMutedRef = useRef(isMuted);
  isMutedRef.current = isMuted;

  useEffect(() => {
    if (!trailerKey) return;
    let cancelled = false;
    // Shared loader: one script, one promise.
    loadYouTubeAPI().then(() => { if (!cancelled) setYtReady(true); }).catch(() => { /* offline */ });
    return () => { cancelled = true; };
  }, [trailerKey]);

  useEffect(() => {
    if (!ytReady || !trailerKey || playerRef.current || hasPlayedRef.current) return;

    // Fall back to the local preview clip if the trailer doesn't start soon.
    const fallback = setTimeout(() => {
      if (!startedRef.current) setUsePreviewVideo(true);
    }, 3500);

    const finish = () => {
      if (hasPlayedRef.current) return;
      hasPlayedRef.current = true;
      if (endCheckRef.current) clearInterval(endCheckRef.current);
      try { playerRef.current?.stopVideo(); } catch { /* destroyed */ }
      setVideoReady(false);
      onTrailerEndRef.current?.();
    };

    const start = () => {
      if (!document.getElementById(containerIdRef.current)) return false;
      try {
        playerRef.current = new window.YT.Player(containerIdRef.current, {
          videoId: trailerKey,
          playerVars: {
            autoplay: 1, mute: 1, controls: 0, rel: 0, iv_load_policy: 3, modestbranding: 1,
            playsinline: 1, disablekb: 1, fs: 0, cc_load_policy: 0, enablejsapi: 1, loop: 0,
            start: 10, // skip studio logos
            origin: window.location.origin,
          },
          events: {
            onReady: (event: any) => {
              if (hasPlayedRef.current) return;
              const iframe = event.target.getIframe?.();
              if (iframe) iframe.referrerPolicy = 'strict-origin-when-cross-origin';
              if (!isMutedRef.current) event.target.unMute();
              event.target.seekTo(10, true);
              event.target.playVideo();
              // End 15 seconds early, before the end cards.
              endCheckRef.current = setInterval(() => {
                try {
                  const d = event.target.getDuration();
                  if (d > 0 && event.target.getCurrentTime() >= d - 15) finish();
                } catch {
                  if (endCheckRef.current) clearInterval(endCheckRef.current);
                }
              }, 500);
            },
            onStateChange: (event: any) => {
              if (event.data === 1) {
                startedRef.current = true;
                clearTimeout(fallback);
                setVideoReady(true);
                setUsePreviewVideo(false);
                onTrailerStartRef.current?.();
              } else if (event.data === 0) {
                finish();
              }
            },
            onError: () => {
              setVideoReady(false);
              setUsePreviewVideo(true);
              onTrailerEndRef.current?.();
            },
          },
        });
      } catch {
        setUsePreviewVideo(true);
      }
      return true;
    };

    let retry: ReturnType<typeof setTimeout> | undefined;
    if (!start()) retry = setTimeout(start, 100);

    return () => {
      clearTimeout(fallback);
      if (retry) clearTimeout(retry);
    };
  }, [ytReady, trailerKey]);

  // Free the player when the tile leaves the wall.
  useEffect(() => () => {
    if (endCheckRef.current) clearInterval(endCheckRef.current);
    try { playerRef.current?.destroy?.(); } catch { /* already gone */ }
    playerRef.current = null;
  }, []);

  const showingVideo = videoReady || previewVideoLoaded;
  const hasVideo = !!(trailerKey || previewVideoUrl);

  // A 16:9 frame that covers the tile, slightly oversized to hide YouTube chrome.
  const coverW = Math.max(box.w, (box.h * 16) / 9) * 1.2;
  const coverH = (coverW * 9) / 16;

  // --- Text sizes follow the tile's real size --------------------------------
  const pad = clamp(10, Math.min(box.w, box.h) * 0.07, 26);
  const titlePx =
    layout === 'full' ? clamp(22, box.w / 20, 38)
      : layout === 'regular' ? clamp(16, box.w / 22, 24)
        : clamp(13, box.w / 15, 17);
  const logoMaxH =
    layout === 'full' ? clamp(48, box.h * 0.2, 96)
      : layout === 'regular' ? clamp(32, box.h * 0.2, 56)
        : 30;
  const showLogo = !!logoUrl && layout !== 'art' && !(layout === 'compact' && box.h < 150);
  const accent = ACCENT[notification.category || ''] || '#ffffff';
  const label = TYPE_LABEL[notification.type] || 'Update';

  const year = notification.year && notification.year > 1900
    ? notification.year
    : notification.release_date ? new Date(notification.release_date).getFullYear() || null : null;
  const details = [
    isTVSeries(notification) ? 'TV' : null,
    year ? String(year) : null,
    notification.genres?.length ? notification.genres.slice(0, layout === 'full' ? 2 : 1).join(', ') : null,
    layout === 'full' && notification.runtime && notification.runtime > 0
      ? `${Math.floor(notification.runtime / 60)}h ${notification.runtime % 60}m` : null,
  ].filter(Boolean) as string[];
  const rating = notification.rating && notification.rating > 0 ? notification.rating : null;

  const blurb = notification.overview || notification.message;
  const blurbLines = layout === 'full' ? (box.h >= 420 ? 3 : 2) : 1;
  const showBlurb = !!blurb && (layout === 'full' || (layout === 'regular' && !portrait && box.h >= 230));
  const showDetails = (layout === 'full' || layout === 'regular') && (details.length > 0 || !!rating);
  const showStrip = layout === 'full' && box.h >= 400 && (notification.media_details?.length || 0) > 1;
  const progress = notification.type === 'continue_watching' && notification.progress ? notification.progress : null;

  const textShadow = '0 1px 2px rgba(0,0,0,0.55), 0 2px 14px rgba(0,0,0,0.45)';

  return (
    <div
      ref={rootRef}
      className={`group/tile relative overflow-hidden rounded-[18px] bg-[#1c1c1e] ${className} cursor-pointer select-none`}
      title={layout === 'art' ? notification.title : undefined}
      onClick={(e) => {
        if ((e.target as HTMLElement).closest('button')) return;
        onTileClickRef.current?.();
      }}
    >
      {/* Artwork */}
      {artUrl ? (
        <div
          className="absolute inset-0 z-0 transition-opacity duration-700"
          style={{ opacity: showingVideo ? 0 : artLoaded ? 1 : 0 }}
        >
          <div className="hfx-tile-drift h-full w-full">
            <img
              key={artUrl}
              src={artUrl}
              alt=""
              draggable={false}
              className={`h-full w-full object-cover transition-transform duration-[1.2s] ease-out group-hover/tile:scale-[1.04] ${portrait ? 'object-top' : 'object-center'}`}
              onLoad={() => setArtLoaded(true)}
              onError={() => {
                setArtLoaded(false);
                setArtIndex(i => i + 1);
              }}
            />
          </div>
        </div>
      ) : measured ? (
        // No artwork at all: a calm gradient keeps the title readable.
        <div
          className="absolute inset-0 z-0"
          style={{ background: `radial-gradient(120% 90% at 0% 100%, ${accent}33 0%, transparent 60%), linear-gradient(160deg, #2c2c2e 0%, #1c1c1e 55%, #111 100%)` }}
        />
      ) : null}

      {/* Trailer (YouTube) */}
      {trailerKey && !usePreviewVideo && (
        <div
          className="pointer-events-none absolute inset-0 z-10 overflow-hidden transition-opacity duration-700"
          style={{ opacity: videoReady ? 1 : 0 }}
        >
          <div
            className="hfx-yt-cover absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2"
            style={{ width: coverW || '100%', height: coverH || '100%' }}
          >
            <div id={containerIdRef.current} />
          </div>
        </div>
      )}

      {/* Local preview clip */}
      {previewVideoUrl && (usePreviewVideo || !trailerKey) && (
        <div
          className="pointer-events-none absolute inset-0 z-10 transition-opacity duration-700"
          style={{ opacity: previewVideoLoaded ? 1 : 0 }}
        >
          <video
            ref={videoRef}
            className="h-full w-full object-cover"
            autoPlay
            muted={isMuted}
            playsInline
            onLoadedData={() => {
              setPreviewVideoLoaded(true);
              onTrailerStartRef.current?.();
            }}
            onEnded={() => {
              setPreviewVideoLoaded(false);
              onTrailerEndRef.current?.();
            }}
            onError={() => setPreviewVideoLoaded(false)}
          >
            <source src={previewVideoUrl} type="video/mp4" />
          </video>
        </div>
      )}

      {/* Shade for legible text; stronger on small and tall tiles where text covers more of the art */}
      {layout !== 'art' ? (
        <div
          className="pointer-events-none absolute inset-0 z-[15]"
          style={{
            background: portrait || layout === 'compact'
              ? 'linear-gradient(to top, rgba(0,0,0,0.92) 0%, rgba(0,0,0,0.55) 42%, rgba(0,0,0,0) 72%)'
              : 'linear-gradient(to top, rgba(0,0,0,0.88) 0%, rgba(0,0,0,0.45) 38%, rgba(0,0,0,0) 65%), linear-gradient(to right, rgba(0,0,0,0.45) 0%, rgba(0,0,0,0) 55%)',
          }}
        />
      ) : (
        <div className="pointer-events-none absolute inset-x-0 bottom-0 z-[15] h-2/3 bg-gradient-to-t from-black/85 to-transparent opacity-0 transition-opacity duration-300 group-hover/tile:opacity-100" />
      )}

      {/* Content, sized to the tile */}
      {measured && (
        <div
          className="absolute inset-0 z-20 flex min-h-0 flex-col justify-end overflow-hidden"
          style={{ padding: pad, paddingRight: hasVideo && layout !== 'art' ? pad + 30 : pad }}
        >
          {layout === 'art' ? (
            // Artwork-only tile: the title shows on hover.
            <p
              className="truncate text-[12px] font-semibold text-white opacity-0 transition-opacity duration-300 group-hover/tile:opacity-100"
              style={{ textShadow }}
            >
              {notification.title}
            </p>
          ) : (
            <>
              {/* Caption: what this is, and when */}
              <div className="mb-1.5 flex min-w-0 flex-none items-center gap-1.5" style={{ textShadow }}>
                <span className="h-1.5 w-1.5 flex-none rounded-full" style={{ background: accent, boxShadow: `0 0 8px ${accent}` }} />
                <span className={`truncate font-semibold uppercase tracking-[0.08em] text-white/80 ${layout === 'compact' ? 'text-[10px]' : 'text-[11px]'}`}>
                  {label}
                  <span className="font-medium text-white/50"> · {formatTimestamp(notification.timestamp)}</span>
                </span>
              </div>

              {/* Logo, or the title as text */}
              {showLogo && (
                <img
                  key={logoUrl}
                  src={logoUrl!}
                  alt={notification.title}
                  draggable={false}
                  className="mb-1.5 w-auto max-w-[78%] flex-none object-contain object-left drop-shadow-[0_2px_10px_rgba(0,0,0,0.6)]"
                  style={{ maxHeight: logoMaxH, display: logoLoaded ? 'block' : 'none' }}
                  onLoad={() => setLogoLoaded(true)}
                  onError={() => {
                    setLogoLoaded(false);
                    setLogoIndex(i => i + 1);
                  }}
                />
              )}
              {!(showLogo && logoLoaded) && (
                <h3
                  className="flex-none font-bold tracking-[-0.02em] text-white"
                  style={{
                    fontSize: titlePx,
                    lineHeight: 1.15,
                    textShadow,
                    display: '-webkit-box',
                    WebkitLineClamp: layout === 'compact' && box.h < 140 ? 1 : 2,
                    WebkitBoxOrient: 'vertical',
                    overflow: 'hidden',
                    marginBottom: 6,
                    overflowWrap: 'anywhere',
                  }}
                >
                  {notification.title}
                </h3>
              )}

              {/* Details: one quiet line */}
              {showDetails && (
                <div className="mb-1.5 flex min-w-0 flex-none items-center gap-2 text-[12px] font-medium text-white/75" style={{ textShadow }}>
                  {rating && (
                    <span className="inline-flex flex-none items-center gap-1 text-white/90">
                      <Star className="h-3 w-3 fill-current text-[#ffd60a]" /> {rating.toFixed(1)}
                    </span>
                  )}
                  {rating && details.length > 0 && <span className="text-white/35">·</span>}
                  <span className="truncate">{details.join(' · ')}</span>
                </div>
              )}

              {showBlurb && (
                <p
                  className="flex-none text-white/85"
                  style={{
                    fontSize: layout === 'full' ? clamp(13, box.w / 48, 15) : 12.5,
                    lineHeight: 1.4,
                    textShadow,
                    display: '-webkit-box',
                    WebkitLineClamp: blurbLines,
                    WebkitBoxOrient: 'vertical',
                    overflow: 'hidden',
                    maxWidth: layout === 'full' ? Math.max(320, box.w * 0.62) : undefined,
                    marginBottom: 2,
                  }}
                >
                  {blurb}
                </p>
              )}

              {/* Posters for multi-title updates */}
              {showStrip && (
                <div className="mt-2 flex flex-none gap-2 overflow-hidden">
                  {notification.media_details!.slice(0, size === 'hero' ? 6 : 4).map((media) => {
                    const src = media.poster_url || (media.id ? `${apiUrl}/api/posters/${media.id}` : null);
                    if (!src) return null;
                    return (
                      <div key={`${media.source_type}_${media.source_id}`} className="h-16 w-11 flex-none overflow-hidden rounded-md bg-white/5 ring-1 ring-white/15">
                        <img
                          src={src}
                          alt={media.title}
                          draggable={false}
                          className="h-full w-full object-cover"
                          onError={(e) => { e.currentTarget.style.display = 'none'; }}
                        />
                      </div>
                    );
                  })}
                </div>
              )}
            </>
          )}

          {/* Continue watching: progress always fits, even on small tiles */}
          {progress !== null && (
            <div className="mt-1.5 flex-none">
              {(layout === 'regular' || layout === 'full') && (
                <div className="mb-1 flex items-center justify-between text-[11px] text-white/70">
                  <span>{Math.round(progress)}% watched</span>
                  {notification.remaining_min ? <span>{notification.remaining_min}m left</span> : null}
                </div>
              )}
              <div className="h-1 w-full overflow-hidden rounded-full bg-white/20">
                <div className="h-full rounded-full bg-white" style={{ width: `${clamp(0, progress, 100)}%` }} />
              </div>
            </div>
          )}
        </div>
      )}

      {/* Sound toggle for tiles that play video */}
      {hasVideo && layout !== 'art' && (
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation();
            const muted = !isMuted;
            setIsMuted(muted);
            try {
              if (playerRef.current && !usePreviewVideo) {
                if (muted) playerRef.current.mute();
                else playerRef.current.unMute();
              }
            } catch { /* player gone */ }
            if (videoRef.current) videoRef.current.muted = muted;
          }}
          className={`absolute right-3 top-3 z-30 rounded-full bg-black/45 p-2 ring-1 ring-white/15 backdrop-blur-xl transition-all hover:scale-110 hover:bg-black/65 ${isMuted ? 'opacity-0 group-hover/tile:opacity-100' : 'opacity-100'}`}
          title={isMuted ? 'Unmute' : 'Mute'}
          aria-label={isMuted ? 'Unmute' : 'Mute'}
        >
          {isMuted ? <VolumeX className="h-4 w-4 text-white" /> : <Volume2 className="h-4 w-4 text-white" />}
        </button>
      )}

      {/* Edge highlight */}
      <div className="pointer-events-none absolute inset-0 z-30 rounded-[18px] ring-1 ring-inset ring-white/[0.08] transition-[box-shadow] duration-300 group-hover/tile:ring-white/30" />
    </div>
  );
};

// Re-render only when what the tile shows changes; callbacks live in refs.
const MemoizedNotificationTile = React.memo(NotificationTile, (prev, next) =>
  prev.notification.id === next.notification.id &&
  prev.size === next.size &&
  prev.canPlayVideo === next.canPlayVideo &&
  prev.className === next.className,
);

MemoizedNotificationTile.displayName = 'MemoizedNotificationTile';

export default MemoizedNotificationTile;
