"use client";

import React, { useEffect, useState, useCallback, useRef } from 'react';
import { motion, AnimatePresence } from 'framer-motion';
import {
  Bell,
  Info,
  Star,
  Calendar,
  ChevronRight,
  Sparkles,
  Plus,
  Check,
  ChevronLeft,
  Tv,
  TrendingUp,
  Award,
  Heart,
  Volume2,
  VolumeX,
  RotateCcw
} from 'lucide-react';
import { Widget, parseWidgetConfig } from '@/types/widgets';
import type { Notification } from '@/types/notifications';
import { getApiUrl } from '@/lib/api';
import { useNavigate } from '@/hooks/useNavigate';
import { useMyList } from '@/hooks/useMyList';
import MyListTooltip from '@/components/ui/MyListTooltip';
import StreamPreview, { trailerID } from '@/components/isp/ISPTrailer';
import { SaveTitle } from '@/components/isp/SaveTitle';

type EnhancedNotification = Notification;

interface NotificationWidgetProps {
  widget: Widget;
  className?: string;
  initialData?: EnhancedNotification[];
}

const NotificationWidget: React.FC<NotificationWidgetProps> = ({ widget, className = '', initialData }) => {
  const navigate = useNavigate();
  const { isInMyList, toggleMyList, collections, addToCollection, fetchCollections } = useMyList();
  const config = parseWidgetConfig(widget.config);
  const apiUrl = getApiUrl();

  const [notifications, setNotifications] = useState<EnhancedNotification[]>(initialData || []);
  const [loading, setLoading] = useState(!initialData);
  const [isRefreshing, setIsRefreshing] = useState(false);
  const [currentIndex, setCurrentIndex] = useState(0);
  const [isHovering, setIsHovering] = useState(false);
  const fetchControllerRef = useRef<AbortController | null>(null);
  const cacheRef = useRef<{ data: EnhancedNotification[]; timestamp: number } | null>(null);
  const refreshIntervalRef = useRef<NodeJS.Timeout | null>(null);
  const CACHE_TTL = 5 * 60 * 1000; // 5 minutes cache for notifications
  const REFRESH_INTERVAL = 10 * 60 * 1000; // 10 minutes refresh interval
  const STORAGE_KEY = `homeflix_notifications_v2_${widget.id}_${widget.maxItems}_${config.notificationTypes?.join(",") || "all"}`;

  // Helper function to clear expired cache
  const clearExpiredCache = useCallback(() => {
    if (typeof window !== 'undefined') {
      try {
        const storedCache = localStorage.getItem(STORAGE_KEY);
        if (storedCache) {
          const parsedCache = JSON.parse(storedCache);
          if (!parsedCache.timestamp || Date.now() - parsedCache.timestamp >= CACHE_TTL) {
            localStorage.removeItem(STORAGE_KEY);
          }
        }
      } catch (error) {
        // Invalid cache data, remove it
        localStorage.removeItem(STORAGE_KEY);
      }
    }
  }, [CACHE_TTL, STORAGE_KEY]);

  // Each widget may have different notification filters.
  useEffect(() => {
    cacheRef.current = null;
    if (typeof window !== 'undefined') {
      try {
        const storedCache = localStorage.getItem(STORAGE_KEY);
        if (storedCache) {
          const parsedCache = JSON.parse(storedCache);
          // Check if stored cache is still valid
          if (parsedCache.timestamp && Date.now() - parsedCache.timestamp < CACHE_TTL) {
            cacheRef.current = parsedCache;
            // If no initialData provided, use cached data
            if (!initialData || initialData.length === 0) {
              setNotifications(parsedCache.data || []);
              setLoading(false);
            }
          }
        }
      } catch (error) {
        // Invalid cache data, ignore
      }
    }
  }, [STORAGE_KEY, initialData]);

  const enhanceNotifications = (notifications: Notification[]): EnhancedNotification[] => {
    return notifications.map(notification => {
      let priority: 'high' | 'medium' | 'low' = 'medium';
      let category: 'trending' | 'new' | 'recommended' | 'watchlist' = 'new';

      const hoursSinceCreated = (Date.now() / 1000 - notification.timestamp) / 3600;

      switch (notification.type) {
        case 'tmdb_now_playing':
        case 'tmdb_trending':
        case 'tmdb_now_airing_tv':
        case 'local_trending':
          priority = hoursSinceCreated < 24 ? 'high' : 'medium';
          category = 'trending';
          break;
        case 'tmdb_upcoming':
        case 'tmdb_upcoming_tv':
        case 'tmdb_coming_soon':
          priority = 'medium';
          category = 'new';
          break;
        case 'movie_suggestion':
        case 'single_movie_suggestion':
        case 'genre_based':
          priority = 'medium';
          category = 'recommended';
          break;
        case 'watch_again':
        case 'continue_watching':
          priority = 'low';
          category = 'watchlist';
          break;
        case 'new_episodes':
        case 'new_movies':
        case 'recently_added':
          priority = hoursSinceCreated < 12 ? 'high' : 'medium';
          category = 'new';
          break;
        case 'download_complete':
          priority = 'low';
          category = 'new';
          break;
        default:
          priority = 'medium';
          category = 'new';
      }

      return {
        ...notification,
        priority,
        category,
        enhanced_data: {}
      };
    });
  };

  const fetchNotifications = useCallback(async () => {
    // Check cache first for instant load
    if (cacheRef.current && Date.now() - cacheRef.current.timestamp < CACHE_TTL) {
      setNotifications(cacheRef.current.data);
      setLoading(false);
      return;
    }

    // Abort any pending request
    if (fetchControllerRef.current) {
      fetchControllerRef.current.abort();
    }
    fetchControllerRef.current = new AbortController();

    try {
      // Only show loading for initial load, not for background refreshes
      const isInitialLoad = notifications.length === 0;
      if (isInitialLoad) {
        setLoading(true);
      } else {
        setIsRefreshing(true);
      }

      const response = await Promise.race([
        fetch(`${apiUrl}/api/notifications?limit=${widget.maxItems || 10}`, {
          signal: fetchControllerRef.current.signal,
          headers: { 'Content-Type': 'application/json' }
        }),
        new Promise((_, reject) => 
          setTimeout(() => reject(new Error('Request timeout')), 5000)
        )
      ]) as Response;

      if (response.ok) {
        const data = await response.json();
        const filteredNotifications = filterNotifications(data.notifications || []);

        if (filteredNotifications.length > 0) {
          const enhancedNotifications = enhanceNotifications(filteredNotifications);

          enhancedNotifications.sort((a, b) => {
            const priorityOrder: Record<string, number> = { high: 3, medium: 2, low: 1 };
            const aPriority = priorityOrder[a.priority || 'medium'];
            const bPriority = priorityOrder[b.priority || 'medium'];

            if (aPriority !== bPriority) return bPriority - aPriority;
            return b.timestamp - a.timestamp;
          });

          // Cache the results with current timestamp
          const cacheData = { data: enhancedNotifications, timestamp: Date.now() };
          cacheRef.current = cacheData;
          
          // Non-blocking localStorage save
          if (typeof requestIdleCallback !== 'undefined') {
            requestIdleCallback(() => {
              try {
                localStorage.setItem(STORAGE_KEY, JSON.stringify(cacheData));
              } catch (error) {
                // localStorage might be full or disabled, ignore
              }
            });
          } else {
            setTimeout(() => {
              try {
                localStorage.setItem(STORAGE_KEY, JSON.stringify(cacheData));
              } catch (error) {
                // localStorage might be full or disabled, ignore
              }
            }, 0);
          }
          
          setNotifications(enhancedNotifications);
        } else {
          setNotifications([]);
        }
      } else {
        // API Error - keep using cached data if available
        if (cacheRef.current && cacheRef.current.data.length > 0) {
          console.log('API error, using cached data');
          setNotifications(cacheRef.current.data);
        } else {
          setNotifications([]);
        }
      }
    } catch (error) {
      if (error instanceof Error && error.name === 'AbortError') {
        return;
      }

      console.error('Notification fetch error:', error);
      
      // Keep the last successful response on a transient error.
      if (cacheRef.current && cacheRef.current.data.length > 0) {
        console.log('Error occurred, using cached data');
        setNotifications(cacheRef.current.data);
      } else {
        setNotifications([]);
      }
    } finally {
      setLoading(false);
      setIsRefreshing(false);
    }
  }, [apiUrl, widget.maxItems, STORAGE_KEY, notifications.length]);

  useEffect(() => {
    if (!initialData || initialData.length === 0) {
      fetchNotifications();
    } else {
      setLoading(false); // Ensure loading is false when using initialData
    }

    // Cleanup on unmount
    return () => {
      if (fetchControllerRef.current) {
        fetchControllerRef.current.abort();
      }
      if (refreshIntervalRef.current) {
        clearInterval(refreshIntervalRef.current);
      }
    };
  }, [initialData, fetchNotifications]);

  // Periodic refresh effect - refresh notifications every 8 minutes
  useEffect(() => {
    // Set up periodic refresh
    refreshIntervalRef.current = setInterval(() => {
      // Clear expired cache first
      clearExpiredCache();
      
      // A previously empty guide can receive new arrivals.
      fetchNotifications();
    }, REFRESH_INTERVAL);

    // Cleanup interval on unmount
    return () => {
      if (refreshIntervalRef.current) {
        clearInterval(refreshIntervalRef.current);
      }
    };
  }, [fetchNotifications, notifications.length, clearExpiredCache]);

  const filterNotifications = (notifications: Notification[]) => {
    if (!config.notificationTypes || config.notificationTypes.length === 0) {
      return notifications;
    }

    return notifications.filter(notification =>
      config.notificationTypes!.includes(notification.type)
    );
  };

  const handleNotificationClick = (notification: EnhancedNotification, index?: number) => {
    // Handle continue watching and local content
    if (
      notification.type === 'continue_watching' ||
      notification.type === 'recently_added' ||
      notification.type === 'local_trending' ||
      notification.type === 'genre_based' ||
      notification.type === 'watch_again'
    ) {
      if (notification.movie_ids && notification.movie_ids.length > 0) {
        const movieId = index !== undefined && notification.movie_ids[index]
          ? notification.movie_ids[index]
          : notification.movie_ids[0];
        if (movieId && movieId > 0) {
          navigate.push(`/movie/${movieId}`);
        }
      }
      return;
    }

    // Handle TMDB content
    if (
      notification.type === 'tmdb_upcoming' ||
      notification.type === 'tmdb_now_playing' ||
      notification.type === 'tmdb_trending' ||
      notification.type === 'tmdb_upcoming_tv' ||
      notification.type === 'tmdb_now_airing_tv' ||
      notification.type === 'tmdb_coming_soon'
    ) {
      if (notification.tmdb_ids && notification.tmdb_ids.length > 0) {
        const tmdbId = index !== undefined ? notification.tmdb_ids[index] : notification.tmdb_ids[0];
        // Check if it's a TV series notification
        if (notification.type === 'tmdb_upcoming_tv' || notification.type === 'tmdb_now_airing_tv') {
          navigate.push(`/tmdb-movie/${tmdbId}?type=tv`);
        } else {
          navigate.push(`/tmdb-movie/${tmdbId}?type=movie`);
        }
      }
      return;
    }

    // Handle episodes
    if (notification.type === 'new_episodes' && notification.series_id) {
      navigate.push(`/tv-series/${notification.series_id}`);
      return;
    }

    // Handle movie suggestions and new movies
    if (
      notification.type === 'movie_suggestion' ||
      notification.type === 'single_movie_suggestion' ||
      notification.type === 'new_movies'
    ) {
      if (notification.movie_ids && notification.movie_ids.length > 0) {
        const movieId = index !== undefined ? notification.movie_ids[index] : notification.movie_ids[0];
        if (movieId && movieId > 0) {
          navigate.push(`/movie/${movieId}`);
        }
      }
      return;
    }

    // Default: try movie IDs first, then TMDB IDs
    if (notification.movie_ids && notification.movie_ids.length > 0) {
      const movieId = index !== undefined ? notification.movie_ids[index] : notification.movie_ids[0];
      if (movieId && movieId > 0) {
        navigate.push(`/movie/${movieId}`);
      }
    } else if (notification.tmdb_ids && notification.tmdb_ids.length > 0) {
      const tmdbId = index !== undefined ? notification.tmdb_ids[index] : notification.tmdb_ids[0];
      navigate.push(`/tmdb-movie/${tmdbId}?type=movie`);
    }
  };

  const getNotificationIcon = (type: string, priority?: string) => {
    const iconProps = {
      className: `w-4 h-4 ${priority === 'high' ? 'animate-pulse' : ''}`,
      style: { filter: priority === 'high' ? 'drop-shadow(0 0 8px currentColor)' : undefined }
    };

    switch (type) {
      // Upcoming & Coming Soon
      case 'tmdb_upcoming':
      case 'tmdb_upcoming_tv':
      case 'tmdb_coming_soon':
        return <Calendar {...iconProps} />;
      // Now Playing/Airing
      case 'tmdb_now_playing':
      case 'tmdb_now_airing_tv':
        return <Sparkles {...iconProps} />;
      // Trending
      case 'tmdb_trending':
      case 'local_trending':
        return <TrendingUp {...iconProps} />;
      // Episodes
      case 'new_episodes':
        return <Tv {...iconProps} />;
      // New/Recently Added
      case 'new_movies':
      case 'recently_added':
        return <Plus {...iconProps} />;
      // Recommendations
      case 'movie_suggestion':
        return <Award {...iconProps} />;
      case 'single_movie_suggestion':
        return <Star {...iconProps} />;
      // Continue/Watch Again
      case 'watch_again':
      case 'continue_watching':
        return <RotateCcw {...iconProps} />;
      // Genre Based
      case 'genre_based':
        return <Heart {...iconProps} />;
      // System
      case 'download_complete':
        return <Check {...iconProps} />;
      // Default
      default:
        return <Bell {...iconProps} />;
    }
  };

  const getBackdropUrl = (notification: EnhancedNotification) => {
    // Use backend-provided backdrop URL
    if (notification.backdrop_url) {
      // Handle relative paths from backend
      if (notification.backdrop_url.startsWith('/api/')) {
        return `${apiUrl}${notification.backdrop_url}`;
      }
      return notification.backdrop_url;
    }

    // Fallback for local media
    if (notification.movie_ids && notification.movie_ids.length > 0) {
      return `${apiUrl}/api/thumbnails/${notification.movie_ids[0]}`;
    }

    return null;
  };

  const getLogoUrl = (notification: EnhancedNotification) => {
    // Use backend-provided logo URL
    if (notification.logo_url) {
      // Handle relative paths from backend
      if (notification.logo_url.startsWith('/api/')) {
        return `${apiUrl}${notification.logo_url}`;
      }
      return notification.logo_url;
    }
    return null;
  };

  const getPosterUrl = (notification: EnhancedNotification) => {
    // Use backend-provided poster URL
    if (notification.poster_url) {
      // Handle relative paths from backend
      if (notification.poster_url.startsWith('/api/')) {
        return `${apiUrl}${notification.poster_url}`;
      }
      return notification.poster_url;
    }

    // Fallback for local media
    if (notification.movie_ids && notification.movie_ids.length > 0) {
      return `${apiUrl}/api/posters/${notification.movie_ids[0]}`;
    }

    return null;
  };

  const formatTimestamp = (timestamp: number) => {
    const now = Date.now() / 1000;
    const diff = now - timestamp;

    if (diff < 60) return "Just now";
    if (diff < 3600) return `${Math.floor(diff / 60)}m ago`;
    if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`;
    if (diff < 604800) return `${Math.floor(diff / 86400)}d ago`;
    return new Date(timestamp * 1000).toLocaleDateString();
  };

  const [playing, setPlaying] = useState(false);
  const [muted, setMuted] = useState(true);
  const preferMuted = useRef(true);
  const sound = useRef<((mute: boolean) => void) | null>(null);
  const [focused, setFocused] = useState(false);
  const [inView, setInView] = useState(false);
  const container = useRef<HTMLDivElement>(null);
  const [failedLogo, setFailedLogo] = useState("");
  const index = currentIndex < notifications.length ? currentIndex : 0;
  const item = notifications[index];
  const banner = !config.highlightStyle || config.highlightStyle === "banner";
  const trailer = trailerID(item?.trailer_key);

  useEffect(() => {
    const node = container.current;
    if (!node) return;
    const observer = new IntersectionObserver(([entry]) => setInView(entry.isIntersecting));
    observer.observe(node);
    return () => observer.disconnect();
  }, [loading, banner, !!item]);

  useEffect(() => {
    if (!inView || isHovering || focused || config.autoScroll === false || notifications.length < 2 ||
      matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const seconds = Math.max(4, config.scrollInterval || (trailer ? 18 : 9));
    const timer = window.setTimeout(() => setCurrentIndex((index + 1) % notifications.length), seconds * 1000);
    return () => window.clearTimeout(timer);
  }, [index, notifications.length, inView, isHovering, focused, config.autoScroll, config.scrollInterval, trailer]);

  if (loading) return <div className="min-h-60 animate-pulse rounded-3xl bg-white/5" aria-label="Loading notifications"/>;
  if (!item) return <div className="flex items-center justify-center gap-3 rounded-3xl bg-white/5 p-10 text-white/65"><Bell size={18}/>No new updates</div>;

  if (banner) {
    const backdrop = getBackdropUrl(item);
    const logo = getLogoUrl(item);
    const poster = getPosterUrl(item);
    const externalId = item.series_id || item.movie_ids?.[0];
    const isp = externalId && externalId >= 1600000002 && externalId <= 2147483647 ? externalId : undefined;
    const tmdb = item.tmdb_ids?.[0];
    const mediaId = tmdb ? Number("9" + tmdb) : item.movie_ids?.[0];
    const title = item.series_name || item.tmdb_titles?.[0] || item.title;
    const meta = [item.year || item.release_date?.slice(0, 4), ...(item.genres || []).slice(0, 2),
      item.runtime ? item.runtime + " min" : null, item.rating ? "★ " + item.rating.toFixed(1) : null].filter(Boolean);
    const group = item.type === "movie_suggestion" || item.type === "continue_watching" ? item.media_details || [] : [];
    return (
      <div className={`notice-banner relative isolate min-w-0 rounded-3xl bg-zinc-900 text-white ${className}`}
        ref={container} role="region" aria-label={config.title || widget.name || "Notifications"}
        onMouseEnter={() => setIsHovering(true)} onMouseLeave={() => setIsHovering(false)}
        onFocus={() => setFocused(true)} onBlur={e=>{if (!e.currentTarget.contains(e.relatedTarget)) setFocused(false);}}>
        <div className="pointer-events-none absolute inset-0 -z-10 overflow-hidden rounded-[inherit]">
          <AnimatePresence initial={false}>
            <motion.div key={item.id} initial={{opacity:0}} animate={{opacity:1}} exit={{opacity:0}}
              transition={{duration:.55}} className="absolute inset-0 bg-zinc-900">
              {backdrop && <img src={backdrop} alt="" className="h-full w-full object-cover"/>}
            </motion.div>
          </AnimatePresence>
          {trailer && inView && <StreamPreview key={item.id} trailer={trailer} userMuted={preferMuted} soundRef={sound} onActive={setPlaying} onMute={setMuted}/>}
          <div className="notice-shade absolute inset-0"/>
        </div>

        <div className="notice-inner flex min-w-0 flex-col justify-between">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex min-w-0 flex-wrap items-center gap-2 text-sm font-semibold text-white/85">
              {config.showNotificationIcon !== false && getNotificationIcon(item.type)}
              <span>{config.title || widget.name || "Notifications"}</span>
              {config.showTimestamp && <span className="font-normal text-white/65">{formatTimestamp(item.timestamp)}</span>}
              {isRefreshing && <span>Updating…</span>}
            </div>
            {notifications.length > 1 && <div className="flex items-center gap-2">
              <span className="mr-1 text-sm tabular-nums text-white/80">{index+1} / {notifications.length}</span>
              <button type="button" className="release-arrow tv-focus" aria-label="Previous notification"
                onClick={()=>setCurrentIndex((index+notifications.length-1)%notifications.length)}><ChevronLeft size={19}/></button>
              <button type="button" className="release-arrow tv-focus" aria-label="Next notification"
                onClick={()=>setCurrentIndex((index+1)%notifications.length)}><ChevronRight size={19}/></button>
            </div>}
          </div>

          <div className="flex min-w-0 items-end gap-7">
            {poster && !group.length && <img key={poster} src={poster} alt="" onError={e=>e.currentTarget.hidden=true}
              className="notice-poster aspect-[2/3] shrink-0 rounded-2xl object-cover shadow-xl"/>}
            <div className="min-w-0 max-w-2xl flex-1">
              {logo && failedLogo!==logo ? <img src={logo} onError={()=>setFailedLogo(logo)} alt={title} className="mb-4 max-h-24 max-w-[80%] object-contain object-left"/>
                : <h2 className="notice-title font-bold leading-[1.08] tracking-tight">{title}</h2>}
              {!!meta.length && <p className="mt-3 text-sm font-medium text-white/75">{meta.join(" · ")}</p>}
              {item.message && item.message!==title && <p className="mt-3 text-base font-medium">{item.message}</p>}
              {item.overview && item.overview!==item.message && <p className="mt-2 text-sm leading-relaxed text-white/75 md:text-base">{item.overview}</p>}
              {item.type==="continue_watching" && !!item.progress && <progress className="mt-3 w-full max-w-xs" aria-label="Viewing progress" max={100} value={item.progress}/>}
              {group.length>1 && <div className="mt-4 flex flex-wrap gap-3">
                {group.slice(0,5).map((movie,i)=><button type="button" key={movie.id+"-"+i} onClick={()=>handleNotificationClick(item,i)}
                  className="tv-focus w-28 text-left text-xs font-medium">
                  <img src={movie.backdrop_url || movie.poster_url} alt="" className="mb-1 aspect-video w-full rounded-lg object-cover"/>
                  {movie.title}
                </button>)}
              </div>}
              <div className="mt-5 flex flex-wrap items-center gap-3">
                {!!(externalId || tmdb) && <button type="button" className="tv-btn tv-btn-primary" onClick={()=>handleNotificationClick(item)}>
                  <Info size={17}/>Details
                </button>}
                {isp ? <SaveTitle key={isp} compact id={isp}/> : !!mediaId && (
                  <MyListTooltip media={{id:mediaId,title,type:item.type.includes("tv")?"episode":"movie",
                    tmdb_id:tmdb,year:item.year,rating:item.rating,description:item.overview,poster_url:item.poster_url}}
                    isInMyList={isInMyList(mediaId)} collections={collections} onToggleMyList={()=>toggleMyList(mediaId)}
                    onAddToCollection={id=>addToCollection(id,mediaId)} onCollectionCreated={fetchCollections}>
                    <button type="button" aria-label="My List" className="release-arrow tv-focus">
                      {isInMyList(mediaId)?<Check size={18}/>:<Plus size={18}/>}
                    </button>
                  </MyListTooltip>
                )}
                {trailer && playing && <button type="button" data-hfx-sound="" aria-label={muted?"Unmute trailer":"Mute trailer"}
                  className="release-arrow tv-focus" onClick={()=>{preferMuted.current=!muted; sound.current?.(!muted);}}>
                  {muted?<VolumeX size={18}/>:<Volume2 size={18}/>}
                </button>}
              </div>
            </div>
          </div>
        </div>
      </div>
    );
  }

  // Return minimal style for other configurations
  return (
    <div className={`space-y-3 ${className}`}>
      <div className="flex items-center justify-between mb-4">
        <h3 className="text-lg font-semibold text-white flex items-center gap-2">
          <Bell className="w-5 h-5 text-white/70" />
          Recent Updates
        </h3>
        <div className="text-sm text-white/60">
          {notifications.length > 0 ? `${notifications.length} notification${notifications.length !== 1 ? 's' : ''}` : 'No notifications'}
        </div>
      </div>
      {notifications.slice(0, widget.maxItems || 8).map((notification, index) => (
        <div key={notification.id} className="p-4 rounded-xl bg-gray-800/50 border border-gray-700 cursor-pointer hover:bg-gray-700/50 transition-colors" onClick={() => handleNotificationClick(notification)}>
          <div className="flex items-center gap-3">
            {getNotificationIcon(notification.type, (notification as EnhancedNotification).priority)}
            <div className="flex-1">
              <p className="text-white font-medium">{notification.title}</p>
              <p className="text-gray-400 text-sm">{notification.message}</p>
              {config.showTimestamp && (
                <p className="text-xs text-gray-500 mt-1">
                  {formatTimestamp(notification.timestamp)}
                </p>
              )}
            </div>
            <ChevronRight className="w-4 h-4 text-gray-500" />
          </div>
        </div>
      ))}
    </div>
  );
};

export default NotificationWidget;