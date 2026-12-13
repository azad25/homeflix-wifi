"use client";

import React, { useState, useEffect, useRef, useCallback } from "react";
import HeroThumbStrip from '@/components/tv/HeroThumbStrip';
import { Splide, SplideSlide } from "@splidejs/react-splide";
import "@splidejs/react-splide/css";
import { motion, AnimatePresence } from "framer-motion";
import { Play, Volume2, VolumeX, Info, Plus, Check } from "lucide-react";
import { getApiUrl } from "@/lib/api";
import { heroMovies } from "@/lib/ispHero";
import { activity, type ISPTitle } from "@/lib/ispLibrary";
import { Media } from "@/types/media";
import { addToWishlist, removeFromWishlist, isInWishlist, getWishlist } from '@/lib/wishlist';
import QualityTags from '@/components/QualityTags';
import { useMyList } from '@/hooks/useMyList';
import MyListTooltip from '@/components/ui/MyListTooltip';
import { loadYouTubeAPI } from '@/lib/youtube';

// Genre-based text styling utility
const getGenreTextStyle = (genres: string[] = []) => {
    const primaryGenre = genres[0]?.toLowerCase() || '';

    // Font family based on genre
    let fontFamily = 'font-sans'; // default
    if (primaryGenre.includes('horror') || primaryGenre.includes('thriller')) {
        fontFamily = 'font-mono'; // monospace for tension
    } else if (primaryGenre.includes('romance') || primaryGenre.includes('drama')) {
        fontFamily = 'font-serif'; // serif for elegance
    } else if (primaryGenre.includes('sci') || primaryGenre.includes('science')) {
        fontFamily = 'font-mono'; // monospace for tech feel
    } else if (primaryGenre.includes('comedy')) {
        fontFamily = 'font-sans'; // clean sans for readability
    }

    // Text size and styling
    const textSize = 'text-sm md:text-base'; // Reduced from lg
    const maxWidth = 'max-w-lg'; // Reduced from xl to lg
    const lineHeight = 'leading-relaxed';

    return {
        fontFamily,
        textSize,
        maxWidth,
        lineHeight,
        className: `${fontFamily} ${textSize} ${maxWidth} ${lineHeight}`
    };
};

// Declare global YouTube types
declare global {
    interface Window {
        YT: any;
        onYouTubeIframeAPIReady: () => void;
    }
}

interface LocalMoviesHeroSliderProps {
    latest: ISPTitle[];
    onPlay: (media: Media) => void;
    onInfo: (media: Media) => void;
    maxMovies?: number;
    /** Pause the trailer (e.g. while the full-screen player is open over the hero). */
    paused?: boolean;
}

const LocalMoviesHeroSlider: React.FC<LocalMoviesHeroSliderProps> = ({
    latest,
    onPlay,
    onInfo,
    maxMovies = 10,
    paused = false,
}) => {
    const [local, setMovies] = useState<Media[]>([]);
    const movies = React.useMemo(() => heroMovies(local, latest, maxMovies), [local, latest, maxMovies]);
    const [loading, setLoading] = useState(true);
    const [activeSlideIndex, setActiveSlideIndex] = useState(0);
    const [isMuted, setIsMuted] = useState(false);
    const [ytReady, setYtReady] = useState(false);
    const [videoReady, setVideoReady] = useState(false); // Track when video is actually playing
    const mainSliderRef = useRef<Splide>(null);
    const playerRef = useRef<any>(null);
    // Read at player creation without making mute toggles rebuild the player
    // (that restarted the trailer and briefly ran two players).
    const mutedRef = useRef(false);
    const pausedRef = useRef(paused);
    const soundUnlockedAtRef = useRef(0);
    const endCheckRef = useRef<ReturnType<typeof setInterval> | null>(null);
    const destroyPlayer = useCallback(() => {
        if (endCheckRef.current) clearInterval(endCheckRef.current);
        endCheckRef.current = null;
        if (playerRef.current) {
            try {
                playerRef.current.destroy();
            } catch {
                /* already gone */
            }
            playerRef.current = null;
        }
    }, []);
    useEffect(() => destroyPlayer, [destroyPlayer]); // stop the trailer when leaving the page
    const apiUrl = getApiUrl();

    // Use the new backend-connected My List hook
    const { myList, collections, isInMyList, toggleMyList: toggleMyListHook, addToCollection, fetchCollections } = useMyList();

    // Load YouTube IFrame API
    useEffect(() => {
        // Shared loader: one script, one promise, and it chains
        // window.onYouTubeIframeAPIReady instead of overwriting it (several
        // components used to clobber each other's ready callback).
        let cancelled = false;
        loadYouTubeAPI().then(() => { if (!cancelled) setYtReady(true); }).catch(() => { /* offline */ });
        return () => { cancelled = true; };
    }, []);

    // Extract YouTube video key from URL
    const extractYouTubeKey = (url: string): string | null => {
        if (!url) return null;
        const patterns = [
            /(?:youtube\.com\/watch\?v=|youtu\.be\/|youtube\.com\/embed\/)([^&?\s]+)/,
            /^([a-zA-Z0-9_-]{11})$/
        ];
        for (const pattern of patterns) {
            const match = url.match(pattern);
            if (match) return match[1];
        }
        return null;
    };

    // Fetch local movies with trailers
    useEffect(() => {
        fetchLocalMoviesWithTrailers();
    }, []);

    const fetchLocalMoviesWithTrailers = async () => {
        try {
            // Fetch all local movies
            const response = await fetch(`${apiUrl}/api/media/movies`);
            if (response.ok) {
                const data: Media[] = await response.json();

                // Filter movies that have TMDB trailers (YouTube URLs)
                const moviesWithTrailers = data.filter((movie) => {
                    const hasYouTubeTrailer = movie.tmdb_trailer_url &&
                        extractYouTubeKey(movie.tmdb_trailer_url);
                    const hasLocalTrailer = movie.trailer_path;
                    const isHD = movie.quality && (
                        movie.quality.toLowerCase().includes('hd') ||
                        movie.quality.toLowerCase().includes('4k') ||
                        movie.quality.toLowerCase().includes('1080p') ||
                        movie.quality.toLowerCase().includes('2160p')
                    );
                    return (hasYouTubeTrailer || hasLocalTrailer) && (isHD || !movie.quality);
                });

                // Sort by most recent and take top movies
                const sortedMovies = moviesWithTrailers
                    .sort((a, b) => (b.id || 0) - (a.id || 0))
                    .slice(0, maxMovies);

                setMovies(sortedMovies);
                console.log(`✅ Loaded ${sortedMovies.length} local movies with trailers`);
            }
        } catch (error) {
            console.error("Error fetching local movies:", error);
        } finally {
            setLoading(false);
        }
    };

    // Wrapper function to handle the movie parameter
    const toggleMyList = useCallback((movie: Media) => {
        toggleMyListHook(movie.id);
    }, [toggleMyListHook]);

    const getBackdropUrl = (movie: Media): string => {
        if (movie.tmdb_backdrop_url) return movie.tmdb_backdrop_url;
        if (movie.banner_path) return `${apiUrl}${movie.banner_path}`;
        if (movie.thumbnail_path) return `${apiUrl}${movie.thumbnail_path}`;
        if (movie.poster_path) return `${apiUrl}${movie.poster_path}`;
        return "";
    };

    const getPosterUrl = (movie: Media): string => {
        // Use the poster API endpoint for local movies
        if (movie.poster_path) return `${apiUrl}/api/posters/${movie.id}`;
        if (movie.tmdb_poster_url) return movie.tmdb_poster_url;
        if (movie.thumbnail_path) return `${apiUrl}${movie.thumbnail_path}`;
        return "";
    };

    const getGenreNames = (movie: Media): string => {
        if (movie.genres && movie.genres.length > 0) {
            return movie.genres.map(g => g.name).slice(0, 3).join(" • ");
        }
        if (movie.genre_names && movie.genre_names.length > 0) {
            return movie.genre_names.slice(0, 3).join(" • ");
        }
        return "";
    };

    // Handle going to next slide
    const goToNextSlide = useCallback(() => {
        if (mainSliderRef.current?.splide) {
            const splide = mainSliderRef.current.splide;
            const currentIndex = splide.index;
            const lastIndex = splide.length - 1;

            if (currentIndex >= lastIndex) {
                splide.go(0);
            } else {
                splide.go('>');
            }
        }
    }, []);

    const currentMovie = movies[activeSlideIndex];
    // Initialize YouTube player when slide changes
    useEffect(() => {
        if (!ytReady || !currentMovie || loading) return;
        const videoKey = currentMovie?.tmdb_trailer_url
            ? extractYouTubeKey(currentMovie.tmdb_trailer_url)
            : null;

        if (!videoKey) return;

        // Destroy previous player (and its end-of-trailer timer)
        destroyPlayer();

        const timer = setTimeout(() => {
            const containerId = `yt-player-local-${currentMovie.id}`;
            const container = document.getElementById(containerId);
            if (!container) return;

            playerRef.current = new window.YT.Player(containerId, {
                videoId: videoKey,
                playerVars: {
                    autoplay: 1,
                    mute: mutedRef.current ? 1 : 0,
                    controls: 0,
                    showinfo: 0,
                    rel: 0,
                    iv_load_policy: 3, // Hide annotations
                    modestbranding: 1,
                    playsinline: 1,
                    disablekb: 1, // Disable keyboard controls
                    fs: 0, // Disable fullscreen button
                    cc_load_policy: 0, // Don't load captions
                    cc_lang_pref: '', // No caption language preference
                    enablejsapi: 1, // Enable JS API
                    start: 10, // Start 10 seconds in to skip intro
                    origin: window.location.origin,
                },
                events: {
                    onStateChange: (event: any) => {
                        // 1 = playing, 0 = ended, 2 = paused
                        if (event.data === 1) {
                            setVideoReady(true); // Video is now actually playing
                        } else if (event.data === 0) {
                            setVideoReady(false);
                            goToNextSlide();
                        } else if (event.data === 2) {
                            setVideoReady(false);
                        }
                    },
                    onError: () => { if (!pausedRef.current) goToNextSlide(); },
                    onReady: (event: any) => {
                        const iframe = event.target.getIframe();
                        if (iframe) {
                            iframe.referrerPolicy = "strict-origin-when-cross-origin";
                        }
                        if (!mutedRef.current) {
                            event.target.unMute();
                        }
                        event.target.seekTo(10, true); // Explicitly seek to 10s with allowSeekAhead
                        // Never start behind the full-screen player
                        if (pausedRef.current) event.target.pauseVideo();
                        else event.target.playVideo();

                        // Set up interval to end video 3 seconds early
                        if (endCheckRef.current) clearInterval(endCheckRef.current);
                        const checkEndTime = setInterval(() => {
                            try {
                                const player = event.target;
                                const duration = player.getDuration();
                                const currentTime = player.getCurrentTime();

                                // End 10 seconds before actual end
                                if (duration > 0 && currentTime >= duration - 15) {
                                    clearInterval(checkEndTime);
                                    goToNextSlide();
                                }
                            } catch (e) {
                                // Player might be destroyed
                                clearInterval(checkEndTime);
                            }
                        }, 500);

                        endCheckRef.current = checkEndTime;
                    },
                },
            });
        }, 100);

        return () => {
            clearTimeout(timer);
        };
    }, [ytReady, loading, currentMovie, goToNextSlide, destroyPlayer]);

    // The hero sits under the full-screen player: pause its trailer while a
    // title plays, otherwise both soundtracks run at once (one hidden).
    useEffect(() => {
        pausedRef.current = paused;
        const p = playerRef.current;
        if (!p) return;
        try {
            if (paused) p.pauseVideo?.();
            else p.playVideo?.();
        } catch {
            /* player not ready yet; onReady reads pausedRef */
        }
    }, [paused]);

    // Browsers start a trailer muted until the page gets its first click or
    // key press, so the hero often came up silent. The first click or key
    // press on the page turns its sound on (unless the user muted the hero,
    // the full-screen player is open or the hero is scrolled away).
    useEffect(() => {
        const unlock = () => {
            const p = playerRef.current;
            if (!p || mutedRef.current || pausedRef.current) return;
            try {
                if (!p.isMuted?.()) return;
                const rect = p.getIframe?.()?.getBoundingClientRect?.();
                if (!rect || rect.bottom < window.innerHeight * 0.5) return;
                soundUnlockedAtRef.current = Date.now();
                p.unMute();
                if (p.getPlayerState?.() !== 1) p.playVideo?.();
            } catch {
                /* player not ready or gone */
            }
        };
        const opts: AddEventListenerOptions = { capture: true, passive: true };
        window.addEventListener('pointerdown', unlock, opts);
        window.addEventListener('keydown', unlock, opts);
        return () => {
            window.removeEventListener('pointerdown', unlock, opts);
            window.removeEventListener('keydown', unlock, opts);
        };
    }, []);

    // Handle mute toggle
    useEffect(() => {
        mutedRef.current = isMuted;
        if (playerRef.current && playerRef.current.isMuted) {
            try {
                if (isMuted) {
                    playerRef.current.mute();
                } else {
                    playerRef.current.unMute();
                }
            } catch (e) {
                // Player might not be ready
            }
        }
    }, [isMuted]);


    const handleSlideChange = (splide: any) => {
        setActiveSlideIndex(splide.index);
        setVideoReady(false); // Reset video ready state to show backdrop while loading
    };

    const toggleMute = (e: React.MouseEvent) => {
        e.stopPropagation();
        // This click just turned on the sound the browser had held back (the
        // button already showed sound on): keep it on.
        if (!isMuted && Date.now() - soundUnlockedAtRef.current < 1000) return;
        setIsMuted(!isMuted);
    };

    if (loading) {
        return (
            <div className="relative h-[72vh] min-h-[480px] w-full animate-pulse bg-gradient-to-b from-zinc-900 to-black md:h-[86vh]">
                <div className="tv-gutter absolute bottom-20 left-0 w-full max-w-2xl space-y-4">
                    <div className="h-14 w-3/4 rounded-xl bg-white/10" />
                    <div className="h-4 w-1/3 rounded bg-white/10" />
                    <div className="h-4 w-full rounded bg-white/[0.07]" />
                    <div className="flex gap-3 pt-2"><div className="h-11 w-32 rounded-xl bg-white/15" /><div className="h-11 w-11 rounded-full bg-white/10" /></div>
                </div>
            </div>
        );
    }

    if (movies.length === 0) {
        return null;
    }

    return (
        <div className="h-screen relative overflow-hidden">
            <Splide

                ref={mainSliderRef}
                options={{
                    type: "fade",
                    rewind: true,
                    pagination: false,
                    arrows: false,
                    height: "100vh",
                    direction: "ltr",
                    cover: true,
                    autoplay: false,
                    interval: 0,
                    drag: false,
                }}
                onMoved={handleSlideChange}
                className="h-full"
            >
                {movies.map((movie, index) => {
                    const videoKey = movie.tmdb_trailer_url
                        ? extractYouTubeKey(movie.tmdb_trailer_url)
                        : null;

                    return (
                        <SplideSlide key={movie.id} className="relative h-full w-full">
                            {/* Background Image */}
                            <div className="absolute inset-0 z-0">
                                <img
                                    src={getBackdropUrl(movie)}
                                    alt={movie.title}
                                    className="w-full h-full object-cover opacity-50"
                                />
                                <div className="absolute inset-0 bg-gradient-to-t from-black via-black/50 to-transparent" />
                                <div className="absolute inset-0 bg-gradient-to-r from-black via-black/30 to-transparent" />
                            </div>

                            {/* YouTube Player */}
                            <AnimatePresence mode="wait">
                                {videoKey && index === activeSlideIndex && (
                                    <motion.div
                                        key={`video-${movie.id}`}
                                        initial={{ opacity: 0 }}
                                        animate={{ opacity: videoReady ? 1 : 0 }}
                                        exit={{ opacity: 0 }}
                                        transition={{ duration: 0.5 }}
                                        className="absolute inset-0 z-10 flex items-center justify-center overflow-hidden pointer-events-none"
                                        style={{
                                            // Scale up to hide YouTube end screen annotations at edges
                                            clipPath: 'inset(0)',
                                        }}
                                    >
                                        <div className="relative w-full h-full overflow-hidden">
                                            <div
                                                id={`yt-player-local-${movie.id}`}
                                                className="absolute top-1/2 left-1/2 transform -translate-x-1/2 -translate-y-1/2"
                                                style={{
                                                    width: '120vw', // Scale up to crop edges
                                                    height: '120vh',
                                                    minWidth: '200vh',
                                                    minHeight: '70vw',
                                                    pointerEvents: 'none'
                                                }}
                                            />
                                        </div>
                                    </motion.div>
                                )}
                            </AnimatePresence>

                            {/* Content Overlay */}
                            <div className="absolute bottom-64 left-0 right-0 z-20 px-4 md:px-16 pointer-events-none">
                                <motion.div
                                    initial={{ opacity: 0, y: 20 }}
                                    animate={{ opacity: 1, y: 0 }}
                                    transition={{ delay: 0.3 }}
                                    className="max-w-2xl"
                                >
                                    {/* Movie Title - Logo or Text */}
                                    {movie.logo_path ? (
                                        <img
                                            src={movie.isp ? movie.logo_path : `${apiUrl}/api/${movie.logo_path}`}
                                            alt={movie.title}
                                            className="max-h-24 md:max-h-32 w-auto mb-2 drop-shadow-2xl"
                                            onError={(e) => {
                                                e.currentTarget.style.display = 'none';
                                                const fallback = e.currentTarget.nextElementSibling as HTMLElement;
                                                if (fallback) fallback.style.display = 'block';
                                            }}
                                        />
                                    ) : null}
                                    <h1
                                        className="text-2xl md:text-4xl font-bold mb-1 text-shadow-lg"
                                        style={{ display: movie.logo_path ? 'none' : 'block' }}
                                    >
                                        {movie.title}
                                    </h1>

                                    {/* Genre Tags */}
                                    {movie.genres && movie.genres.length > 0 && (
                                        <div className="flex flex-wrap gap-1 mb-3">
                                            {movie.genres.slice(0, 4).map((genre) => (
                                                <span
                                                    key={genre.id}
                                                    className="text-white/90 text-xs font-medium bg-black/40 backdrop-blur-sm px-2 py-1 rounded-full border border-white/30"
                                                >
                                                    {genre.name}
                                                </span>
                                            ))}
                                        </div>
                                    )}

                                    <div className="flex items-center gap-3 text-sm text-gray-300 mb-3">
                                        {movie.year && movie.year > 0 && <span>{movie.year}</span>}
                                        {movie.rating && movie.rating > 0 && (
                                            <span className="flex items-center gap-1">
                                                <span className="text-yellow-400">★</span>
                                                {movie.rating.toFixed(1)}
                                            </span>
                                        )}
                                        {/* Quality Tags - Netflix-style tags */}
                                        {movie.quality_tags && movie.quality_tags.length > 0 ? (
                                            <QualityTags
                                                tags={movie.quality_tags}
                                                size="sm"
                                                variant="compact"
                                                className="flex-wrap"
                                            />
                                        ) : movie.quality && (
                                            <span className="px-2 py-0.5 border border-gray-400 rounded text-xs font-bold">
                                                {movie.quality.toLowerCase().includes('4k') || movie.quality.toLowerCase().includes('2160p') ? '4K' : 
                                                 movie.quality.toLowerCase().includes('1080') || movie.quality.toLowerCase().includes('hd') ? 'HD' :
                                                 movie.quality.toLowerCase().includes('720') ? '720p' : movie.quality}
                                            </span>
                                        )}
                                    </div>

                                    <p className={`text-gray-200 mb-4 line-clamp-2 text-shadow-md ${getGenreTextStyle(movie.genres?.map(g => g.name) || movie.genre_names || []).className}`}>
                                        {movie.description || movie.short_desc || movie.long_desc}
                                    </p>

                                    <div className="flex items-center gap-3 pointer-events-auto">
                                        <button
                                            onClick={() => onInfo(movie)}
                                            className="tv-btn tv-btn-primary"
                                        >
                                            <Play className="w-[18px] h-[18px] fill-current" />
                                            Play
                                        </button>
                                        {/* <button
                                            onClick={() => onInfo(movie)}
                                            className="flex items-center gap-2 bg-gray-500/70 text-white px-6 py-3 rounded-md font-bold hover:bg-gray-500/90 transition-colors"
                                        >
                                            <Info className="w-5 h-5" />
                                            More Info
                                        </button> */}
                                        {movie.isp ? <ISPListButton item={movie.isp}/> : <MyListTooltip
                                            media={{
                                                ...movie,
                                                id: movie.tmdb_id ? parseInt(`9${movie.tmdb_id}`) : movie.id
                                            }}
                                            isInMyList={isInMyList(movie.tmdb_id ? parseInt(`9${movie.tmdb_id}`) : movie.id)}
                                            collections={collections}
                                            onToggleMyList={() => toggleMyList(movie)}
                                            onAddToCollection={(collectionId) => addToCollection(collectionId, movie.tmdb_id ? parseInt(`9${movie.tmdb_id}`) : movie.id)}
                                            onCollectionCreated={fetchCollections}
                                            onDataRefresh={fetchCollections}
                                        >
                                            <button className="tv-btn tv-btn-secondary tv-btn-icon" aria-label="My List">
                                                {isInMyList(movie.tmdb_id ? parseInt(`9${movie.tmdb_id}`) : movie.id) ? (
                                                    <Check className="w-5 h-5" />
                                                ) : (
                                                    <Plus className="w-5 h-5" />
                                                )}
                                            </button>
                                        </MyListTooltip>}
                                        <button
                                            onClick={toggleMute}
                                            aria-label={isMuted ? 'Unmute' : 'Mute'}
                                            className="tv-btn tv-btn-secondary tv-btn-icon"
                                        >
                                            {isMuted ? <VolumeX className="w-5 h-5" /> : <Volume2 className="w-5 h-5" />}
                                        </button>
                                    </div>
                                </motion.div>
                            </div>
                        </SplideSlide>
                    );
                })}
            </Splide>

            {/* Poster strip: where you are + jump to a title */}
            <HeroThumbStrip
                items={movies.map((m) => ({ id: m.id, title: m.title }))}
                active={activeSlideIndex}
                poster={(i) => getPosterUrl(movies[i])}
                onSelect={(i) => mainSliderRef.current?.splide?.go(i)}
            />
        </div>
    );
};

export default LocalMoviesHeroSlider;

// Keep external saves in the isolated ISP catalog.
function ISPListButton({item}: {item: ISPTitle}) {
    const [saved, setSaved] = useState(item.saved);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState(false);
    async function toggle() {
        setBusy(true);
        setError(false);
        try {
            await activity(item, {saved: !saved});
            setSaved(!saved);
        } catch {
            setError(true);
        } finally {
            setBusy(false);
        }
    }
    return <>
        <button className="tv-btn tv-btn-secondary tv-btn-icon" aria-label="My List" aria-pressed={saved} disabled={busy} onClick={toggle}>
            {saved ? <Check className="w-5 h-5"/> : <Plus className="w-5 h-5"/>}
        </button>
        {error && <span role="alert">Could not update My List.</span>}
    </>;
}
