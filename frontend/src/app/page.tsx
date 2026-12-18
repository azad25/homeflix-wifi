"use client";

import StreamHover from "@/components/isp/StreamHover";
import { homeBackdrop, homeHref, type HomeItem } from "@/lib/homeFeed";
import BackendWidgetRenderer from "@/components/widgets/BackendWidgetRenderer";
import ISPShelf from "@/components/isp/ISPShelf";
import React, { useState, useCallback, useEffect } from "react";
import { usePageTitle } from '@/hooks/usePageTitle';
import { useNavigate } from '@/hooks/useNavigate';
import Navbar from "@/components/Navbar";
import VideoPlayer from '@/components/VideoPlayer';
import { Media } from '@/types/media';
import HomeflixHero from '@/components/LocalMoviesHeroSlider';
import ErrorBoundary from "@/components/ErrorBoundary";
import HomeRows from "@/components/home/HomeRows";
import TMDBShelf from "@/components/tv/TMDBShelf";
import ContinueWatchingShelf from "@/components/tv/ContinueWatchingShelf";

// Memoized components for better performance
const MemoizedHomeflixHero = React.memo(HomeflixHero);

import { getApiUrl } from "@/lib/api";

// Hovering a Home card plays its trailer or a preview, as on the other rows.
const withPreview = (it: HomeItem, card: React.ReactNode) => (
  <StreamHover href={homeHref(it)} title={it.title} series={it.type === "series"} image={homeBackdrop(it)}
    mediaId={it.id} trailer={it.tmdb_trailer_url} match={it.trailer_match}>{card}</StreamHover>
);

export default function Home() {
  usePageTitle('Home');
  const navigate = useNavigate();
  const [selectedMedia, setSelectedMedia] = useState<Media | null>(null);
  const [isPlayerOpen, setIsPlayerOpen] = useState(false);
  const [startAt, setStartAt] = useState(0);

  // Check if there's a custom home page and redirect
  useEffect(() => {
    const checkHomePage = async () => {
      // Only run this check once when the component mounts
      // and only if we're actually on the root path
      if (window.location.pathname !== '/') {
        return;
      }

      try {
        const apiUrl = getApiUrl();
        const response = await fetch(`${apiUrl}/api/pages/home`);
        if (response.ok) {
          const data = await response.json();
          
          // Handle two response formats:
          // 1. When no home page: {"home_page": null}
          // 2. When home page exists: {page object with slug, title, etc.}
          
          let customPage = null;
          if (data.home_page === null) {
            // No custom home page set, stay on default home
            return;
          } else if (data.slug) {
            // Direct page object response
            customPage = data;
          }
          
          // Only redirect if we have a valid custom page with a slug
          if (customPage && customPage.slug && customPage.slug !== 'home' && customPage.slug !== '') {
            // Use replace instead of push to avoid adding to history
            navigate.replace(`/${customPage.slug}`);
          }
        }
      } catch (error) {
        console.error('Failed to fetch home page:', error);
        // On error, stay on default home page
      }
    };
    
    // Only run once on mount
    checkHomePage();
  }, []); // Empty dependency array means this only runs once

  // Memoized event handlers
  const handlePlay = useCallback((media: Media) => {
    if (media.type === 'series' && (media as any).episodes && (media as any).episodes.length > 0) {
      const firstEpisode = (media as any).episodes[0];
      setSelectedMedia({
        id: firstEpisode.id,
        title: firstEpisode.title,
        thumbnail_path: firstEpisode.thumbnail_path,
        description: firstEpisode.description,
        type: 'episode',
        series_id: media.series_id || media.id
      } as Media);
    } else {
      setSelectedMedia(media);
    }
    setStartAt(0);
    setIsPlayerOpen(true);
  }, []);

  // Continue Watching: resume where any device left off.
  const handleResume = useCallback((media: Media, at: number) => {
    setSelectedMedia(media);
    setStartAt(at);
    setIsPlayerOpen(true);
  }, []);

  const handleInfo = useCallback((media: Media) => {
    // Home feed slides carry the page that opens them (ISP titles too).
    const href = (media as Media & { href?: string }).href;
    if (href) {
      navigate.push(href);
      return;
    }
    if (media.type === 'episode' || media.type === 'tv' || media.type === 'series') {
      const seriesId = media.series_id || media.id;
      navigate.push(`/tv-series/${seriesId}`);
    } else {
      navigate.push(`/movie/${media.id}`);
    }
  }, [navigate]);

  const handleClosePlayer = useCallback(() => {
    setIsPlayerOpen(false);
  }, []);

  const handlePlayNext = useCallback((nextMedia: Media) => {
    setStartAt(0);
    setSelectedMedia(nextMedia);
  }, []);

  return (
    <div className="discovery-page min-h-screen bg-black">
      <Navbar />

      {/* HomeflixHero Section - Enhanced hero with preview clips and YouTube trailers.
          The hero is the only trailer on Home that plays with sound. */}
      <div data-hfx-hero="">
        <MemoizedHomeflixHero onPlay={handlePlay} onInfo={handleInfo} maxMovies={10} paused={isPlayerOpen} />
      </div>

      {/* Everything below the hero is a trailer zone (see lib/youtube.ts):
          its trailers always play muted, only while on screen, and start when
          you scroll to them. Only the hero has sound. */}
      {/* The rows start over the hero's faded bottom, so the two blend. */}
      <div data-hfx-trailer="" className="relative z-10 -mt-[14vh] pb-20 md:-mt-[18vh]">
        {/* One Continue Watching list shared by every device, updated live */}
        <ErrorBoundary>
          <ContinueWatchingShelf onPlay={handleResume} className="relative z-10 mb-9 md:mb-12" />
        </ErrorBoundary>

        {/* Rows from one score per title (new, recently added, your taste,
            trending). Each row holds only what its name says. */}
        <div className="relative z-10 space-y-9 md:space-y-12">
          <ErrorBoundary>
            <HomeRows only={["recommended", "new-releases", "recently-added", "series"]} hover={withPreview} />
          </ErrorBoundary>
          <ISPShelf title="New episodes" surface="episodes" kind="tv"/>
          <ErrorBoundary><BackendWidgetRenderer cinema="mixed" page="home"/></ErrorBoundary>
          <ErrorBoundary>
            <HomeRows only={["top-rated"]} hover={withPreview} />
          </ErrorBoundary>
        </div>
        {/* What everyone's watching (TMDB); hover plays the trailer */}
        <div className="relative z-10 space-y-10 pt-10 md:space-y-12">
          <TMDBShelf name="trending" subtitle="Movies and shows everyone's watching" />
          <TMDBShelf name="now-playing" />
        </div>
      </div>

      {/* Video Player Modal */}
      {selectedMedia && (
        <VideoPlayer
          media={selectedMedia}
          isOpen={isPlayerOpen}
          onClose={handleClosePlayer}
          startTime={startAt}
          onPlayNext={handlePlayNext}
        />
      )}
    </div>
  );
}