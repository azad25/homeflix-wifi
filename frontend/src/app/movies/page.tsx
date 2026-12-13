"use client";

import LibraryMix from "@/components/widgets/LibraryMix";
import ISPShelf from "@/components/isp/ISPShelf";
import MoviesHero from "@/components/tv/MoviesHero";
import type { ISPTitle } from "@/lib/ispLibrary";
import React, { useState, useCallback } from "react";
import { usePageTitle } from '@/hooks/usePageTitle';
import Navbar from "@/components/Navbar";
import { Media } from '../../types/media';
import VideoPlayer from "@/components/VideoPlayer";
import { WidgetManagementButton } from '@/components/widgets';
import BackendWidgetRenderer from '@/components/widgets/BackendWidgetRenderer';
import ErrorBoundary from "@/components/ErrorBoundary";
import TMDBShelf from "@/components/tv/TMDBShelf";

export default function MoviesPage() {
  usePageTitle('Movies');
  const [latest, setLatest] = useState<ISPTitle[]>([]);
  const [selectedMedia, setSelectedMedia] = useState<Media | null>(null);
  const [isPlayerOpen, setIsPlayerOpen] = useState(false);

  // Memoized event handlers
  const handlePlay = useCallback((media: Media, startTime?: number) => {
    setSelectedMedia(media);
    setIsPlayerOpen(true);
  }, []);

  const handleClosePlayer = useCallback(() => {
    setIsPlayerOpen(false);
  }, []);

  const handlePlayNext = useCallback((nextMedia: Media) => {
    setSelectedMedia(nextMedia);
  }, []);

  return (
    <div className="discovery-page min-h-screen bg-black text-white">
      <Navbar />

      <ErrorBoundary>
        <MoviesHero latest={latest} onPlay={handlePlay} paused={isPlayerOpen}/>
      </ErrorBoundary>

      {/* Movies beyond the library (hover plays the trailer) */}
      <div className="relative z-10 space-y-10 pt-6 md:space-y-12">
        <LibraryMix title="New in movies" kind="movie" style="spotlight" onLatest={setLatest}/>
        <LibraryMix title="Top 10 movies" kind="movie" style="ranked" limit={10}/>
        <ISPShelf title="English-language movies" kind="movie" language="en" surface="latest"/>
        <TMDBShelf name="trending-movies" subtitle="This week on TMDB" />
        <TMDBShelf name="now-playing" />
      </div>

      {/* Widget System Integration */}
      <ErrorBoundary>
        <BackendWidgetRenderer cinema="movie"
          page="movies" 
          className="py-8 mt-4"
        />
      </ErrorBoundary>

      <div className="relative z-10 space-y-10 pb-20 md:space-y-12">
        <TMDBShelf name="popular-movies" />
        <TMDBShelf name="top-rated-movies" />
        <TMDBShelf name="upcoming" subtitle="Add one and HomeFlix downloads it on release day" />
      </div>

      {/* Video Player Modal */}
      {selectedMedia && (
        <VideoPlayer
          media={selectedMedia}
          isOpen={isPlayerOpen}
          onClose={handleClosePlayer}
          startTime={0}
          onPlayNext={handlePlayNext}
        />
      )}

      {/* Widget Management Button (Development Only) */}
      <WidgetManagementButton page="movies" showPerformance={true} />
    </div>
  );
}
