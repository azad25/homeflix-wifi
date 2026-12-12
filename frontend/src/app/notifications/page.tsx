"use client";

import React, { useEffect, useState, useCallback, useRef } from 'react';
import { motion, AnimatePresence } from 'framer-motion';
import { getApiUrl } from '@/lib/api';
import { Notification } from '@/types/notifications';
import NotificationTile from '@/components/notifications/NotificationTile';
import { useRouter } from 'next/navigation';
import { EventNotification, isEventNotification } from '@/components/notifications/EventsPanel';
import BuzzHub from '@/components/buzz/BuzzHub';
import Navbar from '@/components/Navbar';
import { computeGrid, morphStep, relayout, MosaicGrid, MosaicTile } from '@/lib/notificationMosaic';
import '@/styles/notifications.css';

// How long a tile stays before it may change (a playing trailer always stays).
const MIN_SHOW_MS = 12000;
const MIN_SHOW_VIDEO_MS = 30000;

const NotificationsPage: React.FC = () => {
  const router = useRouter();
  const [notifications, setNotifications] = useState<Notification[]>([]);
  // Server/download events: listed in a panel, not as artwork tiles.
  const [events, setEvents] = useState<EventNotification[]>([]);
  // Distinguishes "still loading" from "loaded, nothing to show".
  const [feedLoaded, setFeedLoaded] = useState(false);
  const [activeTiles, setActiveTiles] = useState<MosaicTile[]>([]);
  const [playingTrailers, setPlayingTrailers] = useState<Set<string>>(new Set());
  const [grid, setGrid] = useState<MosaicGrid>({ cols: 0, rows: 0 });
  const wallRef = useRef<HTMLDivElement>(null);
  const mountedRef = useRef(true);
  const notificationsRef = useRef<Notification[]>([]);
  const gridRef = useRef<MosaicGrid>(grid);
  const playingRef = useRef<Set<string>>(playingTrailers);
  notificationsRef.current = notifications;
  gridRef.current = grid;
  playingRef.current = playingTrailers;

  // Load cached notifications immediately for instant page load
  const loadCachedNotifications = useCallback(() => {
    try {
      const cached = localStorage.getItem('homeflix_notifications_cache');
      if (cached) {
        const { data, timestamp } = JSON.parse(cached);
        const age = Date.now() - timestamp;

        // Use cache if less than 10 minutes old for faster updates
        if (age < 10 * 60 * 1000) {
          console.log('⚡ Loading from cache (age:', Math.round(age / 1000), 'seconds)');
          setNotifications(data as Notification[]);
          return true;
        }
      }
    } catch (error) {
      console.error('Failed to load cache:', error);
    }
    return false;
  }, []);

  // Enhance notifications with proper asset URLs and metadata - optimized for speed
  const enhanceNotifications = useCallback((notifications: Notification[]): Notification[] => {
    const apiUrl = getApiUrl();

    return notifications.map(notification => {
      const enhanced: Notification = { ...notification };

      // Set priority and category based on type and age
      const hoursSinceCreated = (Date.now() / 1000 - notification.timestamp) / 3600;

      switch (notification.type) {
        case 'tmdb_now_playing':
        case 'tmdb_trending':
        case 'tmdb_now_airing_tv':
        case 'local_trending':
          enhanced.priority = hoursSinceCreated < 24 ? 'high' : 'medium';
          enhanced.category = 'trending';
          break;
        case 'tmdb_upcoming':
        case 'tmdb_upcoming_tv':
        case 'tmdb_coming_soon':
          enhanced.priority = 'medium';
          enhanced.category = 'new';
          break;
        case 'movie_suggestion':
        case 'single_movie_suggestion':
        case 'genre_based':
          enhanced.priority = 'medium';
          enhanced.category = 'recommended';
          break;
        case 'watch_again':
        case 'continue_watching':
          enhanced.priority = 'low';
          enhanced.category = 'watchlist';
          break;
        case 'new_episodes':
        case 'new_movies':
        case 'recently_added':
          enhanced.priority = hoursSinceCreated < 12 ? 'high' : 'medium';
          enhanced.category = 'new';
          break;
        default:
          enhanced.priority = 'medium';
          enhanced.category = 'new';
      }

      // Extract enhanced data from notification if available (backend-provided)
      const notifData = notification as any;

      // Use backend-provided URLs if available
      if (notifData.backdrop_url) enhanced.backdrop_url = notifData.backdrop_url;
      if (notifData.poster_url) enhanced.poster_url = notifData.poster_url;
      if (notifData.logo_url) enhanced.logo_url = notifData.logo_url;
      if (notifData.trailer_key) enhanced.trailer_key = notifData.trailer_key;
      if (notifData.rating) enhanced.rating = notifData.rating;
      if (notifData.release_date) enhanced.release_date = notifData.release_date;
      if (notifData.runtime) enhanced.runtime = notifData.runtime;
      if (notifData.genres) enhanced.genres = notifData.genres;
      if (notifData.overview) enhanced.overview = notifData.overview;
      if (notifData.tagline) enhanced.tagline = notifData.tagline;
      if (notifData.language) enhanced.language = notifData.language;
      if (notifData.popularity) enhanced.popularity = notifData.popularity;
      if (notifData.companies) enhanced.companies = notifData.companies;
      if (notifData.progress) enhanced.progress = notifData.progress;
      if (notifData.remaining_min) enhanced.remaining_min = notifData.remaining_min;
      if (notifData.days_until) enhanced.days_until = notifData.days_until;
      if (notifData.genre_highlight) enhanced.genre_highlight = notifData.genre_highlight;
      if (notifData.media_details) enhanced.media_details = notifData.media_details;

      // Fallback URL construction for local content if not provided by backend
      if (!enhanced.backdrop_url && notification.movie_ids && notification.movie_ids.length > 0) {
        const movieId = notification.movie_ids[0];
        enhanced.backdrop_url = `${apiUrl}/api/admin/assets/banner_${movieId}.jpg`;
      }

      if (!enhanced.poster_url && notification.movie_ids && notification.movie_ids.length > 0) {
        const movieId = notification.movie_ids[0];
        enhanced.poster_url = `${apiUrl}/api/posters/${movieId}`;
      }

      if (!enhanced.logo_url && notification.movie_ids && notification.movie_ids.length > 0) {
        const movieId = notification.movie_ids[0];
        enhanced.logo_url = `${apiUrl}/api/admin/assets/logo_${movieId}.png`;
      }

      return enhanced;
    });
  }, []);

  // Fetch notifications with optimized caching and timeout
  const fetchNotifications = useCallback(async (skipCache = false) => {
    if (!mountedRef.current) return;

    try {
      const apiUrl = getApiUrl();
      
      // Use Promise.race for timeout to prevent hanging
      // no-store: 'force-cache' reused any cached response regardless of age,
      // so the live feed could stay stale indefinitely (localStorage already
      // provides the instant first paint).
      const fetchPromise = fetch(`${apiUrl}/api/notifications?limit=50`, {
        cache: 'no-store',
        headers: {
          'Accept': 'application/json',
        }
      });

      const timeoutPromise = new Promise((_, reject) => 
        setTimeout(() => reject(new Error('Request timeout')), 10000)
      );

      const response = await Promise.race([fetchPromise, timeoutPromise]) as Response;

      if (response.ok) {
        const data = await response.json();
        if (mountedRef.current) {
          const all = data.notifications || [];
          setEvents(all.filter(isEventNotification));
          const rawNotifications = all.filter((n: any) => !isEventNotification(n));

          console.log('📥 Fetched', rawNotifications.length, 'notifications');

          // Synchronous enhancement for speed
          const enhancedNotifications = enhanceNotifications(rawNotifications);

          // Update state
          setNotifications(enhancedNotifications);
          setFeedLoaded(true);

          // Non-blocking cache save
          if (typeof requestIdleCallback !== 'undefined') {
            requestIdleCallback(() => {
              try {
                localStorage.setItem('homeflix_notifications_cache', JSON.stringify({
                  data: enhancedNotifications,
                  timestamp: Date.now()
                }));
              } catch (e) {
                console.warn('Failed to cache notifications:', e);
              }
            });
          } else {
            setTimeout(() => {
              try {
                localStorage.setItem('homeflix_notifications_cache', JSON.stringify({
                  data: enhancedNotifications,
                  timestamp: Date.now()
                }));
              } catch (e) {
                console.warn('Failed to cache notifications:', e);
              }
            }, 0);
          }
        }
      }
    } catch (error) {
      console.error('Failed to fetch notifications:', error);
      if (mountedRef.current) setFeedLoaded(true);
      // Try to use cached data on error
      if (mountedRef.current) {
        try {
          const cached = localStorage.getItem('homeflix_notifications_cache');
          if (cached) {
            const { data, timestamp } = JSON.parse(cached);
            const age = Date.now() - timestamp;
            // Use cache even if old when API fails
            if (data && data.length > 0) {
              console.log('Using cached notifications due to API error (age:', Math.round(age / 1000), 'seconds)');
              setNotifications(data);
            }
          }
        } catch (cacheError) {
          console.error('Failed to load cache:', cacheError);
        }
      }
    } finally {
      // Any outcome (ok, HTTP error, timeout) ends the loading state.
      if (mountedRef.current) setFeedLoaded(true);
    }
  }, [enhanceNotifications]);

  useEffect(() => {
    // Strict Mode runs effects twice in development; mark mounted again here.
    mountedRef.current = true;
    // Load cached data immediately for instant page load
    const hasCache = loadCachedNotifications();
    let delayedFetch: ReturnType<typeof setTimeout> | undefined;

    // Fetch fresh data in background only if cache is old
    if (!hasCache) {
      fetchNotifications();
    } else {
      // Delay fresh fetch to prioritize cached content display
      delayedFetch = setTimeout(() => fetchNotifications(), 2000);
    }

    // Optimized refresh - every 2 minutes instead of 58.5 seconds
    const refreshInterval = setInterval(() => {
      fetchNotifications();
    }, 120000); // 2 minutes

    // The page scrolls now: live mosaic on top, news and videos below.
    return () => {
      mountedRef.current = false;
      clearInterval(refreshInterval);
      if (delayedFetch) clearTimeout(delayedFetch);
    };
  }, [fetchNotifications, loadCachedNotifications]);

  // The wall's cell grid follows its real size (window resize, rotation, zoom).
  useEffect(() => {
    const el = wallRef.current;
    if (!el) return;
    let frame = 0;
    const measure = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => {
        const next = computeGrid(el.clientWidth, el.clientHeight);
        setGrid(prev => (prev.cols === next.cols && prev.rows === next.rows ? prev : next));
      });
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(el);
    return () => {
      cancelAnimationFrame(frame);
      observer.disconnect();
    };
  }, []);

  // Lay the wall out, and keep what still fits after a resize or a feed refresh.
  useEffect(() => {
    if (grid.cols === 0 || notifications.length === 0) return;
    setActiveTiles(prev => relayout(prev, notifications, grid));
  }, [grid, notifications]);

  // Live changes: one area of the wall changes every few seconds. Tiles that
  // are playing a trailer, or appeared only moments ago, are left alone.
  const hasTiles = activeTiles.length > 0;
  useEffect(() => {
    if (!hasTiles) return;
    let timer: ReturnType<typeof setTimeout>;
    const reduceMotion = typeof window !== 'undefined' && !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
    const schedule = () => {
      const delay = (reduceMotion ? 14000 : 4500) + Math.random() * 4000;
      timer = setTimeout(() => {
        if (!mountedRef.current) return;
        if (!document.hidden) {
          const now = Date.now();
          const playing = playingRef.current;
          setActiveTiles(current => morphStep(
            current,
            notificationsRef.current,
            gridRef.current,
            t => playing.has(t.id) || now - t.createdAt < (t.video ? MIN_SHOW_VIDEO_MS : MIN_SHOW_MS),
          ));
        }
        schedule();
      }, delay);
    };
    schedule();
    return () => clearTimeout(timer);
  }, [hasTiles]);

  // Forget playing state for tiles that left the wall.
  useEffect(() => {
    const activeIds = new Set(activeTiles.map(t => t.id));
    setPlayingTrailers(prev => {
      let changed = false;
      const next = new Set(prev);
      for (const id of next) {
        if (!activeIds.has(id)) {
          next.delete(id);
          changed = true;
        }
      }
      return changed ? next : prev;
    });
  }, [activeTiles]);

  // Handle tile click
  const handleTileClick = useCallback((notification: Notification) => {
    // Handle navigation based on notification type
    if (notification.type === 'tmdb_upcoming' || notification.type === 'tmdb_now_playing' || notification.type === 'tmdb_trending') {
      if ((notification as any).tmdb_ids && (notification as any).tmdb_ids.length > 0) {
        const tmdbId = (notification as any).tmdb_ids[0];
        const isTV = notification.type.includes('tv');
        router.push(`/tmdb-movie/${tmdbId}${isTV ? '?type=tv' : '?type=movie'}`);
      }
    } else if (notification.type === 'new_episodes' && (notification as any).series_id) {
      router.push(`/tv-series/${(notification as any).series_id}`);
    } else if (notification.movie_ids && notification.movie_ids.length > 0) {
      const movieId = notification.movie_ids[0];
      if (movieId && movieId > 0) {
        router.push(`/movie/${movieId}`);
      }
    }
  }, [router]);

  const handleTrailerStart = useCallback((tileId: string) => {
    setPlayingTrailers(prev => (prev.has(tileId) ? prev : new Set(prev).add(tileId)));
  }, []);

  const handleTrailerEnd = useCallback((tileId: string) => {
    setPlayingTrailers(prev => {
      if (!prev.has(tileId)) return prev;
      const next = new Set(prev);
      next.delete(tileId);
      return next;
    });
  }, []);

  // The hero tile's artwork, blurred, glows behind the wall.
  const heroTile = activeTiles.find(t => t.kind === 'hero');
  const ambientUrl = heroTile?.notification.backdrop_url || heroTile?.notification.poster_url || null;
  const isEmpty = feedLoaded && notifications.length === 0;

  // Stagger the very first appearance only; later changes appear at once.
  const introUntilRef = useRef(0);
  if (activeTiles.length > 0 && introUntilRef.current === 0) introUntilRef.current = Date.now() + 1200;
  const intro = Date.now() < introUntilRef.current;

  return (
    <div className="min-h-screen bg-black">
      <Navbar />
      {/* Live wall: tiles keep changing and playing trailers */}
      <section
        className={`relative overflow-hidden bg-black transition-[height] duration-500 ${isEmpty ? 'h-[240px]' : 'h-[70vh] min-h-[540px] max-h-[860px]'}`}
        style={{ marginTop: '64px' }}
        aria-label="Live activity"
      >
        <AnimatePresence>
          {ambientUrl && (
            <motion.img
              key={ambientUrl}
              src={ambientUrl}
              alt=""
              aria-hidden
              initial={{ opacity: 0 }}
              animate={{ opacity: 0.32 }}
              exit={{ opacity: 0 }}
              transition={{ duration: 1.6 }}
              className="pointer-events-none absolute inset-0 h-full w-full scale-110 object-cover blur-3xl saturate-150"
            />
          )}
        </AnimatePresence>
        <div className="pointer-events-none absolute inset-0 bg-gradient-to-b from-black/40 via-black/20 to-black" />

        {/* The wall, inset from the screen edges; its grid follows its real size */}
        <div
          ref={wallRef}
          className="absolute bottom-[184px] left-2 right-2 top-3 z-20 md:bottom-[204px] md:left-6 md:right-6"
        >
          <AnimatePresence mode="popLayout">
            {grid.cols > 0 && activeTiles.map((tile, index) => {
              const isPlayingTrailer = playingTrailers.has(tile.id);
              return (
                <motion.div
                  key={tile.id}
                  layout={!isPlayingTrailer}
                  initial={{ opacity: 0, scale: 0.96 }}
                  animate={{ opacity: 1, scale: 1 }}
                  exit={{ opacity: 0, scale: 0.97, transition: { duration: 0.35 } }}
                  transition={{
                    duration: 0.7,
                    ease: [0.22, 1, 0.36, 1],
                    delay: intro ? index * 0.05 : 0,
                    layout: { duration: 0.9, ease: [0.22, 1, 0.36, 1] },
                  }}
                  className="absolute"
                  style={{
                    // 10px gutters between tiles
                    left: `calc(${(tile.x / grid.cols) * 100}% + 5px)`,
                    top: `calc(${(tile.y / grid.rows) * 100}% + 5px)`,
                    width: `calc(${(tile.w / grid.cols) * 100}% - 10px)`,
                    height: `calc(${(tile.h / grid.rows) * 100}% - 10px)`,
                    zIndex: isPlayingTrailer ? 30 : 20,
                  }}
                >
                  <NotificationTile
                    notification={tile.notification}
                    size={tile.kind}
                    canPlayVideo={tile.video}
                    className="h-full w-full"
                    onTrailerStart={() => handleTrailerStart(tile.id)}
                    onTrailerEnd={() => handleTrailerEnd(tile.id)}
                    onTileClick={() => handleTileClick(tile.notification)}
                  />
                </motion.div>
              );
            })}
          </AnimatePresence>

          {/* Placeholder wall while the first feed loads */}
          {!feedLoaded && activeTiles.length === 0 && (
            <div className="absolute inset-0 grid grid-cols-4 grid-rows-2 gap-2.5 md:grid-cols-6 md:grid-rows-3">
              {Array.from({ length: 18 }).map((_, i) => (
                <div
                  key={i}
                  className={`hfx-tile-skeleton rounded-[18px] bg-white/[0.05] ${i === 0 ? 'col-span-2 row-span-2' : ''} ${i > 7 ? 'hidden md:block' : ''}`}
                  style={{ animationDelay: `${i * 90}ms` }}
                />
              ))}
            </div>
          )}
        </div>

        {/* Title over a fade into the page below */}
        <div className="pointer-events-none absolute inset-x-0 top-0 z-40 h-16 bg-gradient-to-b from-black/70 to-transparent" />
        <div className="pointer-events-none absolute inset-x-0 bottom-[160px] z-40 h-20 bg-gradient-to-t from-black/80 to-transparent md:bottom-[180px]" />
        <div className="pointer-events-none absolute inset-x-0 bottom-0 z-30 h-[184px] bg-black md:h-[204px]" style={{ background: 'linear-gradient(to bottom, rgba(0,0,0,0.85), #000 40%)' }} />
        <div className="pointer-events-none absolute bottom-7 left-0 z-40 tv-gutter">
          <span className="mb-2 inline-flex items-center gap-1.5 rounded-full bg-[#ff453a] px-2.5 py-1 text-[11px] font-bold uppercase tracking-[0.08em] text-white shadow-[0_4px_20px_rgba(255,69,58,0.4)]">
            <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-white" /> Live
          </span>
          <h1 className="text-[40px] font-bold leading-none tracking-[-0.035em] text-white md:text-[64px]">What&apos;s New</h1>
          <p className="mt-2.5 max-w-xl text-[15px] leading-relaxed text-white/65 md:text-[17px]">
            {isEmpty
              ? "You're all caught up. New releases, trailers and recommendations will appear here."
              : 'New in your library, trailers, news about the stars you watch, and what your server is up to.'}
          </p>
        </div>
      </section>

      <BuzzHub events={events} />
    </div>
  );
};

export default NotificationsPage;
