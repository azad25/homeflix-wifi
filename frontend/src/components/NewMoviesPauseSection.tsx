"use client";

import React, { useEffect, useState } from 'react';
import { Media } from '@/types/media';
import { getApiUrl } from '@/lib/api';
import { useNavigate } from '@/hooks/useNavigate';
import { updatePlaybackProgress } from '@/lib/playback';

interface NewMoviesPauseSectionProps {
    currentMediaId: number;
    currentTime: number;
    duration: number;
    onClose: () => void;
}

const NewMoviesPauseSection: React.FC<NewMoviesPauseSectionProps> = ({
    currentMediaId,
    currentTime,
    duration,
    onClose,
}) => {
    const navigate = useNavigate();
    const [newMovies, setNewMovies] = useState<Media[]>([]);
    const [isLoading, setIsLoading] = useState(true);
    const apiUrl = getApiUrl();

    useEffect(() => {
        const fetchNewMovies = async () => {
            try {
                setIsLoading(true);
                const response = await fetch(`${apiUrl}/api/media/movies`);

                if (!response.ok) {
                    throw new Error('Failed to fetch movies');
                }

                const allMovies: Media[] = await response.json();

                // Backend already returns movies sorted by created_at DESC, just filter current movie
                const latestMovies = allMovies
                    .filter(movie => movie.id !== currentMediaId)
                    .slice(0, 6);

                setNewMovies(latestMovies);
            } catch (error) {
                console.error('Failed to fetch new movies:', error);
            } finally {
                setIsLoading(false);
            }
        };

        fetchNewMovies();
    }, [apiUrl, currentMediaId]);

    const handleMovieClick = async (movie: Media) => {
        // Save current playback progress before navigating
        if (currentMediaId && duration > 0) {
            await updatePlaybackProgress(currentMediaId, currentTime, duration);
        }

        // Close the video player and navigate
        onClose();
        navigate.push(`/movie/${movie.id}`);
    };

    if (isLoading || !newMovies.length) return null;
    return (
        <section data-movie-row="" className="min-w-0 [@media(max-height:500px)]:hidden">
            <h3 className="mb-2 text-base font-semibold md:text-lg">New Movies</h3>
            <div className="flex snap-x gap-3 overflow-x-auto overscroll-x-contain py-1 [scrollbar-width:thin]">
                {newMovies.map(movie => (
                    <button type="button" key={movie.id} aria-label={movie.title} onClick={() => handleMovieClick(movie)}
                        className="group relative aspect-[2/3] w-[clamp(78px,13vh,108px)] shrink-0 snap-start overflow-hidden rounded-xl bg-white/10 text-left md:w-[min(14vw,15vh)]">
                        <img alt="" loading="lazy" className="size-full object-cover transition-transform group-hover:scale-105"
                            src={movie.poster_url || movie.tmdb_poster_url || apiUrl + "/api/posters/" + movie.id}
                            onError={e => { e.currentTarget.style.visibility = "hidden"; }} />
                        <span className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black to-transparent px-2 pb-2 pt-6">
                            <span className="line-clamp-2 text-xs font-medium leading-tight text-white">{movie.title}</span>
                        </span>
                    </button>
                ))}
            </div>
        </section>
    );
};

export default NewMoviesPauseSection;
