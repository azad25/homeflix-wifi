// API configuration for network access
export const getApiUrl = () => {
  // Check if we're in Docker environment
  const dockerApiUrl = process.env.NEXT_PUBLIC_API_URL;

  if (typeof window === 'undefined') {
    // Server-side: use Docker internal URL or localhost
    // Check if we're in dev mode (NODE_ENV or port detection)
    const isDev = process.env.NODE_ENV === 'development' || process.env.PORT === '3009';
    // const defaultPort = isDev ? '8253' : '8252';
    const defaultPort = '8252';
    return dockerApiUrl || `http://localhost:${defaultPort}`;
  }

  const hostname = window.location.hostname;

  // Local network access: connect directly to backend port
  const isLocal = hostname === 'localhost' || hostname === '127.0.0.1' ||
    /^192\.168\./.test(hostname) || /^10\./.test(hostname) ||
    /^172\.(1[6-9]|2\d|3[01])\./.test(hostname);

  if (isLocal) {
    return `http://${hostname}:8252`;
  }

  // External access (ngrok, cloudflare, etc.): use the frontend origin so
  // all /api/* requests go through Next.js rewrites → localhost:8252
  return window.location.origin;
};

export const getApiHost = () => {
  if (typeof window === 'undefined') {
    return 'localhost';
  }
  return window.location.hostname;
};

export const getSeriesPosterUrl = (seriesId: number | string) => {
  return `${getApiUrl()}/api/series/${seriesId}/poster`;
};

export const getSeriesLogoUrl = (seriesId: number | string) => {
  return `${getApiUrl()}/api/series/${seriesId}/logo`;
};

export const getSeriesBackdropUrl = (seriesId: number | string) => {
  return `${getApiUrl()}/api/series/${seriesId}/backdrop`;
};

export const API_ENDPOINTS = {
  media: '/api/media',
  genres: '/api/genres',
  series: '/api/series',
  stream: (id: number) => `/api/stream/${id}`,
  thumbnails: (id: number) => `/api/thumbnails/${id}`,
  posters: (id: number) => `/api/posters/${id}`,
  previewClips: (id: number) => `/api/preview-clips/${id}`,
  subtitles: (id: number) => `/api/subtitles/${id}`,
  search: '/api/media/search',
  popular: '/api/popular',
  recent: '/api/recent',
  recommendations: (userId: number) => `/api/recommendations/${userId}`,
  watchlist: '/api/user/watchlist',
  ratings: '/api/user/ratings',
  progress: (id: number) => `/api/user/progress/${id}`,
  admin: {
    updateGenres: '/api/admin/update-genres',
    scan: '/api/admin/scan',
  }
};

// Enhanced asset URL builders with fallback support (thumbnails, posters, and previews)
export const getAssetUrl = (type: 'thumbnail' | 'poster' | 'preview', id: number, fallback = true) => {
  const baseUrl = getApiUrl();
  let primaryUrl: string;

  if (type === 'preview') {
    primaryUrl = `${baseUrl}/api/preview-clips/${id}`;
  } else {
    primaryUrl = `${baseUrl}/api/${type}s/${id}`;
  }

  if (!fallback) {
    return primaryUrl;
  }

  // Return array of URLs to try in order with cache busting
  const timestamp = Date.now();
  const urls = [primaryUrl];

  // Add alternative asset endpoints
  if (type !== 'preview') {
    urls.push(`${baseUrl}/api/assets/${type}s/${id}`);
  }

  // Add cache busting version
  urls.push(`${primaryUrl}?t=${timestamp}`);

  return urls;
};

// Netflix-like asset loading with preloading and caching (thumbnails, posters, and previews)
export const loadAssetWithFallback = async (type: 'thumbnail' | 'poster' | 'preview', id: number): Promise<string> => {
  const urls = getAssetUrl(type, id, true) as string[];

  for (const url of urls) {
    try {
      const response = await fetch(url, { method: 'HEAD' });
      if (response.ok) {
        return url;
      }
    } catch (error) {
      continue;
    }
  }

  // Return first URL as fallback even if it fails
  return urls[0];
};

// Preload assets for faster first paint of rows/heroes.
// Loads the primary URL directly: the browser cache and the <img> fallback
// handle misses. (This used to HEAD-probe up to three URLs per asset - one
// with a cache-busting ?t= - for 20 items x N types on every widget render,
// i.e. dozens of extra requests that also defeated HTTP caching.)
const preloadedAssetUrls = new Set<string>();
const idle = (fn: () => void) => {
  if (typeof window === 'undefined') return;
  const ric = (window as any).requestIdleCallback as ((cb: () => void, o?: any) => void) | undefined;
  if (ric) ric(fn, { timeout: 1500 });
  else setTimeout(fn, 50);
};

export const preloadAssets = (mediaList: any[], types: ('thumbnail' | 'poster' | 'preview')[] = ['poster', 'thumbnail']) => {
  if (typeof window === 'undefined' || !Array.isArray(mediaList)) return Promise.resolve([]);
  idle(() => {
    mediaList.slice(0, 20).forEach((media, index) => {
      if (!media || media.id == null) return;
      types.forEach(type => {
        // Video previews are heavy: only warm metadata for the first few.
        if (type === 'preview' && index >= 3) return;
        const url = getAssetUrl(type, media.id, false) as string;
        if (preloadedAssetUrls.has(url)) return;
        preloadedAssetUrls.add(url);
        if (type === 'preview') {
          const video = document.createElement('video');
          video.preload = 'metadata';
          video.muted = true;
          video.src = url;
        } else {
          const img = new Image();
          img.decoding = 'async';
          img.src = url;
        }
      });
    });
  });
  return Promise.resolve([]);
};

// Enhanced API call with retry logic for assets
export const apiCallWithRetry = async (urls: string | string[], options?: RequestInit, maxRetries = 3) => {
  const urlsToTry = Array.isArray(urls) ? urls : [urls];

  for (let i = 0; i < urlsToTry.length; i++) {
    const url = urlsToTry[i];

    for (let retry = 0; retry < maxRetries; retry++) {
      try {
        const response = await fetch(url, {
          ...options,
          headers: {
            'Content-Type': 'application/json',
            ...options?.headers,
          },
        });

        if (response.ok) {
          return response;
        }

        // If this is the last URL and last retry, throw the error
        if (i === urlsToTry.length - 1 && retry === maxRetries - 1) {
          throw new Error(`API call failed: ${response.status} ${response.statusText}`);
        }

        // If not the last retry for this URL, wait a bit before retrying
        if (retry < maxRetries - 1) {
          await new Promise(resolve => setTimeout(resolve, 1000 * (retry + 1)));
        }

      } catch (error) {
        // If this is the last URL and last retry, throw the error
        if (i === urlsToTry.length - 1 && retry === maxRetries - 1) {
          throw error;
        }

        // If not the last retry for this URL, wait a bit before retrying
        if (retry < maxRetries - 1) {
          await new Promise(resolve => setTimeout(resolve, 1000 * (retry + 1)));
        }
      }
    }
  }

  throw new Error('All API endpoints failed');
};

// Persistent stale-while-revalidate cache.
// - Fresh (< FRESH_TTL): served from cache, no network.
// - Stale (< STALE_TTL): served from cache INSTANTLY, refreshed in background.
// - Persisted to localStorage, so reloads and next-day visits paint from
//   cache immediately instead of waiting on the network.
const FRESH_TTL = 60 * 1000; // 1 minute: no revalidation at all
const STALE_TTL = 24 * 60 * 60 * 1000; // 24h: serve + revalidate in background
const MAX_PERSIST_BYTES = 500 * 1024; // don't persist giant payloads
const LS_PREFIX = 'hfx-api:';

type CacheEntry = { data: any; timestamp: number };
const apiCache = new Map<string, CacheEntry>();
const inflightRevalidations = new Set<string>();

const persistEntry = (key: string, entry: CacheEntry) => {
  if (typeof window === 'undefined') return;
  try {
    const serialized = JSON.stringify(entry);
    if (serialized.length > MAX_PERSIST_BYTES) return;
    window.localStorage.setItem(LS_PREFIX + key, serialized);
  } catch {
    // Quota exceeded: drop the oldest persisted entries and retry once
    try {
      const keys: { k: string; t: number }[] = [];
      for (let i = 0; i < window.localStorage.length; i++) {
        const k = window.localStorage.key(i);
        if (k && k.startsWith(LS_PREFIX)) {
          try {
            keys.push({ k, t: JSON.parse(window.localStorage.getItem(k) || '{}').timestamp || 0 });
          } catch {
            window.localStorage.removeItem(k);
          }
        }
      }
      keys.sort((a, b) => a.t - b.t);
      keys.slice(0, Math.max(1, Math.floor(keys.length / 4))).forEach(({ k }) => window.localStorage.removeItem(k));
      window.localStorage.setItem(LS_PREFIX + key, JSON.stringify(entry));
    } catch {
      /* give up quietly - cache is best-effort */
    }
  }
};

const readEntry = (key: string): CacheEntry | null => {
  const mem = apiCache.get(key);
  if (mem) return mem;
  if (typeof window === 'undefined') return null;
  try {
    const raw = window.localStorage.getItem(LS_PREFIX + key);
    if (!raw) return null;
    const entry = JSON.parse(raw) as CacheEntry;
    apiCache.set(key, entry); // promote to memory
    return entry;
  } catch {
    return null;
  }
};

const storeEntry = (key: string, data: any) => {
  const entry = { data, timestamp: Date.now() };
  apiCache.set(key, entry);
  persistEntry(key, entry);
};

// Invalidate cached GET responses; optionally only those whose endpoint
// contains `match`. Call after mutations that must be visible immediately.
export const invalidateApiCache = (match?: string) => {
  for (const key of Array.from(apiCache.keys())) {
    if (!match || key.includes(match)) apiCache.delete(key);
  }
  if (typeof window === 'undefined') return;
  try {
    for (let i = window.localStorage.length - 1; i >= 0; i--) {
      const k = window.localStorage.key(i);
      if (k && k.startsWith(LS_PREFIX) && (!match || k.includes(match))) {
        window.localStorage.removeItem(k);
      }
    }
  } catch {
    /* best-effort */
  }
};

const fetchAndStore = async (url: string, cacheKey: string, options?: RequestInit, cacheable = true) => {
  const response = await fetch(url, {
    ...options,
    headers: {
      'Content-Type': 'application/json',
      ...options?.headers,
    },
  });
  if (!response.ok) {
    throw new Error(`API call failed: ${response.status} ${response.statusText}`);
  }
  const data = await response.json();
  if (cacheable) storeEntry(cacheKey, data);
  return data;
};

// Helper function to make API calls with caching
export const apiCall = async (endpoint: string, options?: RequestInit, useCache = true) => {
  const baseUrl = getApiUrl();
  const url = `${baseUrl}${endpoint}`;
  const isGet = !options || !options.method || options.method === 'GET';
  const cacheKey = `${url}-${JSON.stringify(options)}`;

  if (useCache && isGet) {
    const cached = readEntry(cacheKey);
    if (cached) {
      const age = Date.now() - cached.timestamp;
      if (age < FRESH_TTL) {
        return cached.data;
      }
      if (age < STALE_TTL) {
        // Serve stale instantly, refresh in the background
        if (!inflightRevalidations.has(cacheKey)) {
          inflightRevalidations.add(cacheKey);
          fetchAndStore(url, cacheKey, options)
            .catch(() => { /* keep stale data on failure */ })
            .finally(() => inflightRevalidations.delete(cacheKey));
        }
        return cached.data;
      }
    }
  }

  return fetchAndStore(url, cacheKey, options, useCache && isGet);
};
// Session management for unique recommendations
let sessionId: string | null = null;

export const getSessionId = (): string => {
  if (!sessionId) {
    // Generate session ID based on browser fingerprint and timestamp
    // Check if we're in a browser environment
    if (typeof window !== 'undefined' && typeof navigator !== 'undefined') {
      const fingerprint = navigator.userAgent + screen.width + screen.height + new Date().getTimezoneOffset();
      const timestamp = Date.now();
      sessionId = btoa(fingerprint + timestamp).replace(/[^a-zA-Z0-9]/g, '').substring(0, 16);
    } else {
      // Fallback for server-side rendering
      const timestamp = Date.now();
      sessionId = btoa('server-' + timestamp).replace(/[^a-zA-Z0-9]/g, '').substring(0, 16);
    }
  }
  return sessionId;
};

// Enhanced API call with session awareness for recommendations
export const apiCallWithSession = async (endpoint: string, options?: RequestInit) => {
  const baseUrl = getApiUrl();
  const url = `${baseUrl}${endpoint}`;

  const response = await fetch(url, {
    ...options,
    headers: {
      'Content-Type': 'application/json',
      'X-Session-ID': getSessionId(),
      ...options?.headers,
    },
  });

  if (!response.ok) {
    throw new Error(`API call failed: ${response.status} ${response.statusText}`);
  }

  return response.json();
};

// Netflix-like recommendation fetching with session awareness
export const fetchUniqueRecommendations = async (type: string = 'mixed', limit: number = 20) => {
  try {
    return await apiCallWithSession(`/api/recommendations/unique?type=${type}&limit=${limit}`);
  } catch (error) {
    console.warn('Unique recommendations failed, falling back to regular recommendations');
    return await apiCall(`/api/recommendations/${type}?limit=${limit}`);
  }
};

// Smart search with enhanced backend
export const smartSearch = async (query: string, limit?: number) => {
  if (!query.trim()) {
    return [];
  }

  try {
    return await apiCall(`/api/media/search?q=${encodeURIComponent(query.trim())}${limit ? `&limit=${limit}` : ''}`);
  } catch (error) {
    console.error('Smart search failed:', error);
    throw error;
  }
};

// Fetch media by genre
export const fetchMediaByGenre = async (genre: string, page: number = 1, limit?: number) => {
  try {
    const params = new URLSearchParams();
    params.set('page', String(page));
    if (limit && limit > 0) {
      params.set('limit', String(limit));
    }
    return await apiCall(`/api/media/genre/${encodeURIComponent(genre)}?${params.toString()}`);
  } catch (error) {
    console.error(`Failed to fetch media for genre ${genre}:`, error);
    throw error;
  }
};
