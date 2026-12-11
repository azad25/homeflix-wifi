package scanner

import (
	"fmt"
	"log"
	"time"

	"homeflix-backend/internal/interfaces"
	"homeflix-backend/internal/models"
)

// fetchAndUpdateEpisodeMetadata fetches episode metadata from TMDB and updates the media record
func (s *MediaScanner) fetchAndUpdateEpisodeMetadata(media *models.Media, tvID int, seasonNumber int, episodeNumber int) {
	if s.GetTMDBService() == nil {
		return
	}

	// Fetch episode details from TMDB
	episode, err := s.GetTMDBService().GetEpisodeDetails(tvID, seasonNumber, episodeNumber)
	if err != nil {
		log.Printf("⚠️ Failed to fetch TMDB episode details for S%02dE%02d: %v", seasonNumber, episodeNumber, err)
		return
	}

	// Update media with episode metadata
	if episode.Name != "" {
		// Store the episode title in a separate field or append to title
		media.EpisodeTitle = episode.Name
		log.Printf("📺 Episode title: %s", episode.Name)
	}

	if episode.Overview != "" {
		media.Description = episode.Overview
		log.Printf("📝 Episode description updated")
	}

	if episode.Runtime > 0 {
		media.Runtime = episode.Runtime
		log.Printf("⏱️ Episode runtime: %d minutes", episode.Runtime)
	}

	if episode.VoteAverage > 0 {
		media.Rating = episode.VoteAverage
		log.Printf("⭐ Episode rating: %.1f", episode.VoteAverage)
	}

	if episode.VoteCount > 0 {
		media.VoteCount = episode.VoteCount
	}

	if episode.AirDate != "" {
		// Parse air date and extract year
		if parsedTime, err := time.Parse("2006-01-02", episode.AirDate); err == nil {
			media.Year = parsedTime.Year()
			log.Printf("📅 Episode air date: %s (year: %d)", episode.AirDate, media.Year)
		}
	}

	// Download episode still/thumbnail if available
	if episode.StillPath != "" {
		stillDir := "./episode_stills"
		stillPath, err := s.GetTMDBService().DownloadEpisodeStill(
			episode.StillPath,
			tvID,
			seasonNumber,
			episodeNumber,
			stillDir,
		)
		if err != nil {
			log.Printf("⚠️ Failed to download episode still: %v", err)
		} else if stillPath != "" {
			media.EpisodeStillPath = stillPath
			log.Printf("🖼️ Episode still downloaded: %s", stillPath)
		}
	}

	// Extract crew information (directors, writers)
	var directors []string
	var writers []string
	for _, crew := range episode.Crew {
		switch crew.Job {
		case "Director":
			directors = append(directors, crew.Name)
		case "Writer", "Screenplay", "Story":
			writers = append(writers, crew.Name)
		}
	}

	if len(directors) > 0 {
		media.Director = directors
		log.Printf("🎬 Episode directors: %v", directors)
	}

	if len(writers) > 0 {
		media.Writers = writers
		log.Printf("✍️ Episode writers: %v", writers)
	}

	// Extract guest stars
	if len(episode.GuestStars) > 0 {
		var guestStars []string
		for i, guest := range episode.GuestStars {
			if i >= 10 { // Limit to top 10 guest stars
				break
			}
			guestStars = append(guestStars, fmt.Sprintf("%s (%s)", guest.Name, guest.Character))
		}
		media.GuestStars = guestStars
		log.Printf("🌟 Episode guest stars: %v", guestStars)
	}

	log.Printf("✅ Episode metadata updated from TMDB: %s S%02dE%02d - %s",
		media.Title, seasonNumber, episodeNumber, episode.Name)
}

// autoFetchAndUpdateSeriesMetadata fetches TMDB metadata for a series that has no TMDB ID yet
// and saves it to the DB. Updates the series pointer in-place so callers can use the TMDB ID.
func (s *MediaScanner) autoFetchAndUpdateSeriesMetadata(series *models.Series, year int) {
	if s.GetTMDBService() == nil || s.GetMediaService() == nil || series == nil {
		return
	}
	if series.TMDBID > 0 {
		return // already has TMDB data
	}

	log.Printf("📺 Auto-fetching TMDB metadata for series: %s", series.Title)

	tvDetails, err := s.GetTMDBService().SearchTVAndGetDetails(series.Title, year)
	if err != nil {
		log.Printf("⚠️ TMDB TV search/details failed for series '%s': %v", series.Title, err)
		return
	}

	updates := map[string]interface{}{
		"tmdb_id": tvDetails.TMDBID,
	}
	if tvDetails.Overview != "" {
		updates["description"] = tvDetails.Overview
	}
	if tvDetails.Tagline != "" {
		updates["tagline"] = tvDetails.Tagline
	}
	if tvDetails.TotalSeasons > 0 {
		updates["total_seasons"] = tvDetails.TotalSeasons
	}
	if tvDetails.TotalEpisodes > 0 {
		updates["total_episodes"] = tvDetails.TotalEpisodes
	}
	if tvDetails.Rating > 0 {
		updates["rating"] = tvDetails.Rating
	}
	if tvDetails.Status != "" {
		updates["status"] = tvDetails.Status
	}
	if tvDetails.Year > 0 {
		updates["year"] = tvDetails.Year
	}
	if tvDetails.FirstAirDate != "" {
		updates["release_date"] = tvDetails.FirstAirDate
	}
	if tvDetails.Network != "" {
		updates["network"] = tvDetails.Network
	}
	if tvDetails.BackdropPath != "" {
		updates["tmdb_backdrop_url"] = s.GetTMDBService().GetPosterURL(tvDetails.BackdropPath, "w1280")
	}
	if tvDetails.PosterPath != "" {
		updates["tmdb_poster_url"] = s.GetTMDBService().GetPosterURL(tvDetails.PosterPath, "w500")
	}
	if tvDetails.TrailerURL != "" {
		updates["trailer_url"] = tvDetails.TrailerURL
		updates["tmdb_trailer_url"] = tvDetails.TrailerURL
	}
	if len(tvDetails.GenreNames) > 0 {
		updates["genre_names"] = tvDetails.GenreNames
	}

	updatedSeries, err := s.GetMediaService().UpdateSeries(series.ID, updates)
	if err != nil {
		log.Printf("⚠️ Failed to save TMDB metadata for series '%s': %v", series.Title, err)
		return
	}

	*series = *updatedSeries
	log.Printf("✅ Auto-fetched TMDB metadata for series '%s' (TMDB ID: %d, seasons: %d, episodes: %d)",
		series.Title, series.TMDBID, series.TotalSeasons, series.TotalEpisodes)
}

// updateMediaWithTMDBMetadata updates media with TMDB metadata
func (s *MediaScanner) updateMediaWithTMDBMetadata(media *models.Media, tmdbMetadata *interfaces.MediaMetadata) {
	if tmdbMetadata.Title != "" && tmdbMetadata.Title != media.Title {
		// Only update title if it's significantly better
		if len(tmdbMetadata.Title) > len(media.Title) || !s.titleLooksLikeFilename(tmdbMetadata.Title) {
			media.Title = tmdbMetadata.Title
		}
	}
	if tmdbMetadata.Description != "" {
		media.Description = tmdbMetadata.Description
	}
	if tmdbMetadata.Year > 0 {
		media.Year = tmdbMetadata.Year
	}
	if tmdbMetadata.BoxOffice != "" {
		media.BoxOffice = tmdbMetadata.BoxOffice
	}
	if len(tmdbMetadata.Cast) > 0 {
		media.Cast = tmdbMetadata.Cast
	}
	if len(tmdbMetadata.Directors) > 0 {
		media.Director = tmdbMetadata.Directors
	}
	if len(tmdbMetadata.Stars) > 0 {
		media.Stars = tmdbMetadata.Stars
	}
	if tmdbMetadata.Rating > 0 {
		media.Rating = tmdbMetadata.Rating
	}
	if len(tmdbMetadata.Genres) > 0 {
		media.GenreNames = tmdbMetadata.Genres
		log.Printf("🎭 Updated genres for %s: %v", media.Title, tmdbMetadata.Genres)
	}

	// Update in database
	if err := s.GetMediaService().UpdateMedia(media); err != nil {
		log.Printf("⚠️ Failed to update media with TMDB metadata: %v", err)
	}
}
