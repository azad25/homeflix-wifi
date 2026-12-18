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

// SyncDatabaseWithStorageWithProgress performs database sync with progress updates
func (s *MediaScanner) SyncDatabaseWithStorageWithProgress(progress *ProgressTracker) error {
	progress.LogWithProgress("🔄 Starting comprehensive database-storage sync...")
	s.SetStartTime(time.Now())
	// Walk the drives once; moved files are looked up in that list.
	s.beginTreeScan()
	defer s.endScan()

	// Phase 0: Detect drive changes
	progress.UpdateOperation("🔍 Detecting drive changes and resolving paths...")
	if err := s.DetectDriveChanges(); err != nil {
		progress.LogWithProgress(fmt.Sprintf("⚠️ Warning: Drive change detection failed: %v", err))
	}

	// Get all media from database
	progress.UpdateOperation("📊 Loading media database...")
	allMedia, err := s.getAllMediaFromDatabase()
	if err != nil {
		progress.LogWithProgress(fmt.Sprintf("❌ Failed to load media database: %v", err))
		return fmt.Errorf("failed to load media database: %v", err)
	}

	progress.LogWithProgress(fmt.Sprintf("📁 Found %d media entries in database", len(allMedia)))
	progress.SetTotalFiles(len(allMedia))

	// Process each media entry with progress updates
	var validMedia, invalidMedia, updatedMedia []models.Media
	for i, media := range allMedia {
		progress.UpdateOperation(fmt.Sprintf("Validating: %s", media.Title))
		progress.UpdateGoroutines(int(s.getActiveGoroutines()))

		result := s.syncSingleMediaEntry(&media)
		switch result.Status {
		case "valid":
			validMedia = append(validMedia, media)
			progress.IncrementProcessed()
		case "invalid":
			invalidMedia = append(invalidMedia, media)
			progress.IncrementError()
		case "updated":
			updatedMedia = append(updatedMedia, media)
			progress.IncrementProcessed()
		}

		if (i+1)%10 == 0 {
			progress.LogWithProgress(fmt.Sprintf("📊 Progress: %d/%d entries processed", i+1, len(allMedia)))
		}
	}

	// Find orphaned files
	progress.UpdateOperation("🔍 Finding orphaned files...")
	orphanedFiles, err := s.findOrphanedFiles(allMedia)
	if err != nil {
		progress.LogWithProgress(fmt.Sprintf("⚠️ Warning: Failed to find orphaned files: %v", err))
	} else {
		progress.LogWithProgress(fmt.Sprintf("🆕 Found %d orphaned files", len(orphanedFiles)))
	}

	// Remove invalid entries
	progress.UpdateOperation("🗑️ Removing invalid entries...")
	for _, media := range invalidMedia {
		if err := s.handleInvalidMediaEntry(&media); err != nil {
			progress.LogWithProgress(fmt.Sprintf("⚠️ Warning: Failed to handle invalid media entry %d: %v", media.ID, err))
		}
	}

	// Regenerate assets
	progress.UpdateOperation("🎨 Regenerating assets...")
	s.regenerateAllAssets(append(validMedia, updatedMedia...))

	// Final statistics
	stats := s.GetScanStats()
	s.SetScanDuration(time.Since(stats.StartTime))
	s.logSyncResultsWithProgress(progress, len(allMedia), len(validMedia), len(invalidMedia), len(updatedMedia), len(orphanedFiles))

	progress.LogWithProgress(fmt.Sprintf("🔄 Database sync completed - %d invalid entries removed", len(invalidMedia)))
	return nil
}

// logSyncResultsWithProgress logs sync results using progress tracker
func (s *MediaScanner) logSyncResultsWithProgress(progress *ProgressTracker, total, valid, invalid, updated, orphaned int) {
	scanStats := s.GetScanStats()
	progress.LogWithProgress(fmt.Sprintf("✅ Database-Storage sync completed in %v", scanStats.ScanDuration))
	progress.LogWithProgress("📊 Sync Statistics:")
	progress.LogWithProgress(fmt.Sprintf("   📁 Total database entries: %d", total))
	progress.LogWithProgress(fmt.Sprintf("   ✅ Valid entries: %d", valid))
	progress.LogWithProgress(fmt.Sprintf("   ❌ Invalid entries: %d", invalid))
	progress.LogWithProgress(fmt.Sprintf("   🔄 Updated entries: %d", updated))
	progress.LogWithProgress(fmt.Sprintf("   🆕 Orphaned files found: %d", orphaned))
	progress.LogWithProgress(fmt.Sprintf("   ✅ Successfully processed: %d", scanStats.ProcessedFiles))
	progress.LogWithProgress(fmt.Sprintf("   ❌ Errors: %d", scanStats.ErrorFiles))

	if total > 0 {
		syncRate := float64(valid+updated) / float64(total) * 100
		progress.LogWithProgress(fmt.Sprintf("   📈 Sync success rate: %.1f%%", syncRate))
	}
}

// CleanupInvalidEntries removes database entries for media files that no longer exist
// CleanupInvalidEntries is tracked in Settings > Scanner.
func (s *MediaScanner) CleanupInvalidEntries() error {
	return Mon.Run("Database cleanup", s.cleanupInvalidEntriesImpl)
}

func (s *MediaScanner) cleanupInvalidEntriesImpl() error {
	return s.CleanupInvalidEntriesWithProgress()
}

// CleanupInvalidEntriesWithProgress removes database entries with progress display
func (s *MediaScanner) CleanupInvalidEntriesWithProgress() error {
	// Create and start progress tracker
	progress := NewProgressTracker()
	progress.Start()
	defer progress.Stop()

	progress.LogWithProgress("🧹 Starting cleanup of invalid database entries...")
	// Note: Using core scanner's stats tracking
	stats := s.GetScanStats()

	// Get all media from database
	allMedia, err := s.getAllMediaFromDatabase()
	if err != nil {
		return fmt.Errorf("failed to retrieve media from database: %v", err)
	}

	progress.LogWithProgress(fmt.Sprintf("📊 Found %d media entries in database", len(allMedia)))
	progress.SetTotalFiles(len(allMedia))

	var invalidMedia []models.Media
	var validCount int

	// Check each database entry against file system
	for _, media := range allMedia {
		progress.UpdateOperation(fmt.Sprintf("Checking: %s", media.Title))
		if _, err := os.Stat(media.FilePath); os.IsNotExist(err) {
			progress.LogWithProgress(fmt.Sprintf("❌ File not found: %s (ID: %d, Title: %s)", media.FilePath, media.ID, media.Title))
			invalidMedia = append(invalidMedia, media)
			progress.IncrementError()
		} else {
			validCount++
			progress.IncrementProcessed()
		}
	}

	progress.LogWithProgress(fmt.Sprintf("📊 Found %d invalid entries and %d valid entries", len(invalidMedia), validCount))

	// Remove invalid entries
	var deletedCount int
	for _, media := range invalidMedia {
		if err := s.handleInvalidMediaEntry(&media); err != nil {
			progress.LogWithProgress(fmt.Sprintf("⚠️ Warning: Failed to delete invalid media entry %d: %v", media.ID, err))
		} else {
			deletedCount++
		}
	}

	stats = s.GetScanStats()
	s.SetScanDuration(time.Since(stats.StartTime))
	progress.LogWithProgress("✅ Cleanup completed")
	progress.LogWithProgress("📊 Cleanup Statistics:")
	progress.LogWithProgress(fmt.Sprintf("   📁 Total entries checked: %d", len(allMedia)))
	progress.LogWithProgress(fmt.Sprintf("   ✅ Valid entries: %d", validCount))
	progress.LogWithProgress(fmt.Sprintf("   🗑️ Invalid entries found: %d", len(invalidMedia)))
	progress.LogWithProgress(fmt.Sprintf("   ✅ Successfully deleted: %d", deletedCount))
	progress.LogWithProgress(fmt.Sprintf("   ❌ Failed to delete: %d", len(invalidMedia)-deletedCount))

	return nil
}

// SyncDatabaseWithStorage performs a comprehensive sync between database and file storage
// This ensures all existing media entries are properly synced and assets are regenerated
// SyncDatabaseWithStorage is tracked in Settings > Scanner.
func (s *MediaScanner) SyncDatabaseWithStorage() error {
	return Mon.Run("Library sync", s.syncDatabaseWithStorageImpl)
}

func (s *MediaScanner) syncDatabaseWithStorageImpl() error {
	s.SetStartTime(time.Now())
	s.beginTreeScan()
	defer s.endScan()
	log.Printf("🔄 Starting comprehensive database-storage sync...")

	// Phase 0: Detect drive changes and attempt smart path resolution
	log.Printf("� Phasse 0: Detecting drive changes and resolving paths...")
	if err := s.DetectDriveChanges(); err != nil {
		log.Printf("⚠️ Warning: Drive change detection failed: %v", err)
	}

	// Additional smart path resolution
	if err := s.SmartPathResolution(); err != nil {
		log.Printf("⚠️ Warning: Smart path resolution failed: %v", err)
	}

	// Phase 1: Get all media from database (refresh after path resolution)
	log.Printf("📊 Phase 1: Retrieving all media from database...")
	allMedia, err := s.getAllMediaFromDatabase()
	if err != nil {
		return fmt.Errorf("failed to retrieve media from database: %v", err)
	}

	log.Printf("📊 Found %d media entries in database", len(allMedia))

	// Phase 2: Check each database entry against file system
	log.Printf("🔍 Phase 2: Validating database entries against file system...")
	var validMedia, invalidMedia, updatedMedia []models.Media

	for _, media := range allMedia {
		syncResult := s.syncSingleMediaEntry(&media)

		switch syncResult.Status {
		case "valid":
			validMedia = append(validMedia, media)
		case "invalid":
			invalidMedia = append(invalidMedia, media)
		case "updated":
			updatedMedia = append(updatedMedia, media)
		}
	}

	// Phase 3: Discover orphaned files (files not in database)
	log.Printf("🔍 Phase 3: Discovering orphaned files...")
	orphanedFiles, err := s.findOrphanedFiles(allMedia)
	if err != nil {
		log.Printf("⚠️ Warning: Failed to find orphaned files: %v", err)
	} else {
		log.Printf("📊 Found %d orphaned files", len(orphanedFiles))
	}

	// Phase 4: Process orphaned files
	if len(orphanedFiles) > 0 {
		log.Printf("🆕 Phase 4: Processing orphaned files...")
		for _, fileInfo := range orphanedFiles {
			if err := s.processVideoFileOptimized(fileInfo.Path, fileInfo.Info); err != nil {
				log.Printf("❌ Failed to process orphaned file %s: %v", fileInfo.Path, err)
				s.IncrementErrorFiles()
			} else {
				s.IncrementProcessedFiles()
				s.IncrementNewFiles()
			}
		}
	}

	// Phase 5: Clean up invalid entries (be more conservative)
	log.Printf("🧹 Phase 5: Handling invalid entries...")
	for _, media := range invalidMedia {
		if err := s.handleInvalidMediaEntry(&media); err != nil {
			log.Printf("⚠️ Warning: Failed to handle invalid media entry %d: %v", media.ID, err)
		}
	}

	// Phase 6: Force regenerate assets for all valid media
	log.Printf("🎨 Phase 6: Regenerating assets for all media...")
	s.regenerateAllAssets(append(validMedia, updatedMedia...))

	// Final statistics
	stats := s.GetScanStats()
	s.SetScanDuration(time.Since(stats.StartTime))
	s.logSyncResults(len(allMedia), len(validMedia), len(invalidMedia), len(updatedMedia), len(orphanedFiles))

	log.Printf("🔄 Database sync completed - %d invalid entries removed from database", len(invalidMedia))

	return nil
}

// MediaSyncResult represents the result of syncing a single media entry
type MediaSyncResult struct {
	Status      string // "valid", "invalid", "updated"
	NeedsUpdate bool
	Issues      []string
}

// syncSingleMediaEntry checks and syncs a single media entry
func (s *MediaScanner) syncSingleMediaEntry(media *models.Media) *MediaSyncResult {
	result := &MediaSyncResult{Status: "valid", Issues: []string{}}

	// Check if file exists
	if _, err := os.Stat(media.FilePath); os.IsNotExist(err) {
		log.Printf("🔍 File not found at stored path: %s (ID: %d)", media.FilePath, media.ID)

		// Try multiple strategies to find the file
		filename := filepath.Base(media.FilePath)
		var newPath string

		// Strategy 1: Smart path resolution (preserves directory structure)
		newPath = s.findFileInCurrentStorage(filename, media.FilePath)

		// Strategy 2: Fallback to simple filename search
		if newPath == "" {
			newPath = s.findFileInStorage(filename)
		}

		// Strategy 3: Try to find by title if filename search fails
		if newPath == "" && media.Title != "" {
			// Search for files with similar titles
			if foundMedia := s.findMediaFileByTitle(media.Title); foundMedia != "" {
				newPath = foundMedia
			}
		}

		if newPath == "" {
			// Mark as invalid but don't delete immediately
			result.Status = "invalid"
			result.Issues = append(result.Issues, "File not found in storage after exhaustive search")
			log.Printf("❌ File not found after exhaustive search: %s (ID: %d, Title: %s)", media.FilePath, media.ID, media.Title)
			return result
		}

		// File found at different location, update path
		log.Printf("✅ File relocated from %s to %s (ID: %d)", media.FilePath, newPath, media.ID)
		media.FilePath = newPath
		result.Status = "updated"
		result.NeedsUpdate = true
		result.Issues = append(result.Issues, fmt.Sprintf("Path resolved: %s", newPath))
	}

	// Get file info for size check
	fileInfo, err := os.Stat(media.FilePath)
	if err != nil {
		result.Status = "invalid"
		result.Issues = append(result.Issues, fmt.Sprintf("Cannot access file: %v", err))
		return result
	}

	// Check if file size changed (allow small variations for filesystem differences)
	sizeDiff := media.FileSize - fileInfo.Size()
	if sizeDiff < 0 {
		sizeDiff = -sizeDiff
	}

	// Only update if size difference is significant (more than 1KB)
	if sizeDiff > 1024 {
		log.Printf("📏 File size changed for %s: %d -> %d (diff: %d bytes)", media.Title, media.FileSize, fileInfo.Size(), sizeDiff)
		media.FileSize = fileInfo.Size()
		result.NeedsUpdate = true
		result.Issues = append(result.Issues, "File size updated")
	}

	// Check title quality
	if s.needsTitleFix(media, media.FilePath, &MediaSearchResult{TitleMismatch: s.titleLooksLikeFilename(media.Title)}) {
		log.Printf("🏷️ Title needs fixing for: %s", media.Title)

		// Extract new title from current path
		metadata := s.extractMetadataWithCache(media.FilePath)
		oldTitle := media.Title

		// Only update title if the new one is significantly better
		if metadata.Title != "" && len(metadata.Title) > 2 && !s.titleLooksLikeFilename(metadata.Title) {
			media.Title = metadata.Title
			media.Type = metadata.Type

			log.Printf("🏷️ Title updated from '%s' to '%s'", oldTitle, media.Title)
			result.NeedsUpdate = true
			result.Issues = append(result.Issues, "Title updated")
		}
	}

	// Check metadata completeness
	if s.needsMetadataUpdate(media) {
		log.Printf("📝 Metadata incomplete for: %s", media.Title)
		result.NeedsUpdate = true
		result.Issues = append(result.Issues, "Metadata incomplete")
	}

	// Update database if needed
	if result.NeedsUpdate {
		if err := s.GetMediaService().UpdateMedia(media); err != nil {
			log.Printf("❌ Failed to update media %s: %v", media.Title, err)
			result.Issues = append(result.Issues, fmt.Sprintf("Database update failed: %v", err))
		} else {
			log.Printf("✅ Updated media: %s", media.Title)
			if result.Status == "valid" {
				result.Status = "updated"
			}
		}
	}

	return result
}

// getAllMediaFromDatabase retrieves all media entries from the database
func (s *MediaScanner) getAllMediaFromDatabase() ([]models.Media, error) {
	return s.GetMediaService().GetAllMedia()
}

// findFileInStorage searches for a file by name in the media storage
func (s *MediaScanner) findFileInStorage(filename string) string {
	var foundPath string

	if s.useTreeSnapshot() {
		if paths := s.treeSnapshot().byName[filename]; len(paths) > 0 {
			return paths[0]
		}
		return ""
	}

	// Walk through the media path to find the file
	filepath.Walk(s.GetMediaPath(), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}

		if !info.IsDir() && filepath.Base(path) == filename {
			// Verify it's a video file
			if s.isVideoFile(path) {
				foundPath = path
				return filepath.SkipDir // Stop searching once found
			}
		}

		return nil
	})

	return foundPath
}

// findOrphanedFiles finds video files in storage that aren't in the database
func (s *MediaScanner) findOrphanedFiles(existingMedia []models.Media) ([]FileInfo, error) {
	// Create a map of existing file paths for quick lookup
	existingPaths := make(map[string]bool)
	for _, media := range existingMedia {
		existingPaths[media.FilePath] = true
	}

	// Discover all video files in storage
	allFiles, err := s.discoverFiles()
	if err != nil {
		return nil, err
	}

	// Filter out files that are already in database
	var orphanedFiles []FileInfo
	for _, file := range allFiles {
		if file.IsVideo && !existingPaths[file.Path] {
			orphanedFiles = append(orphanedFiles, file)
		}
	}

	return orphanedFiles, nil
}

// handleInvalidMediaEntry handles media entries that no longer have corresponding files
func (s *MediaScanner) handleInvalidMediaEntry(media *models.Media) error {
	log.Printf("🗑️ Handling invalid media entry: %s (ID: %d)", media.Title, media.ID)

	// Delete the entry since the file no longer exists
	if err := s.GetMediaService().DeleteMedia(media.ID); err != nil {
		log.Printf("❌ Failed to delete invalid media entry %d (%s): %v", media.ID, media.Title, err)
		return err
	}

	log.Printf("✅ Successfully removed invalid media entry: %s (ID: %d)", media.Title, media.ID)
	return nil
}

// DetectDriveChanges detects if media files have been moved to different drives/paths
func (s *MediaScanner) DetectDriveChanges() error {
	log.Printf("🔍 Detecting drive changes and path updates...")

	// Get all media from database
	allMedia, err := s.getAllMediaFromDatabase()
	if err != nil {
		return fmt.Errorf("failed to get media from database: %v", err)
	}

	var updatedCount int
	var notFoundCount int

	for _, media := range allMedia {
		// Check if file exists at stored path
		if _, err := os.Stat(media.FilePath); os.IsNotExist(err) {
			// Try to find the file in current media path
			filename := filepath.Base(media.FilePath)
			newPath := s.findFileInCurrentStorage(filename, media.FilePath)

			if newPath != "" {
				log.Printf("📁 Drive change detected: %s -> %s", media.FilePath, newPath)

				// Update the path in database
				media.FilePath = newPath
				media.FileSize = 0 // Reset file size to force re-scanning
				if updateErr := s.GetMediaService().UpdateMedia(&media); updateErr != nil {
					log.Printf("❌ Failed to update path for media %d: %v", media.ID, updateErr)
				} else {
					updatedCount++
					log.Printf("✅ Updated path for: %s", media.Title)
				}
			} else {
				notFoundCount++
				log.Printf("❌ File not found in current storage: %s", filename)
			}
		}
	}

	log.Printf("📊 Drive change detection completed:")
	log.Printf("   ✅ Paths updated: %d", updatedCount)
	log.Printf("   ❌ Files not found: %d", notFoundCount)

	return nil
}

// SmartPathResolution performs intelligent path resolution for moved files
func (s *MediaScanner) SmartPathResolution() error {
	log.Printf("🧠 Starting smart path resolution...")

	// Get all media from database
	allMedia, err := s.getAllMediaFromDatabase()
	if err != nil {
		return fmt.Errorf("failed to get media from database: %v", err)
	}

	var resolvedCount int

	for _, media := range allMedia {
		// Skip if file already exists
		if _, err := os.Stat(media.FilePath); err == nil {
			continue
		}

		// Try multiple resolution strategies
		newPath := s.resolveMediaPath(&media)
		if newPath != "" && newPath != media.FilePath {
			log.Printf("🎯 Smart resolution: %s -> %s", media.FilePath, newPath)

			media.FilePath = newPath
			if updateErr := s.GetMediaService().UpdateMedia(&media); updateErr != nil {
				log.Printf("❌ Failed to update resolved path for media %d: %v", media.ID, updateErr)
			} else {
				resolvedCount++
				log.Printf("✅ Resolved path for: %s", media.Title)
			}
		}
	}

	log.Printf("📊 Smart path resolution completed: %d paths resolved", resolvedCount)
	return nil
}

// resolveMediaPath tries multiple strategies to resolve a media file's new path
func (s *MediaScanner) resolveMediaPath(media *models.Media) string {
	filename := filepath.Base(media.FilePath)

	// Strategy 1: Search by exact filename in current media path
	if newPath := s.findFileInCurrentStorage(filename, media.FilePath); newPath != "" {
		return newPath
	}

	// Strategy 2: Search by title similarity
	if media.Title != "" {
		if newPath := s.findMediaFileByTitle(media.Title); newPath != "" {
			return newPath
		}
	}

	// Strategy 3: Try common path transformations
	commonTransformations := []struct {
		from string
		to   string
	}{
		{"/media/azad/Movies1/", s.GetMediaPath() + "/"},
		{"/media/azad/Movies2/", s.GetMediaPath() + "/"},
		{"/media/azad/Movies3/", s.GetMediaPath() + "/"},
		{"/mnt/media/", s.GetMediaPath() + "/"},
		{"/mnt/usb/", s.GetMediaPath() + "/"},
		{"/home/media/", s.GetMediaPath() + "/"},
		{"/media/", s.GetMediaPath() + "/"},
		{"/Volumes/", s.GetMediaPath() + "/"},
	}

	for _, transform := range commonTransformations {
		if strings.HasPrefix(media.FilePath, transform.from) {
			newPath := strings.Replace(media.FilePath, transform.from, transform.to, 1)
			if _, err := os.Stat(newPath); err == nil {
				return newPath
			}
		}
	}

	return ""
}

// logSyncResults logs the final sync statistics
func (s *MediaScanner) logSyncResults(total, valid, invalid, updated, orphaned int) {
	scanStats := s.GetScanStats()
	log.Printf("✅ Database-Storage sync completed in %v", scanStats.ScanDuration)
	log.Printf("📊 Sync Statistics:")
	log.Printf("   📁 Total database entries: %d", total)
	log.Printf("   ✅ Valid entries: %d", valid)
	log.Printf("   ❌ Invalid entries: %d", invalid)
	log.Printf("   🔄 Updated entries: %d", updated)
	log.Printf("   🆕 Orphaned files found: %d", orphaned)
	log.Printf("   ✅ Successfully processed: %d", scanStats.ProcessedFiles)
	log.Printf("   ❌ Errors: %d", scanStats.ErrorFiles)

	if total > 0 {
		syncRate := float64(valid+updated) / float64(total) * 100
		log.Printf("   📈 Sync success rate: %.1f%%", syncRate)
	}
}
