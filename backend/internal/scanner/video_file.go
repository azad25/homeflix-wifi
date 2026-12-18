package scanner

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"homeflix-backend/internal/interfaces"
	"homeflix-backend/internal/mediafiles"
	"homeflix-backend/internal/models"
	"homeflix-backend/internal/utils"
)

func (s *MediaScanner) processVideoFileOptimized(path string, info os.FileInfo) error {
	// Update cache
	cacheMutex := s.GetCacheMutex()
	scanCache := s.GetScanCache()

	cacheMutex.Lock()
	scanCache[path] = time.Now()
	cacheMutex.Unlock()

	return s.processVideoFile(path, info)
}

func (s *MediaScanner) processVideoFile(path string, info os.FileInfo) error {
	// Add panic recovery for individual file processing
	defer func() {
		if r := recover(); r != nil {
			log.Printf("🚨 Recovered from panic processing video file %s: %v", path, r)
		}
	}()

	// Only movies and episodes enter the library (same rule as the library
	// cleanup): not source code sharing a video extension (.ts), samples,
	// trailers, extras folders, tiny clips or HomeFlix's own files.
	if why := mediafiles.Reason(s.libraryRoots(), path, info.Size(), mediafiles.OpenFile); why != "" {
		s.IncrementSkippedFiles()
		return nil
	}

	// Skip files that are too large or problematic
	if info.Size() > 100*1024*1024*1024 {
		log.Printf("⚠️ Skipping oversized file: %s (%d bytes)", path, info.Size())
		return nil
	}

	// Skip system files and recycle bin files
	if strings.Contains(path, "$RECYCLE.BIN") || strings.HasPrefix(filepath.Base(path), "$") {
		log.Printf("⚠️ Skipping system file: %s", path)
		return nil
	}

	s.markAttempted(path)

	// Removed from the library on purpose: leave it out. (It used to go
	// through metadata and TMDB lookups on every scan, then fail to save.)
	if k, known := s.knownFileAt(path); known && k.deleted {
		s.IncrementSkippedFiles()
		return nil
	}

	// Enhanced media detection with multiple search strategies
	media, searchResult, err := s.findExistingMedia(path, info)
	if err != nil {
		log.Printf("Error searching for existing media for %s: %v", path, err)
		return err
	}

	// Determine what needs to be done based on search result
	var needsMetadataUpdate, needsAssetRegeneration, needsTitleFix bool
	// unchangedFile: the stored entry already describes this very file.
	unchangedFile := false

	if media != nil {
		// Media exists, analyze what needs updating
		needsMetadataUpdate = s.needsMetadataUpdate(media)
		missingAssets := media.ThumbnailPath == "" || media.PosterPath == "" || media.PreviewPath == ""
		pathChanged := media.FilePath != path || searchResult.PathChanged

		// Skip title-based checks - only check if assets are missing
		needsTitleFix = false // Disable title fixing to ensure all files are processed
		needsAssetRegeneration = missingAssets

		// Log the analysis
		if searchResult.FoundBy != "" && searchResult.FoundBy != "path" {
			log.Printf("🔍 Found existing media by %s: %s", searchResult.FoundBy, media.Title)
		}

		// Unchanged file processed recently: incomplete metadata/assets are
		// retried at most every few days (rescanRetryAfter) instead of on every scan (unmatched
		// titles used to be fully re-probed and re-looked-up each time).
		unchanged := !pathChanged && media.FileSize == info.Size() && media.UpdatedAt.After(info.ModTime())
		unchangedFile = unchanged
		if unchanged && time.Since(media.UpdatedAt) < rescanRetryAfter {
			return nil
		}

		// Skip processing only if everything is perfect
		if !needsMetadataUpdate && !needsAssetRegeneration && !pathChanged && !needsTitleFix {
			return nil
		}

		// Update path if changed
		if pathChanged {
			log.Printf("📁 Media path changed from %s to %s, updating", media.FilePath, path)
			media.FilePath = path
			media.FileSize = info.Size()
		}
	} else {
		// New media
		media = &models.Media{
			FilePath:  path,
			FileSize:  info.Size(),
			ViewCount: 0,
		}
		needsMetadataUpdate = true
		needsAssetRegeneration = true
		log.Printf("🆕 Processing new media: %s", path)
	}

	s.known.worked.Add(1)

	// Extract metadata from filename and path (with caching)
	var metadata *FileMetadata

	// Always re-extract if title needs fixing or metadata needs updating
	if needsTitleFix || needsMetadataUpdate {
		log.Printf("🔄 Re-extracting metadata for: %s", path)
		metadata = s.extractMetadataWithCacheLocal(path)

		// CRITICAL FIX: Preserve existing titles - only set title for new media or empty titles
		if media.ID == 0 && metadata.Title != "" {
			// New media - set the extracted title
			media.Title = metadata.Title
			log.Printf("🏷️ New media title set to '%s'", metadata.Title)
		} else if media.Title == "" || strings.TrimSpace(media.Title) == "" {
			// Only update if title is completely empty
			if metadata.Title != "" {
				media.Title = metadata.Title
				log.Printf("🏷️ Empty title filled with '%s'", metadata.Title)
			} else {
				// Fallback for empty metadata title
				if s.GetTMDBService() != nil {
					media.Title = s.GetTMDBService().CleanTitle(filepath.Base(path))
				} else {
					media.Title = s.cleanTitle(filepath.Base(path))
				}

				// Final fallback if still empty
				if media.Title == "" {
					media.Title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(filepath.Base(path)))
				}
				log.Printf("🏷️ Generated title from filename: '%s'", media.Title)
			}
		} else {
			// PRESERVE EXISTING TITLES - Do not modify existing non-empty titles
			log.Printf("🛡️ Preserving existing title: '%s' (not modifying)", media.Title)
		}

		// Update type if needed
		if media.Type == "" || needsMetadataUpdate {
			media.Type = metadata.Type
		}

		// Update quality if needed
		if media.Quality == "" || needsMetadataUpdate {
			media.Quality = metadata.Quality
		}

		// Extract quality tags from filename (Netflix-style tags like HDR, Dolby, UHD, etc.)
		if len(media.QualityTags) == 0 || needsMetadataUpdate {
			qualityTags := utils.ExtractQualityTags(filepath.Base(path))
			if len(qualityTags) > 0 {
				media.QualityTags = qualityTags
				log.Printf("🏷️ Extracted quality tags for %s: %v", media.Title, qualityTags)
			}
		}
	} else {
		// Use cached metadata for existing media
		metadata = s.extractMetadataWithCacheLocal(path)
		if media.Title == "" {
			media.Title = metadata.Title

			// Safety check
			if media.Title == "" {
				log.Printf("⚠️ WARNING: Title is empty from metadata! Re-extracting from filename...")
				// Re-extract using TMDB service directly from filename
				if s.GetTMDBService() != nil {
					media.Title = s.GetTMDBService().CleanTitle(filepath.Base(path))
				} else {
					media.Title = s.cleanTitle(filepath.Base(path))
				}

				// Final fallback if still empty
				if media.Title == "" {
					media.Title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(filepath.Base(path)))
				}
			}
		}
		if media.Type == "" {
			media.Type = metadata.Type
		}
		if media.Quality == "" {
			media.Quality = metadata.Quality
		}

		// Extract quality tags from filename (Netflix-style tags like HDR, Dolby, UHD, etc.)
		if len(media.QualityTags) == 0 {
			qualityTags := utils.ExtractQualityTags(filepath.Base(path))
			if len(qualityTags) > 0 {
				media.QualityTags = qualityTags
				log.Printf("🏷️ Extracted quality tags for %s: %v", media.Title, qualityTags)
			}
		}
	}

	// If it's an episode, find or create the series and assign season/episode numbers
	var seriesForAssets *models.Series
	if metadata.Type == "episode" && metadata.SeriesTitle != "" {
		// CRITICAL FIX: Preserve existing SeriesID to prevent duplicate series on rename
		// Only find/create series for new episodes or episodes without a series assignment
		if media.SeriesID != nil && *media.SeriesID > 0 {
			// Episode already has a series assigned - preserve it
			log.Printf("🛡️ Preserving existing series assignment for episode: %s (SeriesID: %d)", media.Title, *media.SeriesID)

			// Still update season/episode numbers from metadata if they changed
			if metadata.Season > 0 && (media.Season == nil || *media.Season != metadata.Season) {
				media.Season = &metadata.Season
				media.SeasonNumber = &metadata.Season
				log.Printf("🔄 Updated season number to: %d", metadata.Season)
			}
			if metadata.Episode > 0 && (media.Episode == nil || *media.Episode != metadata.Episode) {
				media.Episode = &metadata.Episode
				media.EpisodeNumber = &metadata.Episode
				log.Printf("🔄 Updated episode number to: %d", metadata.Episode)
			}

			// Fetch series details for asset processing
			if s.GetMediaService() != nil {
				if series, err := s.GetMediaService().GetSeriesByID(*media.SeriesID); err != nil {
					log.Printf("⚠️ Failed to load series %d for asset processing: %v", *media.SeriesID, err)
				} else {
					seriesForAssets = series

					// Auto-fetch TMDB metadata if the series doesn't have a TMDB ID yet
					if series.TMDBID == 0 {
						s.autoFetchAndUpdateSeriesMetadata(series, 0)
					}

					// Fetch episode metadata from TMDB if available
					// ONLY fetch if episode doesn't already have TMDB metadata (check EpisodeTitle)
					if s.GetTMDBService() != nil && series.TMDBID > 0 && metadata.Season > 0 && metadata.Episode > 0 {
						if media.EpisodeTitle == "" {
							log.Printf("📺 Fetching TMDB episode metadata for: %s S%02dE%02d (no episode title found)", series.Title, metadata.Season, metadata.Episode)
							s.fetchAndUpdateEpisodeMetadata(media, series.TMDBID, metadata.Season, metadata.Episode)
						} else {
							log.Printf("✅ Episode metadata already exists for: %s S%02dE%02d - %s, skipping fetch", series.Title, metadata.Season, metadata.Episode, media.EpisodeTitle)
						}
					}
				}
			}
		} else {
			// New episode or episode without series - find or create series with fuzzy matching
			log.Printf("🔍 Finding/creating series for new episode: %s (extracted title: %s)", media.Title, metadata.SeriesTitle)
			series, err := s.GetMediaService().FindOrCreateSeries(metadata.SeriesTitle)
			if err != nil {
				log.Printf("❌ Error finding/creating series %s: %v", metadata.SeriesTitle, err)
				return err
			}
			media.SeriesID = &series.ID

			// Assign season and episode numbers from metadata
			if metadata.Season > 0 {
				media.Season = &metadata.Season
				media.SeasonNumber = &metadata.Season
			}
			if metadata.Episode > 0 {
				media.Episode = &metadata.Episode
				media.EpisodeNumber = &metadata.Episode
			}

			log.Printf("📺 Episode metadata assigned - Series: %s (ID: %d), Season: %d, Episode: %d",
				series.Title, series.ID, metadata.Season, metadata.Episode)
			seriesForAssets = series

			// Auto-fetch TMDB metadata (including TMDB ID) for brand-new series
			if series.TMDBID == 0 {
				s.autoFetchAndUpdateSeriesMetadata(series, metadata.Year)
			}

			// Fetch episode metadata from TMDB if available
			// ONLY fetch if episode doesn't already have TMDB metadata (check EpisodeTitle)
			if s.GetTMDBService() != nil && series.TMDBID > 0 && metadata.Season > 0 && metadata.Episode > 0 {
				if media.EpisodeTitle == "" {
					log.Printf("📺 Fetching TMDB episode metadata for new episode: %s S%02dE%02d (no episode title found)", series.Title, metadata.Season, metadata.Episode)
					s.fetchAndUpdateEpisodeMetadata(media, series.TMDBID, metadata.Season, metadata.Episode)
				} else {
					log.Printf("✅ Episode metadata already exists for: %s S%02dE%02d - %s, skipping fetch", series.Title, metadata.Season, metadata.Episode, media.EpisodeTitle)
				}
			}
		}
	} else if metadata.Type == "movie" {
		// Ensure movies don't get assigned to series
		media.SeriesID = nil
		media.Season = nil
		media.SeasonNumber = nil
		media.Episode = nil
		media.EpisodeNumber = nil
		log.Printf("🎬 Movie metadata assigned - Title: %s, Year: %d", media.Title, metadata.Year)
	}

	// Trigger asynchronous asset download for the parent series when applicable
	if seriesForAssets != nil {
		s.scheduleSeriesAssetDownload(seriesForAssets)
	}

	// Enhanced title validation - only fix if title is actually empty
	if media.Title == "" || strings.TrimSpace(media.Title) == "" {
		log.Printf("🚨 CRITICAL: Empty title detected before database save! Path: %s", path)

		// Try TMDB cleaning one more time with the original filename
		if s.GetTMDBService() != nil {
			media.Title = s.GetTMDBService().CleanTitle(filepath.Base(path))
			log.Printf("🔧 TMDB emergency clean result: %s", media.Title)
		}

		// Final fallback if TMDB cleaning also fails
		if media.Title == "" || strings.TrimSpace(media.Title) == "" {
			media.Title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(filepath.Base(path)))
			log.Printf("🔧 Using basic filename fallback: %s", media.Title)
		}
	} else {
		log.Printf("✅ Title validation passed: '%s'", media.Title)
	}

	// Enhanced sequel and numbered movie detection - only for new media
	if media.ID == 0 {
		media.Title = s.enhanceSequelTitleDetection(media.Title, path)
		log.Printf("🎬 Final enhanced title for new media: %s", media.Title)
	} else {
		log.Printf("🎬 Preserving existing media title: %s", media.Title)
	}

	// ENHANCED FIX: Use transaction-based upsert to prevent UNIQUE constraint violations
	err = s.GetMediaService().UpsertMedia(media)
	if err != nil {
		log.Printf("Error upserting media %s: %v", media.Title, err)
		return fmt.Errorf("❌ Failed to upsert media %s: %v", media.Title, err)
	}
	log.Printf("✅ Successfully processed media: %s", media.Title)
	s.rememberFile(path, media.ID, info.Size())

	// Assign genres based on filename/path analysis
	genreNames := s.extractGenresFromPath(path, media.Title)
	if len(genreNames) > 0 {
		// Convert genre names to IDs
		genreIDs, err := s.GetMediaService().GetGenreIDsByNames(genreNames)
		if err != nil {
			log.Printf("Warning: Failed to get genre IDs for media %s: %v", media.Title, err)
		} else if len(genreIDs) > 0 {
			if err := s.GetMediaService().AssignGenresToMedia(media.ID, genreIDs); err != nil {
				log.Printf("Warning: Failed to assign genres to media %s: %v", media.Title, err)
			} else {
				log.Printf("Assigned %d genres to media: %s", len(genreIDs), media.Title)
			}
		}
	}

	// CRITICAL: Extract subtitle and audio track information SYNCHRONOUSLY
	// This ensures tracks are available immediately after media is saved
	// The tracks of a file that hasn't changed are already stored: probing
	// it twice more on every retry found the same streams again.
	if unchangedFile && s.hasStoredTracks(media.ID) {
		if s.streamProfileService != nil {
			if err := s.streamProfileService.EnsureProfile(media); err != nil {
				log.Printf("⚠️ Stream profile for %s: %v", media.Title, err)
			}
		}
	} else {
		log.Printf("🎬 Processing tracks for: %s", media.Title)
		s.extractSubtitleAndAudioTracks(media, path)

		// Also process tracks using the new method for enhanced track detection
		if err := s.processMediaTracks(media); err != nil {
			log.Printf("⚠️ Failed to process media tracks for %s: %v", media.Title, err)
		} else {
			log.Printf("✅ Successfully processed tracks for: %s", media.Title)
		}
	}

	// Extract additional metadata using FFprobe and TMDB (async with recovery and shorter timeouts)
	if s.canSpawnGoroutine() {
		go func() {
			s.incrementGoroutines()
			defer func() {
				s.decrementGoroutines()
				if r := recover(); r != nil {
					log.Printf("🚨 Recovered from panic in metadata extraction for %s: %v", media.Title, r)
				}
			}()

			// First extract video metadata from file with timeout
			metadataDone := make(chan error, 1)
			go func() {
				metadataDone <- s.extractVideoMetadata(media, path)
			}()

			select {
			case err := <-metadataDone:
				if err != nil {
					log.Printf("Warning: Failed to extract video metadata for %s: %v", media.Title, err)
				}
			case <-time.After(60 * time.Second): // 60s for large files on slow storage
				log.Printf("⚠️ Timeout extracting video metadata for %s", media.Title)
			}

			// Then try to get enhanced metadata from TMDB with fallback to file-based metadata
			// ONLY fetch if TMDB data doesn't exist yet (check TMDBID)
			if s.GetTMDBService() != nil && media.TMDBID == 0 {
				log.Printf("📥 Fetching TMDB metadata for new media: %s (no TMDB ID found)", media.Title)
				tmdbDone := make(chan struct{}, 1)
				var tmdbMetadata *interfaces.MediaMetadata
				var tmdbErr error

				go func() {
					tmdbMetadata, tmdbErr = s.GetTMDBService().GenerateMediaMetadata(path, media.Title)
					tmdbDone <- struct{}{}
				}()

				select {
				case <-tmdbDone:
					if tmdbErr != nil {
						log.Printf("TMDB metadata fetch failed for %s, using file-based metadata: %v", media.Title, tmdbErr)
					} else {
						// Process TMDB metadata
						if tmdbMetadata != nil {
							// Update media with TMDB metadata
							if tmdbMetadata.Title != "" {
								media.Title = tmdbMetadata.Title
							}
							if tmdbMetadata.Description != "" {
								media.Description = tmdbMetadata.Description
							}
							if tmdbMetadata.Year > 0 {
								media.Year = tmdbMetadata.Year
							}

							// Quality from filename analysis
							if tmdbMetadata.Quality != "" {
								media.Quality = tmdbMetadata.Quality
							}

							// Enhanced box office and financial data
							if tmdbMetadata.BoxOffice != "" {
								media.BoxOffice = tmdbMetadata.BoxOffice
							}
							if tmdbMetadata.Budget > 0 {
								media.Budget = tmdbMetadata.Budget
							}
							if tmdbMetadata.Revenue > 0 {
								media.Revenue = tmdbMetadata.Revenue
							}

							// Cast and crew
							if len(tmdbMetadata.Cast) > 0 {
								media.Cast = tmdbMetadata.Cast
							}
							if len(tmdbMetadata.Directors) > 0 {
								media.Director = tmdbMetadata.Directors
							}
							if len(tmdbMetadata.Stars) > 0 {
								media.Stars = tmdbMetadata.Stars
							}
							if len(tmdbMetadata.Writers) > 0 {
								media.Writers = tmdbMetadata.Writers
							}
							if len(tmdbMetadata.Producers) > 0 {
								media.Producers = tmdbMetadata.Producers
							}

							// Additional metadata
							if tmdbMetadata.Rating > 0 {
								media.Rating = tmdbMetadata.Rating
							}
							if tmdbMetadata.Status != "" {
								media.Status = tmdbMetadata.Status
							}
							if tmdbMetadata.IMDBID != "" {
								media.IMDBID = tmdbMetadata.IMDBID
							}
							if tmdbMetadata.Homepage != "" {
								media.Homepage = tmdbMetadata.Homepage
							}
							if tmdbMetadata.Collection != "" {
								media.Collection = tmdbMetadata.Collection
							}
							if tmdbMetadata.Runtime > 0 {
								media.Runtime = tmdbMetadata.Runtime
							}
							if tmdbMetadata.Country != "" {
								media.Country = tmdbMetadata.Country
							}
							if tmdbMetadata.Language != "" {
								media.Language = tmdbMetadata.Language
							}

							// Additional metadata fields
							media.Popularity = tmdbMetadata.Popularity
							media.VoteCount = tmdbMetadata.VoteCount
							media.Adult = tmdbMetadata.Adult
							if tmdbMetadata.Certification != "" {
								media.Certification = tmdbMetadata.Certification
							}

							// Store TMDB backdrop, poster, and trailer URLs
							if tmdbMetadata.BackdropURL != "" {
								media.TMDBBackdropURL = tmdbMetadata.BackdropURL
								log.Printf("🖼️ Set TMDB backdrop URL for %s: %s", media.Title, tmdbMetadata.BackdropURL)
							}
							if tmdbMetadata.PosterURL != "" {
								// Download poster from TMDB
								log.Printf("🎨 TMDB poster URL for %s: %s", media.Title, tmdbMetadata.PosterURL)

								// Download poster from TMDB
								if s.GetPosterService() != nil {
									log.Printf("📥 Downloading poster for %s", media.Title)
									posterPath, posterErr := s.GetPosterService().DownloadPosterWithPath(media.Title, media.ID)
									if posterErr != nil {
										log.Printf("⚠️ Failed to download poster for %s: %v", media.Title, posterErr)
									} else if posterPath != "" {
										media.PosterPath = posterPath
										log.Printf("✅ Downloaded and saved poster for: %s", media.Title)
									}
								}
							}
							if tmdbMetadata.TrailerURL != "" {
								media.TMDBTrailerURL = tmdbMetadata.TrailerURL
								log.Printf("🎬 Set TMDB trailer URL for %s: %s", media.Title, tmdbMetadata.TrailerURL)
							}

							// Store TMDB ID for future reference (logo download happens after media is saved)
							if tmdbMetadata.TMDBID > 0 {
								media.TMDBID = tmdbMetadata.TMDBID
								log.Printf("🆔 Set TMDB ID for %s: %d", media.Title, tmdbMetadata.TMDBID)
							}

							// Update genres from TMDB if available
							if len(tmdbMetadata.Genres) > 0 {
								// Store genre names for JSON compatibility and API responses
								media.GenreNames = tmdbMetadata.Genres
								log.Printf("🎭 Set genres for %s: %v", media.Title, tmdbMetadata.Genres)

								// Convert genre names to IDs and assign to media
								genreIDs, err := s.GetMediaService().GetGenreIDsByNames(tmdbMetadata.Genres)
								if err != nil {
									log.Printf("Warning: Failed to get TMDB genre IDs for media %s: %v", media.Title, err)
								} else if len(genreIDs) > 0 {
									if err := s.GetMediaService().AssignGenresToMedia(media.ID, genreIDs); err != nil {
										log.Printf("Warning: Failed to assign TMDB genres to media %s: %v", media.Title, err)
									} else {
										log.Printf("Assigned %d TMDB genres to media: %s", len(genreIDs), media.Title)
									}
								}
							}

							log.Printf("Enhanced metadata from TMDB for: %s (Budget: %s, Revenue: %s, Rating: %.1f, Votes: %d, Quality: %s)",
								media.Title,
								formatCurrency(media.Budget),
								formatCurrency(media.Revenue),
								media.Rating,
								media.VoteCount,
								media.Quality)
						}
					}
				case <-time.After(15 * time.Second):
					log.Printf("⚠️ Timeout fetching TMDB metadata for %s (continuing without TMDB data)", media.Title)
				}
			} else if s.GetTMDBService() != nil && media.TMDBID > 0 {
				log.Printf("✅ TMDB data already exists for %s (TMDB ID: %d), skipping fetch to preserve existing metadata", media.Title, media.TMDBID)
			}

			// Update media with all collected metadata
			isNewMovie := media.ID == 0 && metadata.Type == "movie"
			if err := s.GetMediaService().UpdateMedia(media); err != nil {
				log.Printf("Warning: Failed to update media metadata for %s: %v", media.Title, err)
			} else {
				// After UpdateMedia, media.ID will be populated for new records
				// Now download logo and backdrop (uses title to search TMDB, like poster download)
				if media.LogoPath == "" && s.GetTMDBService() != nil {
					log.Printf("🏷️ Downloading logo for %s (Media ID: %d)", media.Title, media.ID)
					logoPath, logoErr := s.GetTMDBService().DownloadLogoByTitle(media.Title, media.ID, "./logos")
					if logoErr != nil {
						log.Printf("⚠️ Failed to download logo for %s: %v", media.Title, logoErr)
					} else if logoPath != "" {
						media.LogoPath = logoPath
						log.Printf("✅ Downloaded logo for: %s", media.Title)
					}
				}

				// Download backdrop if not already present
				if media.BackdropPath == "" && s.GetTMDBService() != nil {
					log.Printf("🖼️ Downloading backdrop for %s (Media ID: %d)", media.Title, media.ID)
					var backdropPath string
					var backdropErr error
					if media.TMDBID > 0 {
						backdropPath, backdropErr = s.GetTMDBService().DownloadMovieBackdrop(media.TMDBID, media.ID, "./backdrops")
					} else {
						backdropPath, backdropErr = s.GetTMDBService().DownloadBackdropByTitle(media.Title, media.ID, "./backdrops")
					}
					if backdropErr != nil {
						log.Printf("⚠️ Failed to download backdrop for %s: %v", media.Title, backdropErr)
					} else if backdropPath != "" {
						media.BackdropPath = backdropPath
						media.BannerPath = backdropPath
						media.TMDBBackdropURL = fmt.Sprintf("/api/backdrops/%d", media.ID)
						log.Printf("✅ Downloaded backdrop for: %s, set tmdb_backdrop_url to local endpoint", media.Title)
					}
				}

				// Save logo and backdrop paths to database
				if media.LogoPath != "" || media.BackdropPath != "" {
					if updateErr := s.GetMediaService().UpdateMedia(media); updateErr != nil {
						log.Printf("⚠️ Failed to save asset paths for %s: %v", media.Title, updateErr)
					} else {
						log.Printf("✅ Saved asset paths for: %s", media.Title)
					}
				}

				// Send notification for newly added movies
				if isNewMovie && s.notificationService != nil && media.ID != 0 {
					// Capture the media ID for the goroutine
					movieID := media.ID
					movieTitle := media.Title

					go func() {
						defer func() {
							if r := recover(); r != nil {
								log.Printf("🚨 Recovered from panic sending new movie notification: %v", r)
							}
						}()

						// Send notification about this new movie
						if err := s.notificationService.CreateNewMoviesNotification([]uint{movieID}, 1); err != nil {
							log.Printf("⚠️ Failed to send new movie notification: %v", err)
						} else {
							log.Printf("🔔 Sent notification for new movie: %s (ID: %d)", movieTitle, movieID)
						}
					}()
				}
			}
		}()
	} else {
		log.Printf("⚠️ Skipping metadata extraction for %s - resource limit reached", media.Title)
	}

	// Check for existing assets using title-based naming with error handling
	var thumbnailExists, previewExists bool

	func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("🚨 Recovered from panic checking assets for %s: %v", media.Title, r)
			}
		}()

		thumbnailExists = s.GetThumbnailService().ThumbnailExists(media.ID, media.Title)
		previewExists = s.GetThumbnailService().PreviewExists(media.ID, media.Title)
		// Poster checking disabled for faster scanning
	}()

	// Determine asset generation needs based on flags
	var needsThumbnail, needsPreview bool
	isNewMedia := media.ID == 0 // Check if this is a new media item

	// CRITICAL FIX: Prevent duplicate asset generation for same media in short time window
	recentlyProcessed := false
	if media.ID > 0 {
		// Check if this media was recently processed (within last 30 seconds)
		cacheMutex := s.GetCacheMutex()
		scanCache := s.GetScanCache()
		cacheMutex.Lock()
		if lastProcessed, exists := scanCache[fmt.Sprintf("media_%d", media.ID)]; exists {
			if time.Since(lastProcessed) < 30*time.Second {
				recentlyProcessed = true
			}
		}
		// Update the cache with current processing time
		scanCache[fmt.Sprintf("media_%d", media.ID)] = time.Now()
		cacheMutex.Unlock()
	}

	if needsAssetRegeneration && !recentlyProcessed {
		// Force regeneration of thumbnails and previews only
		needsThumbnail = true
		needsPreview = true
		log.Printf("🔄 Forcing asset regeneration for: %s (poster download disabled)", media.Title)
	} else if recentlyProcessed {
		// Skip asset generation if recently processed
		needsThumbnail = false
		needsPreview = false
		log.Printf("⏭️ Skipping asset generation for %s - recently processed", media.Title)
	} else {
		// Generate assets only if missing (posters disabled)
		needsThumbnail = media.ThumbnailPath == "" && !thumbnailExists
		needsPreview = (media.PreviewPath == "" || media.PreviewClipPath == "") && !previewExists
	}

	// Debug logging for asset generation
	log.Printf("🔍 Asset check for %s (ID: %d, isNew: %v): needsThumbnail=%v, needsPreview=%v (PreviewPath='%s', PreviewClipPath='%s'), poster download disabled",
		media.Title, media.ID, isNewMedia, needsThumbnail, needsPreview, media.PreviewPath, media.PreviewClipPath)

	// Generate assets using batch-aware resource management with fallbacks (non-blocking)
	if needsThumbnail || needsPreview {
		// Check resource limits before spawning goroutine
		if s.canSpawnGoroutine() {
			// Use goroutine with resource throttling to prevent blocking the main scanning process
			go func() {
				s.incrementGoroutines()
				defer func() {
					s.decrementGoroutines()
					if r := recover(); r != nil {
						log.Printf("🚨 Recovered from panic in asset generation for %s: %v", media.Title, r)
					}
				}()
				// Add delay to throttle asset generation and prevent system overload
				if s.isSystemOverloaded() {
					time.Sleep(5 * time.Second) // Longer delay if system is overloaded
				} else {
					time.Sleep(2 * time.Second)
				}
				s.scheduleAssetGenerationWithFallbacks(media, path, needsThumbnail, needsPreview)
			}()
		} else {
			log.Printf("⚠️ Skipping asset generation for %s - resource limit reached", media.Title)
		}
	}

	// Poster download disabled for faster scanning - file watcher will handle new media posters
	log.Printf("ℹ️ Poster download disabled for %s", media.Title)

	log.Printf("Successfully processed media: %s (Type: %s, Size: %d bytes)", media.Title, media.Type, media.FileSize)
	return nil
}

// processVideoFileWithPosterDownload processes a video file and downloads poster for new media
func (s *MediaScanner) processVideoFileWithPosterDownload(path string, info os.FileInfo, isNewMedia bool) error {
	// First process the video file normally
	err := s.processVideoFile(path, info)
	if err != nil {
		return err
	}

	// If this is new media and poster service is available, download poster
	if isNewMedia && s.GetPosterService() != nil {
		log.Printf("🎨 New media detected by file watcher, downloading poster and logo for: %s", filepath.Base(path))

		// Get the media from database to get the ID and title
		media, err := s.GetMediaService().GetMediaByPath(path)
		if err != nil {
			log.Printf("⚠️ Failed to get media from database for poster download: %v", err)
			return nil // Don't fail the entire process for poster issues
		}

		if media != nil {
			// Download poster and logo in a separate goroutine to avoid blocking
			go func() {
				defer func() {
					if r := recover(); r != nil {
						log.Printf("🚨 Recovered from panic in poster/logo download for %s: %v", media.Title, r)
					}
				}()

				// Wait longer to ensure TMDB metadata is fully saved (happens in background goroutine)
				time.Sleep(4 * time.Second)

				// Refresh media from database to get latest data including TMDB ID
				refreshedMedia, refreshErr := s.GetMediaService().GetMediaByPath(path)
				if refreshErr != nil {
					log.Printf("⚠️ Failed to refresh media from database: %v", refreshErr)
					return
				}
				if refreshedMedia == nil {
					log.Printf("⚠️ Media not found in database after refresh")
					return
				}

				log.Printf("📥 Downloading assets for new media: %s (TMDB ID: %d)", refreshedMedia.Title, refreshedMedia.TMDBID)

				// Download poster
				posterPath, err := s.GetPosterService().DownloadPosterWithPath(refreshedMedia.Title, refreshedMedia.ID)
				if err != nil {
					log.Printf("❌ Failed to download poster for %s: %v", refreshedMedia.Title, err)
				} else if posterPath != "" {
					refreshedMedia.PosterPath = posterPath
					log.Printf("✅ Downloaded poster for: %s", refreshedMedia.Title)
				} else {
					log.Printf("ℹ️ No poster found for: %s", refreshedMedia.Title)
				}

				// Download logo (works like poster - searches TMDB by title)
				if s.GetTMDBService() != nil {
					log.Printf("🏷️ Downloading logo for: %s", refreshedMedia.Title)
					logoPath, logoErr := s.GetTMDBService().DownloadLogoByTitle(refreshedMedia.Title, refreshedMedia.ID, "./logos")
					if logoErr != nil {
						log.Printf("⚠️ Failed to download logo for %s: %v", refreshedMedia.Title, logoErr)
					} else if logoPath != "" {
						refreshedMedia.LogoPath = logoPath
						log.Printf("✅ Downloaded logo for: %s", refreshedMedia.Title)
					} else {
						log.Printf("ℹ️ No logo found for: %s", refreshedMedia.Title)
					}
				}

				// Download backdrop if not already present (use TMDB ID directly when available)
				if s.GetTMDBService() != nil && refreshedMedia.BackdropPath == "" {
					log.Printf("🖼️ Downloading backdrop for: %s", refreshedMedia.Title)
					var backdropPath string
					var backdropErr error
					if refreshedMedia.TMDBID > 0 {
						backdropPath, backdropErr = s.GetTMDBService().DownloadMovieBackdrop(refreshedMedia.TMDBID, refreshedMedia.ID, "./backdrops")
					} else {
						backdropPath, backdropErr = s.GetTMDBService().DownloadBackdropByTitle(refreshedMedia.Title, refreshedMedia.ID, "./backdrops")
					}
					if backdropErr != nil {
						log.Printf("⚠️ Failed to download backdrop for %s: %v", refreshedMedia.Title, backdropErr)
					} else if backdropPath != "" {
						refreshedMedia.BackdropPath = backdropPath
						refreshedMedia.BannerPath = backdropPath
						refreshedMedia.TMDBBackdropURL = fmt.Sprintf("/api/backdrops/%d", refreshedMedia.ID)
						log.Printf("✅ Downloaded backdrop for: %s (TMDB ID: %d)", refreshedMedia.Title, refreshedMedia.TMDBID)
					} else {
						log.Printf("ℹ️ No backdrop found for: %s", refreshedMedia.Title)
					}
				}

				// Save poster, logo, and backdrop paths in a single update
				if updateErr := s.GetMediaService().UpdateMedia(refreshedMedia); updateErr != nil {
					log.Printf("⚠️ Failed to update media with asset paths: %v", updateErr)
				} else {
					log.Printf("✅ Saved asset paths for: %s", refreshedMedia.Title)
				}

				// Check if media needs subtitles and download if necessary
				if s.subtitleMatcherService != nil {
					log.Printf("🔍 Checking if %s needs English subtitles...", refreshedMedia.Title)

					// Get existing subtitle tracks
					tracks, trackErr := s.GetMediaService().GetSubtitleTracks(refreshedMedia.ID)
					if trackErr != nil {
						log.Printf("⚠️ Failed to get subtitle tracks for %s: %v", refreshedMedia.Title, trackErr)
						return
					}

					// Check if media has any English subtitles
					hasEnglishSub := false
					for _, track := range tracks {
						languageLower := strings.ToLower(track.Language)
						englishCodes := []string{"en", "eng", "english", "en-us", "en-gb"}
						for _, code := range englishCodes {
							if languageLower == code {
								hasEnglishSub = true
								break
							}
						}
						if hasEnglishSub {
							break
						}
					}

					if !hasEnglishSub {
						log.Printf("📥 No English subtitles found for %s, downloading...", refreshedMedia.Title)
						if subErr := s.subtitleMatcherService.SearchAndDownloadSubtitle(refreshedMedia); subErr != nil {
							log.Printf("⚠️ Failed to download subtitle for %s: %v", refreshedMedia.Title, subErr)
						} else {
							log.Printf("✅ Successfully downloaded subtitle for: %s", refreshedMedia.Title)
						}
					} else {
						log.Printf("✅ %s already has English subtitles, skipping download", refreshedMedia.Title)
					}
				}
			}()
		}
	}

	return nil
}

// extractSubtitleAndAudioTracks extracts internal subtitle and audio track information
func (s *MediaScanner) extractSubtitleAndAudioTracks(media *models.Media, path string) {
	defer probeSlot()() // ffprobe/ffmpeg: share the host with playback (governor)
	log.Printf("🎬 Extracting subtitle and audio tracks for: %s", media.Title)

	// Use ffprobe to extract all stream information
	cmd := utils.NiceCommand("ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_streams",
		path)

	output, err := cmd.Output()
	if err != nil {
		log.Printf("⚠️ Failed to extract stream info for %s: %v", media.Title, err)
		return
	}

	var probeData struct {
		Streams []struct {
			Index       int    `json:"index"`
			CodecType   string `json:"codec_type"`
			CodecName   string `json:"codec_name"`
			Language    string `json:"tags.language"`
			Title       string `json:"tags.title"`
			Disposition struct {
				Default int `json:"default"`
				Forced  int `json:"forced"`
				Hearing int `json:"hearing_impaired"`
			} `json:"disposition"`
			Tags struct {
				Language string `json:"language"`
				Title    string `json:"title"`
			} `json:"tags"`
		} `json:"streams"`
	}

	if err := json.Unmarshal(output, &probeData); err != nil {
		log.Printf("⚠️ Failed to parse stream info for %s: %v", media.Title, err)
		return
	}

	// Process subtitle streams - ONLY KEEP ENGLISH
	var subtitleTracks []models.SubtitleTrack
	var audioTracks []models.AudioTrack
	hasEnglishSubtitle := false

	for _, stream := range probeData.Streams {
		if stream.CodecType == "subtitle" {
			language := stream.Tags.Language
			if language == "" {
				language = stream.Language
			}
			if language == "" {
				language = "unknown"
			}

			// Check if this is an English subtitle
			languageLower := strings.ToLower(language)
			isEnglish := false
			englishCodes := []string{"en", "eng", "english", "en-us", "en-gb"}
			for _, code := range englishCodes {
				if languageLower == code {
					isEnglish = true
					hasEnglishSubtitle = true
					break
				}
			}

			// ONLY keep English internal subtitles
			if !isEnglish {
				log.Printf("⏭️ Skipping non-English internal subtitle: %s", language)
				continue
			}

			title := stream.Tags.Title
			if title == "" {
				title = fmt.Sprintf("Subtitle Track %d", stream.Index)
			}

			subtitleTrack := models.SubtitleTrack{
				MediaID:     media.ID,
				StreamIndex: stream.Index,
				Language:    language,
				Title:       title,
				CodecName:   stream.CodecName,
				IsDefault:   stream.Disposition.Default == 1,
				IsForced:    stream.Disposition.Forced == 1,
				IsHearing:   stream.Disposition.Hearing == 1,
				TrackType:   "internal",
			}
			subtitleTracks = append(subtitleTracks, subtitleTrack)

			log.Printf("📝 Found English internal subtitle: %s (%s) - %s", language, stream.CodecName, title)
		} else if stream.CodecType == "audio" {
			language := stream.Tags.Language
			if language == "" {
				language = stream.Language
			}
			if language == "" {
				language = "unknown"
			}

			title := stream.Tags.Title
			if title == "" {
				title = fmt.Sprintf("Audio Track %d", stream.Index)
			}

			audioTrack := models.AudioTrack{
				MediaID:     media.ID,
				StreamIndex: stream.Index,
				Language:    language,
				Title:       title,
				CodecName:   stream.CodecName,
				IsDefault:   stream.Disposition.Default == 1,
				TrackType:   "internal",
			}
			audioTracks = append(audioTracks, audioTrack)

			log.Printf("🎵 Found audio track: %s (%s) - %s", language, stream.CodecName, title)
		}
	}

	// Also scan for external subtitle files - ONLY KEEP ENGLISH
	externalSubs := s.findExternalSubtitles(path)
	for _, extSub := range externalSubs {
		// Check if external subtitle is English
		languageLower := strings.ToLower(extSub.Language)
		isEnglish := false
		englishCodes := []string{"en", "eng", "english", "en-us", "en-gb"}
		for _, code := range englishCodes {
			if languageLower == code {
				isEnglish = true
				hasEnglishSubtitle = true
				break
			}
		}

		if !isEnglish {
			log.Printf("⏭️ Skipping non-English external subtitle: %s", extSub.Language)
			continue
		}

		subtitleTrack := models.SubtitleTrack{
			MediaID:   media.ID,
			Language:  extSub.Language,
			Title:     fmt.Sprintf("External %s", extSub.Language),
			FilePath:  extSub.FilePath,
			Format:    extSub.Format,
			TrackType: "external",
		}
		subtitleTracks = append(subtitleTracks, subtitleTrack)

		log.Printf("📄 Found English external subtitle: %s (%s)", extSub.Language, extSub.Format)
	}

	// Save tracks to database
	if len(subtitleTracks) > 0 {
		if err := s.GetMediaService().SaveSubtitleTracks(media.ID, subtitleTracks); err != nil {
			log.Printf("⚠️ Failed to save subtitle tracks for %s: %v", media.Title, err)
		} else {
			log.Printf("✅ Saved %d English subtitle tracks for %s", len(subtitleTracks), media.Title)
		}
	} else if !hasEnglishSubtitle {
		// No English subtitles found - trigger automatic download
		log.Printf("🔍 No English subtitles found for %s, will attempt automatic download", media.Title)
		// Note: Automatic download will be handled by a separate background process
		// to avoid blocking the scanner. The subtitle management API can be called
		// after scanning completes.
	}

	if len(audioTracks) > 0 {
		if err := s.GetMediaService().SaveAudioTracks(media.ID, audioTracks); err != nil {
			log.Printf("⚠️ Failed to save audio tracks for %s: %v", media.Title, err)
		} else {
			log.Printf("✅ Saved %d audio tracks for %s", len(audioTracks), media.Title)
		}
	}
}

// formatCurrency formats a number as currency for logging
func formatCurrency(amount int64) string {
	if amount == 0 {
		return "N/A"
	}
	if amount >= 1000000000 {
		return fmt.Sprintf("$%.1fB", float64(amount)/1000000000)
	} else if amount >= 1000000 {
		return fmt.Sprintf("$%.1fM", float64(amount)/1000000)
	}
	return fmt.Sprintf("$%d", amount)
}

// generateThumbnailDirect generates thumbnail directly (backward compatibility)
func (s *MediaScanner) generateThumbnailDirect(media *models.Media, path string) {
	if _, err := s.GetThumbnailService().GenerateThumbnail(path, media.ID, media.Title); err != nil {
		log.Printf("❌ Failed to generate thumbnail for %s: %v", media.Title, err)
	} else {
		// Update media record with thumbnail path
		thumbnailPath := s.GetThumbnailService().GetThumbnailPath(media.ID, media.Title)
		if thumbnailPath != "" {
			media.ThumbnailPath = thumbnailPath
			s.GetMediaService().UpdateMedia(media)
		}
	}
}

// generatePreviewDirect generates preview directly (backward compatibility)
func (s *MediaScanner) generatePreviewDirect(media *models.Media, path string) {
	if previewPath, err := s.GetThumbnailService().GeneratePreviewClip(path, media.ID, media.Title); err != nil {
		log.Printf("❌ Failed to generate preview for %s: %v", media.Title, err)
	} else {
		// Update media record with preview paths
		media.PreviewPath = previewPath
		media.PreviewClipPath = previewPath
	}
}
