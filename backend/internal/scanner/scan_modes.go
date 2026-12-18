package scanner

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"homeflix-backend/internal/models"
)

// logScanResultsWithProgress logs scan results using progress tracker
func (s *MediaScanner) logScanResultsWithProgress(progress *ProgressTracker) {
	stats := s.GetScanStats()
	progress.LogWithProgress(fmt.Sprintf("✅ Media scan completed in %v", stats.ScanDuration))
	progress.LogWithProgress("📊 Scan Statistics:")
	progress.LogWithProgress(fmt.Sprintf("   📁 Total files discovered: %d", stats.TotalFiles))
	progress.LogWithProgress(fmt.Sprintf("   ✅ Successfully processed: %d", stats.ProcessedFiles))
	progress.LogWithProgress(fmt.Sprintf("   ⏭️ Skipped (unchanged): %d", stats.SkippedFiles))
	progress.LogWithProgress(fmt.Sprintf("   ❌ Errors: %d", stats.ErrorFiles))
	progress.LogWithProgress(fmt.Sprintf("   🆕 New files added: %d", stats.NewFiles))
	progress.LogWithProgress(fmt.Sprintf("   🔄 Files updated: %d", stats.UpdatedFiles))

	if stats.TotalFiles > 0 {
		successRate := float64(stats.ProcessedFiles) / float64(stats.TotalFiles) * 100
		progress.LogWithProgress(fmt.Sprintf("   📈 Success rate: %.1f%%", successRate))
	}
}

// ScanAndSyncMediaLibrary performs a comprehensive scan and sync of the media library
// This is the recommended method that ensures database-storage consistency
func (s *MediaScanner) ScanAndSyncMediaLibrary() error {
	return s.ScanAndSyncMediaLibraryWithProgress()
}

// ScanAndSyncMediaLibraryWithProgress performs comprehensive scan and sync with progress display
// ScanAndSyncMediaLibraryWithProgress is tracked in Settings > Scanner.
func (s *MediaScanner) ScanAndSyncMediaLibraryWithProgress() error {
	return Mon.Run("Scan & sync", s.scanAndSyncMediaLibraryWithProgressImpl)
}

func (s *MediaScanner) scanAndSyncMediaLibraryWithProgressImpl() error {
	// Create and start progress tracker
	progress := NewProgressTracker()
	progress.Start()
	defer progress.Stop()

	progress.LogWithProgress("🚀 Starting comprehensive media library scan and sync...")

	// Phase 1: Sync existing database entries with storage
	progress.UpdatePhase("🔄 Phase 1: Syncing database with storage...")
	progress.LogWithProgress("🔍 Checking database consistency with file storage...")
	if err := s.SyncDatabaseWithStorageWithProgress(progress); err != nil {
		progress.LogWithProgress(fmt.Sprintf("⚠️ Warning: Database sync encountered issues: %v", err))
		// Continue with regular scan even if sync has issues
	}

	// Phase 2: Perform regular batch scan for new files
	progress.UpdatePhase("⚡ Phase 2: Scanning for new media files...")
	progress.LogWithProgress("🔍 Discovering and processing new media files...")
	if err := s.BatchScanMediaLibraryWithProgress(); err != nil {
		progress.LogWithProgress(fmt.Sprintf("❌ Batch scan failed: %v", err))
		return fmt.Errorf("batch scan failed: %v", err)
	}

	progress.UpdatePhase("✅ Comprehensive scan and sync completed!")
	progress.LogWithProgress("🎉 All media processing completed successfully!")
	return nil
}

// ScanMediaLibrary is tracked in Settings > Scanner.
func (s *MediaScanner) ScanMediaLibrary() error {
	return Mon.Run("Full scan", s.scanMediaLibraryImpl)
}

func (s *MediaScanner) scanMediaLibraryImpl() error {
	// Use the new batch-optimized scanning by default
	return s.BatchScanMediaLibrary()
}

// EnsureCompleteSyncOnStartup performs comprehensive sync validation on server startup
func (s *MediaScanner) EnsureCompleteSyncOnStartup() error {
	log.Printf("🚀 Starting comprehensive media sync validation on server startup...")

	// Create progress tracker for startup sync
	progress := NewProgressTracker()
	progress.Start()
	defer progress.Stop()

	// Perform comprehensive validation
	if err := s.validateCompleteSyncWithProgress(progress); err != nil {
		log.Printf("❌ Startup sync validation failed: %v", err)
		return fmt.Errorf("startup sync validation failed: %v", err)
	}

	// Poster checking disabled for faster startup - file watcher will handle new media posters
	progress.LogWithProgress("ℹ️ Poster checking disabled for faster startup - file watcher will handle new media posters")

	log.Printf("✅ Startup media sync validation completed successfully")
	return nil
}

// ensureAllPostersOnStartup downloads missing posters for all media on startup
func (s *MediaScanner) ensureAllPostersOnStartup(progress *ProgressTracker) error {
	if s.GetPosterService() == nil {
		progress.LogWithProgress("⚠️ Poster service not available, skipping poster downloads")
		return nil
	}

	progress.LogWithProgress("🎨 Starting poster download check for all media...")

	// Get all media from database
	allMedia, err := s.getAllMediaFromDatabase()
	if err != nil {
		return fmt.Errorf("failed to get media from database: %v", err)
	}

	progress.LogWithProgress(fmt.Sprintf("📊 Checking posters for %d media items", len(allMedia)))

	// Filter media that need posters
	var mediaNeedingPosters []models.Media
	for _, media := range allMedia {
		// Check if file exists
		if _, err := os.Stat(media.FilePath); err != nil {
			continue // Skip missing files
		}

		// Check if poster is missing
		if s.isAssetMissing(media.PosterPath, "poster", media.ID, media.Title) {
			// Also check if poster exists using poster service
			if posterPath := s.GetPosterService().GetPosterPath(media.ID, media.Title); posterPath == "" {
				mediaNeedingPosters = append(mediaNeedingPosters, media)
			} else {
				// Update database with found poster path
				media.PosterPath = posterPath
				s.GetMediaService().UpdateMedia(&media)
				log.Printf("✅ Found existing poster for %s: %s", media.Title, posterPath)
			}
		}
	}

	if len(mediaNeedingPosters) == 0 {
		progress.LogWithProgress("✅ All media already have posters!")
		return nil
	}

	progress.LogWithProgress(fmt.Sprintf("🎨 Found %d media items needing posters, starting downloads...", len(mediaNeedingPosters)))

	// Download posters in batches to avoid overwhelming TMDB API
	batchSize := 5 // Small batch size to respect API limits
	successful := 0
	failed := 0

	for i := 0; i < len(mediaNeedingPosters); i += batchSize {
		end := i + batchSize
		if end > len(mediaNeedingPosters) {
			end = len(mediaNeedingPosters)
		}

		batch := mediaNeedingPosters[i:end]
		batchNum := (i / batchSize) + 1
		totalBatches := (len(mediaNeedingPosters) + batchSize - 1) / batchSize

		progress.UpdateOperation(fmt.Sprintf("Downloading poster batch %d/%d (%d-%d of %d)",
			batchNum, totalBatches, i+1, end, len(mediaNeedingPosters)))

		// Process batch sequentially to respect API rate limits
		for _, media := range batch {
			progress.UpdateOperation(fmt.Sprintf("Downloading poster for: %s", media.Title))

			if posterPath, err := s.GetPosterService().DownloadPosterWithPath(media.Title, media.ID); err != nil {
				log.Printf("❌ Failed to download poster for %s: %v", media.Title, err)
				failed++
			} else if posterPath != "" {
				// Update database with poster path
				media.PosterPath = posterPath
				if updateErr := s.GetMediaService().UpdateMedia(&media); updateErr != nil {
					log.Printf("⚠️ Failed to update media with poster path: %v", updateErr)
				} else {
					successful++
					log.Printf("✅ Downloaded and saved poster for: %s", media.Title)
				}
			}

			// Small delay between downloads to respect API rate limits
			time.Sleep(1 * time.Second)
		}

		// Longer delay between batches
		if end < len(mediaNeedingPosters) {
			progress.LogWithProgress(fmt.Sprintf("⏸️ Batch %d completed, waiting 5 seconds before next batch...", batchNum))
			time.Sleep(5 * time.Second)
		}
	}

	progress.LogWithProgress(fmt.Sprintf("✅ Poster download completed: %d successful, %d failed out of %d total",
		successful, failed, len(mediaNeedingPosters)))

	return nil
}

// logScanResults logs the final scan statistics
func (s *MediaScanner) logScanResults() {
	stats := s.GetScanStats()
	log.Printf("✅ Media scan completed in %v", stats.ScanDuration)
	log.Printf("📊 Scan Statistics:")
	log.Printf("   📁 Total files discovered: %d", stats.TotalFiles)
	log.Printf("   ✅ Successfully processed: %d", stats.ProcessedFiles)
	log.Printf("   ⏭️ Skipped (unchanged): %d", stats.SkippedFiles)
	log.Printf("   ❌ Errors: %d", stats.ErrorFiles)
	log.Printf("   🆕 New files added: %d", stats.NewFiles)
	log.Printf("   🔄 Files updated: %d", stats.UpdatedFiles)

	if stats.TotalFiles > 0 {
		successRate := float64(stats.ProcessedFiles) / float64(stats.TotalFiles) * 100
		log.Printf("   📈 Success rate: %.1f%%", successRate)
	}
}

// IncrementalScan performs a lightning-fast scan that only checks for new/modified files
// IncrementalScan is tracked in Settings > Scanner.
func (s *MediaScanner) IncrementalScan() error {
	return Mon.Run("Incremental scan", s.incrementalScanImpl)
}

func (s *MediaScanner) incrementalScanImpl() error {
	log.Printf("⚡ Starting superfast incremental media scan...")

	// Load last scan time from cache or database
	s.loadLastScanTime()

	s.beginScan()
	defer s.endScan()

	// Every library folder, junk folders left out. A file counts as new when
	// it changed since the last scan or the library doesn't know it yet (a
	// copy or move keeps the old modification time).
	var newFiles []FileInfo
	err := s.walkLibrary(func(path string, info os.FileInfo, isVideo, isSubtitle bool) {
		changed := info.ModTime().After(s.GetLastScanTime())
		if !changed && isVideo {
			if _, known := s.knownFileAt(path); !known {
				changed = true
			}
		}
		if changed {
			newFiles = append(newFiles, FileInfo{Path: path, Info: info, IsVideo: isVideo, IsSubtitle: isSubtitle})
		}
	})

	if err != nil {
		return err
	}

	if len(newFiles) == 0 {
		log.Printf("✅ No new files found since last scan")
		return nil
	}

	log.Printf("🆕 Found %d new/modified files", len(newFiles))

	// Process new files with optimized pipeline
	s.SetTotalFiles(len(newFiles))
	s.SetStartTime(time.Now())

	if err := s.processFilesSequential(newFiles); err != nil {
		log.Printf("⚠️ Some files failed to process: %v", err)
	}

	// Update last scan time
	s.SetLastScanTime(time.Now())
	s.saveLastScanTime()

	stats := s.GetScanStats()
	s.SetScanDuration(time.Since(stats.StartTime))
	s.logScanResults()

	return nil
}

// SuperfastScan performs the fastest possible scan with minimal processing
// SuperfastScan is tracked in Settings > Scanner.
func (s *MediaScanner) SuperfastScan() error {
	return Mon.Run("Superfast scan", s.superfastScanImpl)
}

func (s *MediaScanner) superfastScanImpl() error {
	s.SetStartTime(time.Now())
	s.beginScan()
	defer s.endScan()
	log.Printf("🚀 Starting superfast media library scan at: %s", s.GetMediaPath())

	// Phase 1: Lightning-fast file discovery
	log.Printf("⚡ Phase 1: Lightning-fast file discovery...")
	files, err := s.superfastDiscoverFiles()
	if err != nil {
		return fmt.Errorf("superfast file discovery failed: %v", err)
	}

	s.SetTotalFiles(len(files))
	stats := s.GetScanStats()
	log.Printf("📊 Discovered %d files in record time", stats.TotalFiles)

	// Phase 2: Parallel processing with maximum workers
	originalWorkers := s.GetMaxWorkers()
	s.SetMaxWorkersValue(16) // Use maximum workers for superfast scan

	log.Printf("🔥 Phase 2: Processing files sequentially...")
	if err := s.processFilesSequential(files); err != nil {
		log.Printf("⚠️ Some files failed to process: %v", err)
	}

	s.SetMaxWorkersValue(originalWorkers) // Restore original worker count

	// Phase 3: Results
	finalStats := s.GetScanStats()
	s.SetScanDuration(time.Since(finalStats.StartTime))
	s.logScanResults()

	return nil
}

// needsMetadataUpdate: the entry misses something a scan can still fill in.
// The file probe fills the technical fields. TMDB is only asked again for a
// title it hasn't matched yet (a matched title with no cast listed on TMDB
// used to be re-probed on every retry and never changed), and episodes
// take their story and people from the show and episode lookups, so a
// missing cast or director on an episode is not a gap.
func (s *MediaScanner) needsMetadataUpdate(media *models.Media) bool {
	if media.Title == "" || media.Duration == 0 || media.Resolution == "" || media.Codec == "" {
		return true
	}
	if media.Type == "episode" || media.SeriesID != nil {
		return media.EpisodeTitle == "" && media.SeriesID != nil
	}
	if media.TMDBID > 0 {
		return false
	}
	return media.Description == "" ||
		media.Year == 0 ||
		len(media.Cast) == 0 ||
		len(media.Director) == 0
}

// ProcessSingleFile processes a single media file (used by file watcher)
// This method includes poster download for new media files
func (s *MediaScanner) ProcessSingleFile(path string, info os.FileInfo) error {
	log.Printf("🎬 File watcher processing single file: %s", filepath.Base(path))

	// Check if it's a video file
	if s.isVideoFile(path) {
		// Check if this media already exists in database
		existingMedia, err := s.GetMediaService().GetMediaByPath(path)
		if err != nil {
			log.Printf("⚠️ Error checking existing media for %s: %v", path, err)
		}

		isNewMedia := existingMedia == nil

		// Process the video file with poster download for new media
		err = s.processVideoFileWithPosterDownload(path, info, isNewMedia)
		if err != nil {
			log.Printf("❌ Failed to process video file %s: %v", path, err)
			return err
		}

		if isNewMedia {
			log.Printf("✅ Successfully processed new media file with poster download: %s", filepath.Base(path))
		} else {
			log.Printf("✅ Successfully updated existing media file: %s", filepath.Base(path))
		}

		return nil
	}

	// Check if it's a subtitle file
	if s.isSubtitleFile(path) {
		return s.processSubtitleFile(path)
	}

	log.Printf("⏭️ Skipping non-media file: %s", path)
	return nil
}

// BatchScanMediaLibrary performs an optimized batch scan of the media library
func (s *MediaScanner) BatchScanMediaLibrary() error {
	return s.BatchScanMediaLibraryWithProgress()
}

// BatchScanMediaLibraryWithProgress performs an optimized batch scan with progress display
func (s *MediaScanner) BatchScanMediaLibraryWithProgress() error {
	// Create and start progress tracker
	progress := NewProgressTracker()
	progress.Start()
	defer progress.Stop()

	s.SetStartTime(time.Now())
	progress.LogWithProgress("🚀 Starting batch-optimized media library scan at: " + strings.Join(s.libraryWalkRoots(), ", "))
	s.beginScan()
	defer s.endScan()

	// Resource monitoring setup
	progress.LogWithProgress(fmt.Sprintf("🔧 Resource limits: Max goroutines=%d, Active=%d", s.maxGoroutines, s.getActiveGoroutines()))

	// Phase 1: File discovery with resource limits
	progress.UpdatePhase("⚡ Phase 1: Discovering media files...")
	progress.LogWithProgress("🔍 Scanning directories for media files...")
	files, err := s.discoverFiles()
	if err != nil {
		progress.LogWithProgress(fmt.Sprintf("❌ File discovery failed: %v", err))
		return fmt.Errorf("file discovery failed: %v", err)
	}

	s.SetTotalFiles(len(files))
	progress.SetTotalFiles(len(files))
	progress.LogWithProgress(fmt.Sprintf("📁 Discovered %d media files", len(files)))

	// Phase 2: Process files in optimized batches
	progress.UpdatePhase("🔥 Phase 2: Processing files in optimized batches...")
	if err := s.processFilesBatchWithProgress(files, progress); err != nil {
		progress.LogWithProgress(fmt.Sprintf("⚠️ Some files failed to process: %v", err))
	}

	// Phase 3: Wait for background goroutines to complete with timeout
	progress.UpdatePhase("⏳ Phase 3: Waiting for background operations to complete...")
	progress.LogWithProgress("⏳ Finalizing background operations...")
	s.waitForBackgroundOperations(30 * time.Second)

	// Phase 4: Comprehensive sync validation
	progress.UpdatePhase("🔍 Phase 4: Validating complete sync...")
	progress.LogWithProgress("🔍 Performing comprehensive sync validation...")
	// The files found in phase 1 (walking the drives again found the same).
	var videoPaths []string
	for _, f := range files {
		if f.IsVideo {
			videoPaths = append(videoPaths, f.Path)
		}
	}
	if err := s.validateSyncWith(progress, videoPaths); err != nil {
		progress.LogWithProgress(fmt.Sprintf("⚠️ Sync validation found issues: %v", err))
	}

	// Phase 5: Results
	progress.UpdatePhase("✅ Phase 5: Scan completed!")
	finalStats := s.GetScanStats()
	s.SetScanDuration(time.Since(finalStats.StartTime))
	s.logScanResultsWithProgress(progress)

	progress.LogWithProgress(fmt.Sprintf("🔧 Final resource usage: Active goroutines=%d", s.getActiveGoroutines()))
	return nil
}

// validateCompleteSyncWithProgress ensures all filesystem media files are in database
func (s *MediaScanner) validateCompleteSyncWithProgress(progress *ProgressTracker) error {
	progress.UpdateOperation("📁 Discovering all video files in storage...")
	allFiles, err := s.discoverAllVideoFiles()
	if err != nil {
		return fmt.Errorf("failed to discover video files: %v", err)
	}
	return s.validateSyncWith(progress, allFiles)
}

// validateSyncWith checks the video files on the drives (allFiles) against
// the library: files this scan has not handled yet and the library doesn't
// know are added. Files removed from the library on purpose stay removed.
func (s *MediaScanner) validateSyncWith(progress *ProgressTracker, allFiles []string) error {
	progress.LogWithProgress("🔍 Starting comprehensive filesystem-database sync validation...")
	progress.LogWithProgress(fmt.Sprintf("📁 Found %d video files in storage", len(allFiles)))

	// Step 2: What the library has (one light query when available).
	progress.UpdateOperation("📊 Loading all media from database...")
	var allMedia []models.Media
	if idx := s.index(); idx != nil {
		s.known.mu.Lock()
		for p, k := range idx.byPath {
			if !k.deleted {
				allMedia = append(allMedia, models.Media{ID: k.id, FilePath: p})
			}
		}
		s.known.mu.Unlock()
	} else {
		var err error
		if allMedia, err = s.getAllMediaFromDatabase(); err != nil {
			return fmt.Errorf("failed to load media from database: %v", err)
		}
	}
	progress.LogWithProgress(fmt.Sprintf("📊 Found %d media entries in database", len(allMedia)))

	// Step 3: Create maps for efficient lookup
	dbPaths := make(map[string]*models.Media)
	for i := range allMedia {
		dbPaths[allMedia[i].FilePath] = &allMedia[i]
	}

	// Step 4: Check each filesystem file against database
	var missingFiles []string
	var processedCount int

	for _, filePath := range allFiles {
		processedCount++
		if processedCount%100 == 0 {
			progress.UpdateOperation(fmt.Sprintf("Validating files... (%d/%d)", processedCount, len(allFiles)))
		}

		if _, exists := dbPaths[filePath]; exists || s.wasAttempted(filePath) {
			continue
		}
		if k, known := s.knownFileAt(filePath); known && k.deleted {
			continue // removed from the library on purpose
		}
		missingFiles = append(missingFiles, filePath)
	}

	// Step 5: Process any missing files
	if len(missingFiles) > 0 {
		progress.LogWithProgress(fmt.Sprintf("⚠️ Found %d files missing from database, processing them now...", len(missingFiles)))

		for i, filePath := range missingFiles {
			progress.UpdateOperation(fmt.Sprintf("Processing missing file %d/%d: %s", i+1, len(missingFiles), filepath.Base(filePath)))

			// Get file info
			fileInfo, err := os.Stat(filePath)
			if err != nil {
				progress.LogWithProgress(fmt.Sprintf("❌ Cannot access file: %s - %v", filePath, err))
				continue
			}

			// Process the missing file
			if err := s.processVideoFile(filePath, fileInfo); err != nil {
				progress.LogWithProgress(fmt.Sprintf("❌ Failed to process missing file: %s - %v", filePath, err))
			} else {
				progress.LogWithProgress(fmt.Sprintf("✅ Successfully added missing file: %s", filepath.Base(filePath)))
			}
		}
	} else {
		progress.LogWithProgress("✅ All filesystem video files are present in database")
	}

	// Step 6: Check for orphaned database entries (files that no longer exist)
	progress.UpdateOperation("🧹 Checking for orphaned database entries...")
	fileSet := make(map[string]bool)
	for _, filePath := range allFiles {
		fileSet[filePath] = true
	}

	var orphanedMedia []models.Media
	for _, media := range allMedia {
		if !fileSet[media.FilePath] {
			orphanedMedia = append(orphanedMedia, media)
		}
	}

	if len(orphanedMedia) > 0 {
		progress.LogWithProgress(fmt.Sprintf("⚠️ Found %d orphaned database entries (files no longer exist)", len(orphanedMedia)))
		for i, media := range orphanedMedia {
			if i == 20 {
				progress.LogWithProgress(fmt.Sprintf("🗑️ ... and %d more", len(orphanedMedia)-20))
				break
			}
			progress.LogWithProgress(fmt.Sprintf("🗑️ Orphaned: %s (ID: %d) - File: %s", media.Title, media.ID, media.FilePath))
		}
	} else {
		progress.LogWithProgress("✅ No orphaned database entries found")
	}

	// Step 7: Summary
	totalFiles := len(allFiles)
	totalDB := len(allMedia)
	missing := len(missingFiles)
	orphaned := len(orphanedMedia)

	progress.LogWithProgress("📊 Sync Validation Summary:")
	progress.LogWithProgress(fmt.Sprintf("   📁 Files in storage: %d", totalFiles))
	progress.LogWithProgress(fmt.Sprintf("   📊 Entries in database: %d", totalDB))
	progress.LogWithProgress(fmt.Sprintf("   ➕ Missing from DB (now added): %d", missing))
	progress.LogWithProgress(fmt.Sprintf("   🗑️ Orphaned in DB: %d", orphaned))

	if missing == 0 && orphaned == 0 {
		progress.LogWithProgress("✅ Perfect sync: All storage files are in database, no orphaned entries")
	} else if missing > 0 && orphaned == 0 {
		progress.LogWithProgress(fmt.Sprintf("✅ Sync completed: Added %d missing files to database", missing))
	} else {
		progress.LogWithProgress(fmt.Sprintf("⚠️ Sync issues: %d missing files processed, %d orphaned entries found", missing, orphaned))
	}

	return nil
}
