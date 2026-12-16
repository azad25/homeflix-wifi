"use client";

import { tmdbTitles, unify, type Hit } from "@/lib/unifiedSearch";
import { ispData, ispHref, type ISPPage } from "@/lib/ispLibrary";
import BrandLogo from "@/components/brand/BrandLogo";
import React, { useState, useEffect, useRef } from "react";
import { motion, AnimatePresence } from "framer-motion";
import { Radio, Search, Bell, User, Menu, X, Film, Tv, Music, List, Compass, Settings, HelpCircle, Info, Users } from "lucide-react";
import { usePathname } from "next/navigation";
import NavigationLink from "./NavigationLink";
import { useNavigate } from "@/hooks/useNavigate";
import { getApiUrl } from "@/lib/api";
import NotificationDropdown from "./NotificationDropdown";
import { Notification, NotificationResponse, NotificationCountResponse } from "@/types/notifications";
import { getCachedNavData, cacheNavData } from "@/utils/navCache";

interface NavbarProps {
  onSearch?: (query: string) => void;
}

interface TMDBSearchResult {
  ispHref?: string;
  /** Where the title is: "In Library" or the ISP provider's name. */
  where?: string;
  id: number;
  title: string;
  original_title: string;
  overview: string;
  release_date: string;
  poster_path: string;
  backdrop_path: string;
  vote_average: number;
  vote_count: number;
  popularity: number;
  media_type: "movie" | "tv";
  adult: boolean;
  genre_ids: number[];
  is_local?: boolean;
  logo_path?: string;
}

interface TMDBSuggestionsResponse {
  results: TMDBSearchResult[];
  total_results: number;
}

const Navbar: React.FC<NavbarProps> = ({ onSearch }) => {
  const navigate = useNavigate();
  const pathname = usePathname();
  const [isScrolled, setIsScrolled] = useState(false);
  const [isSearchOpen, setIsSearchOpen] = useState(false);
  const [searchQuery, setSearchQuery] = useState("");
  const [isSidebarOpen, setIsSidebarOpen] = useState(false);
  const [suggestions, setSuggestions] = useState<TMDBSearchResult[]>([]);
  const [showSuggestions, setShowSuggestions] = useState(false);
  const [isLoadingSuggestions, setIsLoadingSuggestions] = useState(false);
  const searchInputRef = useRef<HTMLInputElement>(null);
  const suggestionsRef = useRef<HTMLDivElement>(null);
  const [dynamicPages, setDynamicPages] = useState<Array<{ slug: string; title: string }>>([]);
  const [homePageSlug, setHomePageSlug] = useState<string | null>(null);
  const [isInitialLoad, setIsInitialLoad] = useState(true);

  // Preload dynamic pages and home page data immediately
  useEffect(() => {
    const loadNavData = async () => {
      try {
        // Try to load from cache first for instant display
        const cachedData = getCachedNavData();
        if (cachedData) {
          setDynamicPages(cachedData.dynamicPages);
          setHomePageSlug(cachedData.homePageSlug);
          setIsInitialLoad(false);
        }

        const apiUrl = getApiUrl();

        // Load both nav pages and home page in parallel
        const [navResponse, homeResponse] = await Promise.all([
          fetch(`${apiUrl}/api/pages/nav`).then(r => r.ok ? r.json() : []),
          fetch(`${apiUrl}/api/pages/home`).then(r => r.ok ? r.json() : null)
        ]);

        // Set dynamic pages
        const newDynamicPages = Array.isArray(navResponse)
          ? navResponse.map((p: any) => ({ slug: p.slug, title: p.title }))
          : [];

        // Set home page slug
        const newHomePageSlug = (homeResponse && homeResponse.slug) ? homeResponse.slug : null;

        setDynamicPages(newDynamicPages);
        setHomePageSlug(newHomePageSlug);
        setIsInitialLoad(false);

        // Cache the results
        cacheNavData(newDynamicPages, newHomePageSlug);

      } catch (error) {
        console.error('Failed to load navigation data:', error);
        setDynamicPages([]);
        setHomePageSlug(null);
        setIsInitialLoad(false);
      }
    };

    loadNavData();
  }, []);
  const [notifications, setNotifications] = useState<Notification[]>([]);
  const [notificationCount, setNotificationCount] = useState(0);
  const [isNotificationOpen, setIsNotificationOpen] = useState(false);
  const notificationRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const handleScroll = () => {
      setIsScrolled(window.scrollY > 50);
    };

    window.addEventListener("scroll", handleScroll);
    return () => window.removeEventListener("scroll", handleScroll);
  }, []);

  // Notification state
  useEffect(() => {
    const handleClickOutside = (event: MouseEvent) => {
      if (
        suggestionsRef.current &&
        !suggestionsRef.current.contains(event.target as Node) &&
        searchInputRef.current &&
        !searchInputRef.current.contains(event.target as Node)
      ) {
        setShowSuggestions(false);
      }
    };

    document.addEventListener("mousedown", handleClickOutside);
    return () => document.removeEventListener("mousedown", handleClickOutside);
  }, []);

  // Fetch notifications
  const fetchNotifications = async () => {
    try {
      const apiUrl = getApiUrl();

      // Fetch notifications
      const response = await fetch(`${apiUrl}/api/notifications?limit=50`);
      if (response.ok) {
        const data: NotificationResponse = await response.json();
        setNotifications(data.notifications || []);
      }

      // Fetch notification count separately
      const countResponse = await fetch(`${apiUrl}/api/notifications/count`);
      if (countResponse.ok) {
        const countData: NotificationCountResponse = await countResponse.json();
        setNotificationCount(countData.count || 0);
      }
    } catch (error) {
      console.error("Failed to fetch notifications:", error);
    }
  };

  // Fetch notifications on mount and periodically
  useEffect(() => {
    fetchNotifications();

    // Refresh notifications every 2 minutes
    const interval = setInterval(() => {
      fetchNotifications();
    }, 2 * 60 * 1000);

    return () => clearInterval(interval);
  }, []);

  // Handle clicks outside notification dropdown
  useEffect(() => {
    const handleClickOutside = (event: MouseEvent) => {
      if (
        notificationRef.current &&
        !notificationRef.current.contains(event.target as Node)
      ) {
        setIsNotificationOpen(false);
      }
    };

    document.addEventListener("mousedown", handleClickOutside);
    return () => document.removeEventListener("mousedown", handleClickOutside);
  }, []);

  useEffect(() => {
    const query = searchQuery.trim();
    setSuggestions([]);
    setShowSuggestions(false);
    setIsLoadingSuggestions(false);
    if (query.length < 2) return;
    const controller = new AbortController();
    const { signal } = controller;
    const timer = setTimeout(() => {
      const q = encodeURIComponent(query);
      setIsLoadingSuggestions(true);
      let local: TMDBSearchResult[] = [], isp: TMDBSearchResult[] = [], tmdb: TMDBSearchResult[] = [];
      let pending = 3;
      // One list for all three sources, ranked by how well the title matches
      // (lib/unifiedSearch): library hits that only match in their description
      // no longer push ISP and TMDB titles out of the eight rows.
      function update() {
        if (signal.aborted) return;
        pending--;
        const hits: Hit<TMDBSearchResult>[] = [
          ...local.map(item => ({ source: "library" as const, title: item.title, item })),
          ...isp.map(item => ({ source: "isp" as const, title: item.title, item })),
          ...tmdb.map(item => ({ source: "tmdb" as const, title: item.title, item })),
        ];
        const combined = unify(query, hits).map(h => h.item);
        setSuggestions(combined);
        setShowSuggestions(combined.length > 0);
        setIsLoadingSuggestions(pending > 0 && combined.length === 0);
      }
      fetch(getApiUrl() + "/api/media/search?q=" + q + "&limit=20", { signal })
        .then(r => r.ok ? r.json() : null)
        .then((data: any[] | null) => {
          local = (Array.isArray(data) ? data : []).map((m: any) => {
            const show = m.series_id != null || m.type === "tv" || m.type === "series" || m.type === "episode";
            const id = show ? Number(m.series_id ?? m.id) : Number(m.id);
            return {
              id, title: show && m.type === "episode" ? (m.series_title || m.title) : m.title, original_title: m.title,
              overview: m.description || "", release_date: m.year ? m.year + "-01-01" : (m.release_date || ""),
              poster_path: show ? `/api/series/${id}/poster` : `/api/posters/${id}`, backdrop_path: "",
              vote_average: m.rating || 0, vote_count: 0, popularity: 0, media_type: show ? "tv" : "movie",
              adult: false, genre_ids: [], ispHref: show ? `/tv-series/${id}` : `/movie/${id}`, where: "In Library",
            } as TMDBSearchResult;
          });
        }).catch(() => {}).finally(update);
      fetch(getApiUrl() + "/api/tmdb/suggestions?q=" + q, { signal })
        .then(r => r.ok ? r.json() : null)
        .then((data: TMDBSuggestionsResponse | null) => {
          tmdb = tmdbTitles(data?.results)
            .sort((a, b) => (b.vote_count || 0) - (a.vote_count || 0) || (b.popularity || 0) - (a.popularity || 0))
            .map(r => ({ ...r, where: "TMDB" }));
        }).catch(() => {}).finally(update);
      ispData<ISPPage>("titles?surface=search&q=" + q, signal)
        .then(data => {
          isp = (data.items || []).slice(0, 12).map(i => ({
            id: i.id, title: i.title, original_title: i.title, overview: i.description || "",
            release_date: i.year ? i.year + "-01-01" : "", poster_path: i.poster || "",
            backdrop_path: "", vote_average: i.rating || 0, vote_count: 0, popularity: 0,
            media_type: i.episode != null || i.season != null ? "tv" : "movie", adult: false, genre_ids: [], ispHref: ispHref(i), where: i.provider,
          }));
        }).catch(() => {}).finally(update);
    }, 300);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [searchQuery]);

  const handleSearch = (e: React.FormEvent) => {
    e.preventDefault();
    if (searchQuery.trim()) {
      if (onSearch) {
        onSearch(searchQuery.trim());
      } else {
        // Navigate to search page if no onSearch handler provided
        navigate.push(`/search?q=${encodeURIComponent(searchQuery.trim())}`);
      }
      setIsSearchOpen(false);
      setShowSuggestions(false);
    }
  };

  const handleSuggestionClick = (suggestion: TMDBSearchResult) => {
    navigate.push(suggestion.ispHref || `/tmdb-movie/${suggestion.id}?type=${suggestion.media_type}`);
    setIsSearchOpen(false);
    setShowSuggestions(false);
    setSearchQuery("");
  };

  const handleInputChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const value = e.target.value;
    console.log(`📝 Input changed: "${value}"`);
    setSearchQuery(value);

    // Show suggestions immediately if we have cached results and user is typing
    if (value.trim().length > 1 && suggestions.length > 0) {
      setShowSuggestions(true);
    }
  };

  const handleInputFocus = () => {
    console.log(`🎯 Input focused, suggestions available: ${suggestions.length}`);
    if (suggestions.length > 0) {
      setShowSuggestions(true);
    }
  };

  const getPosterUrl = (posterPath: string) => {
    if (posterPath?.startsWith("/api/isp/") || /^https?:\/\//.test(posterPath || "")) return posterPath;
    if (!posterPath) {
      return 'data:image/svg+xml;base64,PHN2ZyB3aWR0aD0iNDgiIGhlaWdodD0iNjQiIHZpZXdCb3g9IjAgMCA0OCA2NCIgZmlsbD0ibm9uZSIgeG1sbnM9Imh0dHA6Ly93d3cudzMub3JnLzIwMDAvc3ZnIj4KPHJlY3Qgd2lkdGg9IjQ4IiBoZWlnaHQ9IjY0IiBmaWxsPSIjMzc0MTUxIi8+CjxwYXRoIGQ9Ik0yNCAzMkMzMC42Mjc0IDMyIDM2IDI2LjYyNzQgMzYgMjBDMzYgMTMuMzcyNiAzMC42Mjc0IDggMjQgOEMxNy4zNzI2IDggMTIgMTMuMzcyNiAxMiAyMEMxMiAyNi42Mjc0IDE3LjM3MjYgMzIgMjQgMzJaIiBmaWxsPSIjNkI3Mjg4Ii8+CjxwYXRoIGQ9Ik0xMiA0NEMxMiAzNi4yNjggMTguMjY4IDMwIDI2IDMwSDIyQzI5LjczMiAzMCAzNiAzNi4yNjggMzYgNDRWNTZIMTJWNDRaIiBmaWxsPSIjNkI3Mjg4Ii8+Cjwvc3ZnPgo=';
    }
    if (posterPath.startsWith('/api/')) {
      return `${getApiUrl()}${posterPath}`;
    }
    return `https://image.tmdb.org/t/p/w92${posterPath}`;
  };

  const formatDate = (dateString: string) => {
    if (!dateString) return '';
    const year = new Date(dateString).getFullYear();
    return year ? `(${year})` : '';
  };

  interface NavItem {
    name: string;
    href: string;
  }

  const TOP_TABS: NavItem[] = [
    { name: "Home", href: "/" },
    { name: "Movies", href: "/movies" },
    { name: "TV Shows", href: "/tv-shows" },
    { name: "Channels", href: "/providers" },
    { name: "Trailers", href: "/trailers" },
    { name: "My List", href: "/my-list" },
    { name: "Library", href: "/browse" },
  ];

  const navItems: NavItem[] = [
    // { name: "Movies", href: "/movies" },
    // { name: "TV Shows", href: "/tv-shows" },
    // { name: "Music", href: "/music" },
    // { name: "Trailers", href: "/trailers" },
    // { name: "New & Popular", href: "/new-popular" },
    // { name: "My List", href: "/my-list" },
    // { name: "Browse", href: "/browse" },
  ];

  return (
    // No mount animation: every page renders its own Navbar, so a slide-in
    // replayed on each navigation and made page changes feel slow.
    <nav
      // No border and no hard-edged blurred bar: a transparent border-b
      // repeated the gradient's dark top colour underneath it (background is
      // sized to the padding box), drawing a 1px black line under the nav, and
      // the blurred bar's edge read as a dark seam over hero artwork. The tab
      // pill carries its own glass, so the bar is just a soft fade.
      className={`fixed top-0 left-0 right-0 z-40 transition-opacity duration-300 ${isScrolled
        ? "bg-gradient-to-b from-black/90 via-black/60 to-transparent"
        : "bg-gradient-to-b from-black/60 to-transparent"
        }`}
    >
      <div className="px-4 md:px-8 lg:px-16">
        <div className="flex items-center justify-between h-16">
          {/* Logo */}
          <div className="flex items-center gap-8">
            <NavigationLink
              href="/"
              className="text-2xl font-black tracking-tight text-white drop-shadow-md hover:scale-105 transition-transform cursor-pointer flex items-center"
              onClick={(e) => {
                // If there's a custom home page and user wants to bypass it, add ?original=true
                // This can be triggered by holding Ctrl/Cmd while clicking
                if (homePageSlug && (e.ctrlKey || e.metaKey)) {
                  e.preventDefault();
                  navigate.push("/?original=true");
                  return;
                }
                // Already home: scroll to top instead of a full page reload.
                if (pathname === "/") {
                  e.preventDefault();
                  window.scrollTo({ top: 0, behavior: "smooth" });
                }
              }}
            >
              <BrandLogo size="md" className="max-[355px]:[&>span]:hidden" />
            </NavigationLink>
          </div>

          {/* Apple TV style tab bar */}
          <div className="absolute left-1/2 hidden -translate-x-1/2 lg:block">
            <div className="flex items-center gap-0.5 rounded-full bg-white/[0.08] p-1 backdrop-blur-2xl backdrop-saturate-150 border border-white/[0.06]">
              {TOP_TABS.map((tab) => {
                const active = tab.href === "/" ? pathname === "/" : pathname?.startsWith(tab.href);
                return (
                  <NavigationLink
                    key={tab.href}
                    href={tab.href}
                    className={`tv-focus whitespace-nowrap rounded-full px-2 min-[1150px]:px-3 py-1.5 text-[13px] font-semibold tracking-[-0.01em] transition-colors duration-200 xl:px-4 xl:text-[14px] ${active ? "bg-white text-black" : "text-white/75 hover:text-white hover:bg-white/10"
                      }`}
                  >
                    {tab.name}
                  </NavigationLink>
                );
              })}
            </div>
          </div>

          {/* Right Side */}
          <div className="flex items-center gap-3 sm:gap-4">
            {/* Search */}
            <div className="relative">
              {isSearchOpen ? (
                <div className="fixed inset-x-4 top-3 z-50 rounded-xl bg-black sm:absolute sm:inset-x-auto sm:right-0 sm:-top-5 sm:w-80">
                  <motion.form
                    initial={{ width: 0, opacity: 0 }}
                    animate={{ width: "100%", opacity: 1 }}
                    exit={{ width: 0, opacity: 0 }}
                    onSubmit={handleSearch}
                    className="flex items-center bg-black/50 border border-white/30 rounded-lg overflow-hidden"
                  >
                    <input
                      ref={searchInputRef}
                      type="text"
                      value={searchQuery}
                      onChange={handleInputChange}
                      onFocus={handleInputFocus}
                      placeholder="Search movies & TV shows..."
                      className="flex-1 bg-transparent text-white px-4 py-2 outline-none placeholder-white/50"
                      autoFocus
                    />
                    <button
                      type="button"
                      onClick={() => {
                        setIsSearchOpen(false);
                        setShowSuggestions(false);
                        setSearchQuery("");
                      }}
                      className="p-2 text-white/70 hover:text-white"
                    >
                      <X className="w-4 h-4" />
                    </button>
                  </motion.form>

                  {/* Search Suggestions Dropdown */}
                  <AnimatePresence>
                    {showSuggestions && (
                      <motion.div
                        ref={suggestionsRef}
                        initial={{ opacity: 0, y: -10 }}
                        animate={{ opacity: 1, y: 0 }}
                        exit={{ opacity: 0, y: -10 }}
                        className="absolute top-full left-0 right-0 mt-2 bg-black/95 backdrop-blur-sm border border-white/20 rounded-lg shadow-2xl z-50 max-h-96 overflow-y-auto"
                      >
                        {isLoadingSuggestions ? (
                          <div className="p-4 text-center text-white/60">
                            <div className="animate-spin w-5 h-5 border-2 border-white/80 border-t-transparent rounded-full mx-auto"></div>
                            <span className="ml-2">Searching...</span>
                          </div>
                        ) : suggestions.length > 0 ? (
                          <div className="py-2">
                            {suggestions.slice(0, 8).map((suggestion) => (
                              <button
                                key={suggestion.ispHref || `${suggestion.media_type}-${suggestion.id}`}
                                onClick={() => handleSuggestionClick(suggestion)}
                                className="w-full px-4 py-3 text-left hover:bg-white/10 transition-colors flex items-center gap-3 group"
                              >
                                <div className="flex-shrink-0">
                                  <img
                                    src={getPosterUrl(suggestion.poster_path)}
                                    alt={suggestion.title}
                                    className="w-12 h-16 object-cover rounded bg-gray-800"
                                    onError={(e) => {
                                      const target = e.target as HTMLImageElement;
                                      target.src = 'data:image/svg+xml;base64,PHN2ZyB3aWR0aD0iNDgiIGhlaWdodD0iNjQiIHZpZXdCb3g9IjAgMCA0OCA2NCIgZmlsbD0ibm9uZSIgeG1sbnM9Imh0dHA6Ly93d3cudzMub3JnLzIwMDAvc3ZnIj4KPHJlY3Qgd2lkdGg9IjQ4IiBoZWlnaHQ9IjY0IiBmaWxsPSIjMzc0MTUxIi8+CjxwYXRoIGQ9Ik0yNCAzMkMzMC42Mjc0IDMyIDM2IDI2LjYyNzQgMzYgMjBDMzYgMTMuMzcyNiAzMC42Mjc0IDggMjQgOEMxNy4zNzI2IDggMTIgMTMuMzcyNiAxMiAyMEMxMiAyNi42Mjc0IDE3LjM3MjYgMzIgMjQgMzJaIiBmaWxsPSIjNkI3Mjg4Ii8+CjxwYXRoIGQ9Ik0xMiA0NEMxMiAzNi4yNjggMTguMjY4IDMwIDI2IDMwSDIyQzI5LjczMiAzMCAzNiAzNi4yNjggMzYgNDRWNTZIMTJWNDRaIiBmaWxsPSIjNkI3Mjg4Ii8+Cjwvc3ZnPgo=';
                                    }}

                                  />

                                </div>
                                <div className="flex-1 min-w-0">
                                  <div className="flex items-center gap-2 mb-1">
                                    {suggestion.media_type === 'movie' ? (
                                      <Film className="w-4 h-4 text-blue-400 flex-shrink-0" />
                                    ) : (
                                      <Tv className="w-4 h-4 text-green-400 flex-shrink-0" />
                                    )}

                                    <div className="min-w-0 flex-1">
                                      <h4 className="text-white font-medium truncate group-hover:text-white transition-colors">
                                        {suggestion.title}
                                      </h4>
                                    </div>

                                    <span className="text-gray-400 text-sm flex-shrink-0">
                                      {formatDate(suggestion.release_date)}
                                    </span>
                                  </div>
                                  {suggestion.overview && (
                                    <p className="text-gray-400 text-sm line-clamp-2">
                                      {suggestion.overview}
                                    </p>
                                  )}
                                  <div className="flex items-center gap-2 mt-1 flex-wrap">
                                    {suggestion.vote_average && suggestion.vote_average > 0 && (
                                      <span className="text-yellow-400 text-sm">
                                        ★ {suggestion.vote_average.toFixed(1)}
                                      </span>
                                    )}
                                    {suggestion.vote_count > 0 && (
                                      <span className="text-gray-500 text-xs">
                                        ({suggestion.vote_count.toLocaleString()} votes)
                                      </span>
                                    )}
                                    <span className={`text-xs px-2 py-0.5 rounded-full border ${suggestion.media_type === 'movie'
                                      ? 'text-blue-400 border-blue-400/30 bg-blue-500/10'
                                      : 'text-green-400 border-green-400/30 bg-green-500/10'
                                      }`}>
                                      {suggestion.media_type === 'movie' ? 'Movie' : 'TV Show'}
                                    </span>
                                    {suggestion.where && (
                                      <span className="text-xs px-2 py-0.5 rounded-full border border-white/20 bg-white/10 text-white/80">
                                        {suggestion.where}
                                      </span>
                                    )}
                                  </div>
                                </div>
                              </button>
                            ))}
                            {searchQuery.trim() && (
                              <div className="border-t border-white/10 mt-2 pt-2">
                                <button
                                  onClick={() => {
                                    navigate.push(`/search?q=${encodeURIComponent(searchQuery.trim())}`);
                                    setIsSearchOpen(false);
                                    setShowSuggestions(false);
                                  }}
                                  className="w-full px-4 py-2 text-left text-red-400 hover:bg-white/10 transition-colors text-sm"
                                >
                                  See all results for "{searchQuery}"
                                </button>
                              </div>
                            )}
                          </div>
                        ) : searchQuery.trim() && !isLoadingSuggestions ? (
                          <div className="p-4 text-center text-white/60">
                            No results found for "{searchQuery}"
                          </div>
                        ) : null}
                      </motion.div>
                    )}
                  </AnimatePresence>
                </div>
              ) : (
                <button
                  aria-label="Search"
                  onClick={() => setIsSearchOpen(true)}
                  className="text-white/80 hover:text-white transition-colors flex items-center justify-center"
                >
                  <Search className="w-5 h-5" />
                </button>
              )}
            </div>

            <NavigationLink href="/live" title="Live TV" aria-label="Live TV"
              aria-current={pathname === "/live" ? "page" : undefined}
              className={`tv-focus -mx-1 flex h-9 w-8 items-center justify-center rounded-full transition-colors hover:bg-white/10 hover:text-white ${pathname === "/live" ? "text-rose-400" : "text-white/80"}`}>
              <Radio className="h-[21px] w-[21px]" />
            </NavigationLink>

            <NavigationLink
              href="/now-playing" title="Now Playing" aria-label="Now Playing"
              className="text-white/80 hover:text-white transition-colors flex items-center justify-center"
            >
              <Tv className="w-5 h-5" />
            </NavigationLink>

            {/* Notifications */}
            <div className="relative" ref={notificationRef}>
              <button
                onClick={() => setIsNotificationOpen(!isNotificationOpen)}
                aria-label="Notifications"
                className="text-white/80 hover:text-white transition-colors relative flex items-center justify-center"
              >
                <Bell className="w-5 h-5" />
                {notificationCount > 0 && (
                  <span className="absolute -top-1 -right-1 w-3 h-3 bg-red-600 rounded-full border-2 border-black" />
                )}
              </button>
              <NotificationDropdown
                isOpen={isNotificationOpen}
                onClose={() => setIsNotificationOpen(false)}
                notifications={notifications}
                onNotificationClick={(movieId) => {
                  console.log("Navigate to movie:", movieId);
                }}
              />
            </div>


            {/* Hamburger Sidebar Trigger */}
            <button
              onClick={() => setIsSidebarOpen(true)}
              className="flex items-center gap-2 text-white/80 hover:text-white transition-all duration-300 hover:rotate-90 group p-1"
            >
              <Menu className="w-6 h-6 md:w-7 md:h-7" />
            </button>
          </div>
        </div>

        {/* Premium Global Sidebar Menu */}
        <AnimatePresence>
          {isSidebarOpen && (
            <>
              {/* Backdrop */}
              <motion.div
                initial={{ opacity: 0 }}
                animate={{ opacity: 1 }}
                exit={{ opacity: 0 }}
                transition={{ duration: 0.3 }}
                className="fixed inset-0 bg-black/70 backdrop-blur-sm z-[50]"
                onClick={() => setIsSidebarOpen(false)}
              />

              {/* Sidebar panel: floating glass sheet from the right edge */}
              <motion.div
                initial={{ x: "105%" }}
                animate={{ x: 0 }}
                exit={{ x: "105%" }}
                transition={{ type: "spring", stiffness: 380, damping: 38 }}
                className="fixed bottom-3 right-3 top-3 z-[60] flex w-[300px] max-w-[calc(100vw-24px)] flex-col overflow-hidden rounded-[28px] bg-[#141414]/85 shadow-[0_30px_80px_rgba(0,0,0,0.6)] ring-1 ring-white/10 backdrop-blur-2xl"
              >
                {/* Header */}
                <div className="flex items-center justify-between px-5 pb-3 pt-5">
                  <BrandLogo size="md" />
                  <button
                    onClick={() => setIsSidebarOpen(false)}
                    aria-label="Close menu"
                    className="flex h-9 w-9 items-center justify-center rounded-full bg-white/[0.08] text-white/70 transition hover:bg-white/[0.16] hover:text-white"
                  >
                    <X className="h-[18px] w-[18px]" />
                  </button>
                </div>

                {/* Scrollable content */}
                <div className="flex-1 overflow-y-auto px-3 pb-4 [-ms-overflow-style:none] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
                  <p className="px-3 pb-1.5 pt-3 text-[11px] font-semibold uppercase tracking-[0.12em] text-white/35">Browse</p>
                  <div className="flex flex-col gap-0.5">
                    {[...navItems, ...dynamicPages.filter(p => p.slug !== "live").map(p => ({ name: p.title, href: `/${p.slug}` }))].map((item) => {
                      const isActive = pathname === item.href;
                      return (
                        <NavigationLink
                          key={item.name}
                          href={item.href}
                          target={item.href === "/now-playing" ? "_blank" : ""}
                          className={`flex w-full items-center rounded-2xl px-3.5 py-2.5 text-[15px] transition-colors ${isActive
                            ? "bg-white text-black font-semibold"
                            : "text-white/75 hover:bg-white/[0.08] hover:text-white"
                            }`}
                          onClick={() => setIsSidebarOpen(false)}
                        >
                          {item.name}
                        </NavigationLink>
                      );
                    })}
                    {isInitialLoad && dynamicPages.length === 0 && (
                      <div className="px-3.5 py-2.5">
                        <div className="h-4 w-2/3 animate-pulse rounded-full bg-white/10" />
                      </div>
                    )}
                  </div>

                  <p className="px-3 pb-1.5 pt-5 text-[11px] font-semibold uppercase tracking-[0.12em] text-white/35">Library & More</p>
                  <div className="flex flex-col gap-0.5">
                    {[
                      { name: 'My List', icon: List, href: '/my-list' },
                      { name: 'Library', icon: Compass, href: '/browse' },
                      { name: 'Trailers', icon: Film, href: '/trailers' },
                      { name: 'Providers', icon: Tv, href: '/providers' },
                      { name: 'Community', icon: Users, href: '/community' },
                      { name: 'Music', icon: Music, href: '/music' },
                      { name: 'Settings', icon: Settings, href: '/settings' },
                      { name: 'About', icon: Info, href: '/about' }
                    ].map((item) => {
                      const isActive = pathname === item.href || pathname?.startsWith(item.href + "/");
                      return (
                        <a
                          key={item.name}
                          href={item.href}
                          onClick={() => setIsSidebarOpen(false)}
                          className={`flex w-full items-center gap-3 rounded-2xl px-3.5 py-2.5 text-[15px] transition-colors ${isActive
                            ? "bg-white text-black font-semibold"
                            : "text-white/75 hover:bg-white/[0.08] hover:text-white"
                            }`}
                        >
                          <item.icon className="h-[18px] w-[18px] opacity-80" />
                          {item.name}
                        </a>
                      );
                    })}
                  </div>
                </div>

                {/* Footer */}
                <a href="/about" className="border-t border-white/[0.07] px-5 py-4 text-center text-[12px] text-white/35 transition-colors hover:text-white/60">
                  HomeFlix · developed by <span className="font-semibold text-white/60">Ferdous Azad</span>
                </a>
              </motion.div>
            </>
          )}
        </AnimatePresence>
      </div>
    </nav>
  );
};

export default Navbar;
