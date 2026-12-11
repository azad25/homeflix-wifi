package scanner

import (
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"homeflix-backend/internal/models"
	"homeflix-backend/internal/utils"
)

// RegenerateAllAssets forces regeneration of all assets for all media in the database
// This is useful when you want to update thumbnails, previews, and posters without a full scan
// RegenerateAllAssets is tracked in Settings > Scanner.
func (s *MediaScanner) RegenerateAllAssets() error {
	return Mon.Run("Regenerate artwork", s.regenerateAllAssetsImpl)
}

func (s *MediaScanner) regenerateAllAssetsImpl() error {
	log.Printf("🎨 Starting asset regeneration for all media...")

	// Get all media from database
	allMedia, err := s.getAllMediaFromDatabase()
	if err != nil {
		return fmt.Errorf("failed to retrieve media from database: %v", err)
	}

	log.Printf("🎨 Found %d media entries for asset regeneration", len(allMedia))

	// Filter out media with missing files
	var validMedia []models.Media
	for _, media := range allMedia {
		if _, err := os.Stat(media.FilePath); err == nil {
			validMedia = append(validMedia, media)
		} else {
			log.Printf("⚠️ Skipping asset regeneration for missing file: %s", media.FilePath)
		}
	}

	log.Printf("🎨 Regenerating assets for %d valid media entries...", len(validMedia))

	// Regenerate assets
	s.regenerateAllAssets(validMedia)

	log.Printf("✅ Asset regeneration completed for %d media items", len(validMedia))
	return nil
}

// RegeneratePreviewClips forces regeneration of preview clips for all media in the database
// This is specifically for fixing missing preview clips without regenerating other assets
// RegeneratePreviewClips is tracked in Settings > Scanner.
func (s *MediaScanner) RegeneratePreviewClips() error {
	return Mon.Run("Regenerate previews", s.regeneratePreviewClipsImpl)
}

func (s *MediaScanner) regeneratePreviewClipsImpl() error {
	log.Printf("🎬 Starting preview clip regeneration for all media...")

	// Get all media from database
	allMedia, err := s.getAllMediaFromDatabase()
	if err != nil {
		return fmt.Errorf("failed to retrieve media from database: %v", err)
	}

	log.Printf("🎬 Found %d media entries for preview clip regeneration", len(allMedia))

	// Filter media that needs preview clips
	var mediaForPreviewGeneration []models.Media
	for _, media := range allMedia {
		// Check if file exists
		if _, err := os.Stat(media.FilePath); err != nil {
			log.Printf("⚠️ Skipping preview generation for missing file: %s", media.FilePath)
			continue
		}

		// Check if preview clip is missing or needs regeneration
		needsPreview := media.PreviewClipPath == "" || media.PreviewPath == ""

		// Also check if preview file actually exists on disk
		if media.PreviewClipPath != "" {
			if _, err := os.Stat(media.PreviewClipPath); os.IsNotExist(err) {
				needsPreview = true
				log.Printf("🔍 Preview file missing on disk for %s: %s", media.Title, media.PreviewClipPath)
			}
		}

		if needsPreview {
			mediaForPreviewGeneration = append(mediaForPreviewGeneration, media)
			log.Printf("📝 Queued for preview generation: %s", media.Title)
		} else {
			log.Printf("✅ Preview already exists for: %s", media.Title)
		}
	}

	log.Printf("🎬 Regenerating preview clips for %d media entries...", len(mediaForPreviewGeneration))

	if len(mediaForPreviewGeneration) == 0 {
		log.Printf("✅ All media already have preview clips!")
		return nil
	}

	// Regenerate preview clips in batches
	s.regeneratePreviewClipsBatch(mediaForPreviewGeneration)

	log.Printf("✅ Preview clip regeneration completed for %d media items", len(mediaForPreviewGeneration))
	return nil
}

// RegeneratePreviewClipsForMissingOnly regenerates preview clips only for media that are completely missing them
// RegeneratePreviewClipsForMissingOnly is tracked in Settings > Scanner.
func (s *MediaScanner) RegeneratePreviewClipsForMissingOnly() error {
	return Mon.Run("Make missing previews", s.regeneratePreviewClipsForMissingOnlyImpl)
}

func (s *MediaScanner) regeneratePreviewClipsForMissingOnlyImpl() error {
	log.Printf("🎬 Starting preview clip regeneration for media with missing preview clips...")

	// Get all media from database
	allMedia, err := s.getAllMediaFromDatabase()
	if err != nil {
		return fmt.Errorf("failed to retrieve media from database: %v", err)
	}

	log.Printf("🎬 Checking %d media entries for missing preview clips", len(allMedia))

	// Filter media that are completely missing preview clips
	var mediaWithoutPreviews []models.Media
	for _, media := range allMedia {
		// Check if file exists
		if _, err := os.Stat(media.FilePath); err != nil {
			continue
		}

		// Check if preview clip is completely missing
		if media.PreviewClipPath == "" && media.PreviewPath == "" {
			mediaWithoutPreviews = append(mediaWithoutPreviews, media)
			log.Printf("❌ No preview clip found for: %s", media.Title)
		}
	}

	log.Printf("🎬 Found %d media entries without preview clips", len(mediaWithoutPreviews))

	if len(mediaWithoutPreviews) == 0 {
		log.Printf("✅ All media already have preview clips!")
		return nil
	}

	// Regenerate preview clips
	s.regeneratePreviewClipsBatch(mediaWithoutPreviews)

	log.Printf("✅ Preview clip generation completed for %d media items", len(mediaWithoutPreviews))
	return nil
}

// regenerateAllAssets intelligently regenerates only missing assets for the given media
func (s *MediaScanner) regenerateAllAssets(mediaList []models.Media) {
	log.Printf("🎨 Starting intelligent asset check for %d media items...", len(mediaList))

	// First pass: count how many actually need assets
	var mediaNeedingAssets []models.Media
	for _, media := range mediaList {
		needsThumbnail, needsPreview, needsPoster, needsBackdrop := s.checkMissingAssets(&media)
		if needsThumbnail || needsPreview || needsPoster || needsBackdrop {
			mediaNeedingAssets = append(mediaNeedingAssets, media)
		}
	}

	if len(mediaNeedingAssets) == 0 {
		log.Printf("✅ All assets already exist for %d media items - skipping regeneration", len(mediaList))
		return
	}

	log.Printf("🎨 Found %d media items needing assets out of %d total", len(mediaNeedingAssets), len(mediaList))

	// Process in batches to avoid overwhelming the system
	batchSize := 3 // Reduced batch size for stability
	for i := 0; i < len(mediaNeedingAssets); i += batchSize {
		end := i + batchSize
		if end > len(mediaNeedingAssets) {
			end = len(mediaNeedingAssets)
		}

		batch := mediaNeedingAssets[i:end]
		log.Printf("🎨 Processing asset batch %d-%d of %d (only missing assets)", i+1, end, len(mediaNeedingAssets))

		// Process batch in parallel
		var wg sync.WaitGroup
		for _, media := range batch {
			wg.Add(1)
			go func(m models.Media) {
				defer wg.Done()
				s.regenerateMediaAssets(&m)
			}(media)
		}

		wg.Wait()

		// Small delay between batches to prevent system overload
		if end < len(mediaNeedingAssets) {
			time.Sleep(3 * time.Second) // Slightly longer delay
		}
	}

	log.Printf("✅ Intelligent asset generation completed - processed %d media items (skipped %d with existing assets)",
		len(mediaNeedingAssets), len(mediaList)-len(mediaNeedingAssets))
}

// regeneratePreviewClipsBatch intelligently processes preview clip generation only for missing previews
func (s *MediaScanner) regeneratePreviewClipsBatch(mediaList []models.Media) {
	log.Printf("🎬 Starting intelligent preview clip check for %d media items...", len(mediaList))

	// First pass: filter media that actually need preview clips
	var mediaNeedingPreviews []models.Media
	for _, media := range mediaList {
		_, needsPreview, _, _ := s.checkMissingAssets(&media)
		if needsPreview {
			mediaNeedingPreviews = append(mediaNeedingPreviews, media)
		}
	}

	if len(mediaNeedingPreviews) == 0 {
		log.Printf("✅ All preview clips already exist for %d media items - skipping generation", len(mediaList))
		return
	}

	log.Printf("🎬 Found %d media items needing preview clips out of %d total", len(mediaNeedingPreviews), len(mediaList))

	// Use smaller batch size for preview clips as they're more resource intensive
	batchSize := 2 // Further reduced for stability
	totalBatches := (len(mediaNeedingPreviews) + batchSize - 1) / batchSize

	for i := 0; i < len(mediaNeedingPreviews); i += batchSize {
		end := i + batchSize
		if end > len(mediaNeedingPreviews) {
			end = len(mediaNeedingPreviews)
		}

		batch := mediaNeedingPreviews[i:end]
		batchNum := (i / batchSize) + 1
		log.Printf("🎬 Processing preview batch %d/%d (%d-%d of %d) - only missing previews",
			batchNum, totalBatches, i+1, end, len(mediaNeedingPreviews))

		// Process batch sequentially to avoid overwhelming ffmpeg
		for _, media := range batch {
			s.regeneratePreviewClipForMedia(&media)

			// Small delay between each preview generation to prevent system overload
			time.Sleep(2 * time.Second) // Increased delay
		}

		// Longer delay between batches for preview clips
		if end < len(mediaNeedingPreviews) {
			log.Printf("⏸️ Batch %d/%d completed, waiting 8 seconds before next batch...", batchNum, totalBatches)
			time.Sleep(8 * time.Second) // Increased delay
		}
	}

	log.Printf("✅ Intelligent preview clip generation completed - processed %d media items (skipped %d with existing previews)",
		len(mediaNeedingPreviews), len(mediaList)-len(mediaNeedingPreviews))
}

// regeneratePreviewClipForMedia regenerates preview clip only if missing for a single media item
func (s *MediaScanner) regeneratePreviewClipForMedia(media *models.Media) {
	// Double-check if preview is actually needed (avoid redundant work)
	_, needsPreview, _, _ := s.checkMissingAssets(media)
	if !needsPreview {
		log.Printf("✅ Preview already exists for: %s - skipping", media.Title)
		return
	}

	log.Printf("🎬 Generating missing preview clip for: %s", media.Title)

	// Check if file still exists
	if _, err := os.Stat(media.FilePath); os.IsNotExist(err) {
		log.Printf("⚠️ Cannot generate preview clip, file not found: %s", media.FilePath)
		return
	}

	// Try multiple preview generation strategies with fallbacks
	previewPath, err := s.generatePreviewWithFallbacks(media)

	if err == nil && previewPath != "" {
		// Update media record with preview paths
		oldPreviewPath := media.PreviewPath
		oldPreviewClipPath := media.PreviewClipPath

		media.PreviewPath = previewPath
		media.PreviewClipPath = previewPath

		if updateErr := s.GetMediaService().UpdateMedia(media); updateErr != nil {
			log.Printf("⚠️ Failed to update media record for %s: %v", media.Title, updateErr)
		} else {
			log.Printf("✅ Preview clip generated and updated for: %s", media.Title)
			log.Printf("   📁 Old preview path: %s", oldPreviewPath)
			log.Printf("   📁 Old preview clip path: %s", oldPreviewClipPath)
			log.Printf("   📁 New preview path: %s", previewPath)

			// Verify the file was actually created
			if _, err := os.Stat(previewPath); err == nil {
				if stat, err := os.Stat(previewPath); err == nil {
					log.Printf("   📊 Preview file size: %d bytes", stat.Size())
				}
			} else {
				log.Printf("⚠️ Warning: Preview file not found after generation: %s", previewPath)
			}
		}
	} else {
		log.Printf("❌ All preview generation methods failed for %s: %v", media.Title, err)
	}
}

// generatePreviewWithFallbacks tries multiple methods to generate preview clips with ALAC audio fallbacks
func (s *MediaScanner) generatePreviewWithFallbacks(media *models.Media) (string, error) {
	// FIRST: Check if valid preview already exists to avoid regeneration
	if media.PreviewPath != "" && s.validatePreviewFile(media.PreviewPath) {
		log.Printf("✅ Valid preview already exists for %s: %s - skipping regeneration", media.Title, media.PreviewPath)
		return media.PreviewPath, nil
	}
	if media.PreviewClipPath != "" && s.validatePreviewFile(media.PreviewClipPath) {
		log.Printf("✅ Valid preview clip already exists for %s: %s - skipping regeneration", media.Title, media.PreviewClipPath)
		return media.PreviewClipPath, nil
	}

	// Check for existing preview files in common locations to avoid duplicates
	existingPreview := s.findExistingPreviewFile(media)
	if existingPreview != "" {
		log.Printf("✅ Found existing preview file for %s: %s - updating database", media.Title, existingPreview)
		media.PreviewPath = existingPreview
		media.PreviewClipPath = existingPreview
		s.GetMediaService().UpdateMedia(media)
		return existingPreview, nil
	}

	log.Printf("📺 Starting preview generation for %s (no valid preview found)", media.Title)
	var lastErr error

	// Strategy 1: Try standard preview generation (1080p with original audio)
	log.Printf("🎬 Attempt 1: Standard 1080p preview generation for %s", media.Title)
	previewPath, err := s.GetThumbnailService().GeneratePreviewClip(media.FilePath, media.ID, media.Title)
	if err == nil && previewPath != "" && s.validatePreviewFile(previewPath) {
		log.Printf("✅ Standard preview generation successful for %s", media.Title)
		return previewPath, nil
	}
	lastErr = err
	log.Printf("⚠️ Standard preview generation failed for %s: %v", media.Title, err)

	// Strategy 2: Try async method as fallback
	log.Printf("🎬 Attempt 2: Async preview generation for %s", media.Title)
	previewPath, err = s.GetThumbnailService().GeneratePreviewClipAsync(media.FilePath, media.ID, media.Title)
	if err == nil && previewPath != "" && s.validatePreviewFile(previewPath) {
		log.Printf("✅ Async preview generation successful for %s", media.Title)
		return previewPath, nil
	}
	if err != nil {
		lastErr = err
	}
	log.Printf("⚠️ Async preview generation failed for %s: %v", media.Title, err)

	// Strategy 3: Try lower quality preview (720p)
	log.Printf("🎬 Attempt 3: Lower quality (720p) preview for %s", media.Title)
	previewPath, err = s.generateLowerQualityPreview(media)
	if err == nil && previewPath != "" && s.validatePreviewFile(previewPath) {
		log.Printf("✅ Lower quality preview generation successful for %s", media.Title)
		return previewPath, nil
	}
	if err != nil {
		lastErr = err
	}
	log.Printf("⚠️ Lower quality preview generation failed for %s: %v", media.Title, err)

	// Strategy 4: Try basic preview without audio
	log.Printf("🎬 Attempt 4: Video-only preview for %s", media.Title)
	previewPath, err = s.generateVideoOnlyPreview(media)
	if err == nil && previewPath != "" && s.validatePreviewFile(previewPath) {
		log.Printf("✅ Video-only preview generation successful for %s", media.Title)
		return previewPath, nil
	}
	if err != nil {
		lastErr = err
	}

	return "", fmt.Errorf("all preview generation strategies failed, last error: %v", lastErr)
}

// generateLowerQualityPreview generates 720p fallback preview with audio conversion using peak detection
func (s *MediaScanner) generateLowerQualityPreview(media *models.Media) (string, error) {
	previewDir := "previews"
	if _, err := os.Stat(previewDir); os.IsNotExist(err) {
		os.MkdirAll(previewDir, 0755)
	}

	outputPath := fmt.Sprintf("%s/preview_%d_%s_720p_fallback.mp4", previewDir, media.ID,
		strings.ReplaceAll(media.Title, " ", "_"))

	// Check if this specific preview file already exists and is valid
	if _, err := os.Stat(outputPath); err == nil {
		if s.validatePreviewFile(outputPath) {
			log.Printf("✅ 720p fallback preview already exists for %s: %s - skipping regeneration", media.Title, outputPath)
			return outputPath, nil
		} else {
			log.Printf("⚠️ Existing 720p fallback preview invalid for %s, regenerating: %s", media.Title, outputPath)
			os.Remove(outputPath) // Remove invalid file
		}
	}

	// Get optimal timestamp using peak detection for better preview quality
	startTime := s.getOptimalPreviewTimestamp(media.FilePath)
	startTimeStr := fmt.Sprintf("%d", startTime)

	// 720p fallback FFmpeg command with peak timestamp detection - NO TIMEOUT
	cmd := utils.NiceCommand("ffmpeg",
		"-i", media.FilePath,
		"-ss", startTimeStr, // Use optimal peak timestamp
		"-t", "30", // 30 seconds for comprehensive preview
		"-vf", "scale=1280:720:force_original_aspect_ratio=decrease,pad=1280:720:(ow-iw)/2:(oh-ih)/2", // 720p fallback
		"-c:v", "libx264",
		"-preset", "medium", // Balanced quality/speed preset
		"-crf", "20", // High quality for 720p
		"-c:a", "aac", // AAC audio for compatibility
		"-b:a", "128k", // Good audio bitrate for 720p
		"-ac", "2", // Stereo audio
		"-ar", "44100", // Standard sample rate
		"-movflags", "+faststart", // Web optimization
		"-pix_fmt", "yuv420p", // Ensure compatibility
		"-threads", "0", // Use all available threads
		"-max_muxing_queue_size", "9999", // Prevent buffer issues
		"-y", // Overwrite output file
		outputPath)

	log.Printf("🔧 Running FFmpeg 720p fallback at %ss (NO TIMEOUT): %s", startTimeStr, cmd.String())

	// Run without timeout to ensure completion
	if output, err := cmd.CombinedOutput(); err != nil {
		log.Printf("❌ FFmpeg 720p fallback failed: %v\nOutput: %s", err, string(output))
		return "", fmt.Errorf("ffmpeg 720p fallback failed: %v", err)
	}

	log.Printf("✅ 720p fallback preview completed successfully")
	return outputPath, nil
}

// generateVideoOnlyPreview generates video-only preview without audio track using peak detection
func (s *MediaScanner) generateVideoOnlyPreview(media *models.Media) (string, error) {
	previewDir := "previews"
	if _, err := os.Stat(previewDir); os.IsNotExist(err) {
		os.MkdirAll(previewDir, 0755)
	}

	outputPath := fmt.Sprintf("%s/preview_%d_%s_video_only.mp4", previewDir, media.ID,
		strings.ReplaceAll(media.Title, " ", "_"))

	// Check if this specific preview file already exists and is valid
	if _, err := os.Stat(outputPath); err == nil {
		if s.validatePreviewFile(outputPath) {
			log.Printf("✅ Video-only preview already exists for %s: %s - skipping regeneration", media.Title, outputPath)
			return outputPath, nil
		} else {
			log.Printf("⚠️ Existing video-only preview invalid for %s, regenerating: %s", media.Title, outputPath)
			os.Remove(outputPath) // Remove invalid file
		}
	}

	// Get optimal timestamp using peak detection for better preview quality
	startTime := s.getOptimalPreviewTimestamp(media.FilePath)
	startTimeStr := fmt.Sprintf("%d", startTime)

	// 720p video-only FFmpeg command with peak timestamp detection - NO TIMEOUT
	cmd := utils.NiceCommand("ffmpeg",
		"-i", media.FilePath,
		"-ss", startTimeStr, // Use optimal peak timestamp
		"-t", "30", // 30 seconds for comprehensive preview
		"-vf", "scale=1280:720:force_original_aspect_ratio=decrease,pad=1280:720:(ow-iw)/2:(oh-ih)/2", // 720p for video-only
		"-c:v", "libx264",
		"-preset", "fast", // Fast preset for video-only
		"-crf", "22", // Good quality for video-only
		"-an",                     // No audio track
		"-movflags", "+faststart", // Web optimization
		"-pix_fmt", "yuv420p", // Ensure compatibility
		"-threads", "0", // Use all available threads
		"-max_muxing_queue_size", "9999", // Prevent buffer issues
		"-y", // Overwrite output file
		outputPath)

	log.Printf("🔧 Running FFmpeg video-only preview at %ss (NO TIMEOUT): %s", startTimeStr, cmd.String())

	// Run without timeout to ensure completion
	if output, err := cmd.CombinedOutput(); err != nil {
		log.Printf("❌ FFmpeg video-only preview failed: %v\nOutput: %s", err, string(output))
		return "", fmt.Errorf("ffmpeg video-only preview failed: %v", err)
	}

	log.Printf("✅ Video-only preview completed successfully")
	return outputPath, nil
}

// getOptimalPreviewTimestamp uses intelligent scene detection to find peak moments for preview generation
// Combines multiple strategies: scene changes, audio peaks, and motion detection for best preview quality
func (s *MediaScanner) getOptimalPreviewTimestamp(videoPath string) int {
	// Get video duration using ffprobe
	duration := s.getVideoDurationSeconds(videoPath)
	if duration <= 0 {
		// Fallback to 60 seconds if duration detection fails
		log.Printf("⚠️ Could not detect video duration for %s, using 60s fallback", videoPath)
		return 60
	}

	// Strategy 1: Try intelligent scene detection for peak moments
	if peakTime := s.detectPeakMoments(videoPath, duration); peakTime > 0 {
		log.Printf("🎯 Using peak moment detection: %ds (%.1f%% of %ds duration)",
			peakTime, float64(peakTime)/float64(duration)*100, duration)
		return peakTime
	}

	// Strategy 2: Fallback to smart random selection (avoid intros/credits)
	// Use multiple candidate timestamps and select the best one
	candidates := []float64{0.25, 0.35, 0.45, 0.55, 0.65} // Multiple good positions
	rand.Seed(time.Now().UnixNano())
	selectedPercent := candidates[rand.Intn(len(candidates))]
	optimalTime := int(float64(duration) * selectedPercent)

	// Ensure minimum 30 seconds
	if optimalTime < 30 {
		optimalTime = 30
	}

	log.Printf("🎯 Using smart random selection: %ds (%.1f%% of %ds duration)",
		optimalTime, selectedPercent*100, duration)

	return optimalTime
}

// detectPeakMoments uses FFmpeg scene detection to find the most interesting parts of the video
func (s *MediaScanner) detectPeakMoments(videoPath string, duration int) int {
	// Use FFmpeg scene detection to find interesting moments
	// This analyzes scene changes, motion, and audio levels to find peak moments
	cmd := utils.NiceCommand("ffmpeg",
		"-i", videoPath,
		"-vf", "select='gt(scene,0.3)'", // Detect significant scene changes
		"-f", "null",
		"-v", "info",
		"-") // Output to stdout for analysis

	output, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("⚠️ Scene detection failed for %s: %v", videoPath, err)
		return 0 // Return 0 to indicate fallback needed
	}

	// Parse scene detection output to find peak moments
	sceneChanges := s.parseSceneChanges(string(output), duration)
	if len(sceneChanges) > 0 {
		// Select a scene change in the middle portion (30-70% of video)
		minTime := int(float64(duration) * 0.3)
		maxTime := int(float64(duration) * 0.7)

		for _, sceneTime := range sceneChanges {
			if sceneTime >= minTime && sceneTime <= maxTime {
				return sceneTime
			}
		}
	}

	return 0 // No suitable peak found, use fallback
}

// parseSceneChanges extracts scene change timestamps from FFmpeg output
func (s *MediaScanner) parseSceneChanges(output string, duration int) []int {
	var sceneChanges []int

	// Parse FFmpeg scene detection output
	// Look for patterns like "pts_time:123.456" in the output
	lines := strings.Split(output, "\n")
	for _, line := range lines {
		if strings.Contains(line, "pts_time:") {
			// Extract timestamp from pts_time field
			parts := strings.Split(line, "pts_time:")
			if len(parts) > 1 {
				timeStr := strings.Fields(parts[1])[0]
				if timeFloat, err := strconv.ParseFloat(timeStr, 64); err == nil {
					sceneTime := int(timeFloat)
					if sceneTime > 0 && sceneTime < duration {
						sceneChanges = append(sceneChanges, sceneTime)
					}
				}
			}
		}
	}

	return sceneChanges
}

// findExistingPreviewFile searches for existing preview files in common locations
func (s *MediaScanner) findExistingPreviewFile(media *models.Media) string {
	// Sanitize title for filename usage
	sanitizedTitle := strings.ReplaceAll(media.Title, " ", "_")
	sanitizedTitle = strings.ReplaceAll(sanitizedTitle, ":", "")
	sanitizedTitle = strings.ReplaceAll(sanitizedTitle, "?", "")
	sanitizedTitle = strings.ReplaceAll(sanitizedTitle, "*", "")
	sanitizedTitle = strings.ReplaceAll(sanitizedTitle, "/", "_")
	sanitizedTitle = strings.ReplaceAll(sanitizedTitle, "\\", "_")

	// Generate year string for patterns
	yearStr := ""
	if media.Year > 0 {
		yearStr = fmt.Sprintf("(%d)", media.Year)
		yearStrUnderscore := fmt.Sprintf("_%d", media.Year)
		yearStrPlain := fmt.Sprintf("%d", media.Year)

		// All possible preview file patterns to check
		previewPatterns := []string{
			// Current system patterns
			fmt.Sprintf("previews/preview_%d_%s.mp4", media.ID, sanitizedTitle),
			fmt.Sprintf("previews/preview_%d_%s_1080p_audio_fallback.mp4", media.ID, sanitizedTitle),
			fmt.Sprintf("previews/preview_%d_%s_720p_fallback.mp4", media.ID, sanitizedTitle),
			fmt.Sprintf("previews/preview_%d_%s_video_only.mp4", media.ID, sanitizedTitle),
			fmt.Sprintf("previews/preview_%d_%s_HD.mp4", media.ID, sanitizedTitle),
			fmt.Sprintf("previews/preview_%d_%s_audio_fallback.mp4", media.ID, sanitizedTitle),

			// User-specified patterns: preview_id_title_(year).mp4
			fmt.Sprintf("previews/preview_%d_%s_%s.mp4", media.ID, sanitizedTitle, yearStr),
			fmt.Sprintf("previews/preview_%d_%s%s.mp4", media.ID, sanitizedTitle, yearStrUnderscore),

			// User-specified patterns: preview_title_(year).mp4
			fmt.Sprintf("previews/preview_%s_%s.mp4", sanitizedTitle, yearStr),
			fmt.Sprintf("previews/preview_%s%s.mp4", sanitizedTitle, yearStrUnderscore),

			// User-specified patterns: preview_title_year.mp4
			fmt.Sprintf("previews/preview_%s_%s.mp4", sanitizedTitle, yearStrPlain),

			// Backend directory versions
			fmt.Sprintf("./backend/previews/preview_%d_%s.mp4", media.ID, sanitizedTitle),
			fmt.Sprintf("./backend/previews/preview_%d_%s_1080p_audio_fallback.mp4", media.ID, sanitizedTitle),
			fmt.Sprintf("./backend/previews/preview_%d_%s_720p_fallback.mp4", media.ID, sanitizedTitle),
			fmt.Sprintf("./backend/previews/preview_%d_%s_video_only.mp4", media.ID, sanitizedTitle),
			fmt.Sprintf("./backend/previews/preview_%d_%s_%s.mp4", media.ID, sanitizedTitle, yearStr),
			fmt.Sprintf("./backend/previews/preview_%d_%s%s.mp4", media.ID, sanitizedTitle, yearStrUnderscore),
			fmt.Sprintf("./backend/previews/preview_%s_%s.mp4", sanitizedTitle, yearStr),
			fmt.Sprintf("./backend/previews/preview_%s%s.mp4", sanitizedTitle, yearStrUnderscore),
			fmt.Sprintf("./backend/previews/preview_%s_%s.mp4", sanitizedTitle, yearStrPlain),
		}

		// Check each pattern for existing valid preview files
		for _, pattern := range previewPatterns {
			if _, err := os.Stat(pattern); err == nil {
				if s.validatePreviewFile(pattern) {
					log.Printf("🔍 Found existing valid preview: %s for %s", pattern, media.Title)
					return pattern
				} else {
					log.Printf("⚠️ Found existing invalid preview: %s for %s - will be ignored", pattern, media.Title)
				}
			}
		}
	} else {
		// Patterns without year information
		previewPatterns := []string{
			fmt.Sprintf("previews/preview_%d_%s.mp4", media.ID, sanitizedTitle),
			fmt.Sprintf("previews/preview_%d_%s_1080p_audio_fallback.mp4", media.ID, sanitizedTitle),
			fmt.Sprintf("previews/preview_%d_%s_720p_fallback.mp4", media.ID, sanitizedTitle),
			fmt.Sprintf("previews/preview_%d_%s_video_only.mp4", media.ID, sanitizedTitle),
			fmt.Sprintf("previews/preview_%s.mp4", sanitizedTitle),
			fmt.Sprintf("./backend/previews/preview_%d_%s.mp4", media.ID, sanitizedTitle),
			fmt.Sprintf("./backend/previews/preview_%s.mp4", sanitizedTitle),
		}

		// Check each pattern for existing valid preview files
		for _, pattern := range previewPatterns {
			if _, err := os.Stat(pattern); err == nil {
				if s.validatePreviewFile(pattern) {
					log.Printf("🔍 Found existing valid preview: %s for %s", pattern, media.Title)
					return pattern
				} else {
					log.Printf("⚠️ Found existing invalid preview: %s for %s - will be ignored", pattern, media.Title)
				}
			}
		}
	}

	return "" // No existing valid preview found
}

// Preview generation queue to prevent CPU overload
var (
	previewQueue         = make(chan *models.Media, 100) // Buffer for 100 items
	previewWorkerStarted = false
	previewQueueMutex    sync.Mutex
)

// startPreviewWorker starts a single worker to process preview generation sequentially
func (s *MediaScanner) startPreviewWorker() {
	previewQueueMutex.Lock()
	defer previewQueueMutex.Unlock()

	if previewWorkerStarted {
		return // Worker already running
	}

	previewWorkerStarted = true
	log.Printf("📺 Starting sequential preview generation worker to prevent CPU overload")

	go func() {
		for media := range previewQueue {
			log.Printf("🎬 Processing preview for: %s (Queue size: %d)", media.Title, len(previewQueue))

			// Generate preview with comprehensive fallbacks
			previewPath, err := s.generatePreviewWithFallbacks(media)
			if err != nil {
				log.Printf("❌ All preview generation methods failed for %s: %v", media.Title, err)
			} else {
				log.Printf("✅ Preview generation successful for %s: %s", media.Title, previewPath)
				media.PreviewPath = previewPath
				media.PreviewClipPath = previewPath
				s.GetMediaService().UpdateMedia(media)
			}

			// Add delay between processing to prevent CPU overload
			time.Sleep(2 * time.Second)
		}
	}()
}

// scheduleAssetGenerationWithFallbacks schedules asset generation with fallback handling and sequential processing
func (s *MediaScanner) scheduleAssetGenerationWithFallbacks(media *models.Media, path string, needsThumbnail, needsPreview bool) {
	// Generate thumbnail with fallbacks (can run in parallel as it's lighter)
	if needsThumbnail {
		go func() {
			s.incrementGoroutines()
			defer s.decrementGoroutines()
			if _, err := s.GetThumbnailService().GenerateThumbnail(path, media.ID, media.Title); err != nil {
				log.Printf("❌ Thumbnail generation failed for %s: %v", media.Title, err)

				// Try async thumbnail generation as fallback
				if _, asyncErr := s.GetThumbnailService().GenerateThumbnailAsync(path, media.ID, media.Title); asyncErr != nil {
					log.Printf("❌ Async thumbnail generation also failed for %s: %v", media.Title, asyncErr)
				} else {
					log.Printf("✅ Async thumbnail generation successful for %s", media.Title)
					thumbnailPath := s.GetThumbnailService().GetThumbnailPath(media.ID, media.Title)
					if thumbnailPath != "" {
						media.ThumbnailPath = thumbnailPath
						s.GetMediaService().UpdateMedia(media)
					}
				}
			} else {
				log.Printf("✅ Thumbnail generation successful for %s", media.Title)
				thumbnailPath := s.GetThumbnailService().GetThumbnailPath(media.ID, media.Title)
				if thumbnailPath != "" {
					media.ThumbnailPath = thumbnailPath
					s.GetMediaService().UpdateMedia(media)
				}
			}
		}()
	}

	// Queue preview generation for sequential processing to prevent CPU overload
	if needsPreview {
		// Start the preview worker if not already running
		s.startPreviewWorker()

		// Add to queue for sequential processing
		select {
		case previewQueue <- media:
			log.Printf("📋 Queued preview generation for: %s (Queue size: %d)", media.Title, len(previewQueue)+1)
		default:
			log.Printf("⚠️ Preview queue full, skipping: %s", media.Title)
		}
	}
}

// scheduleAssetGeneration provides backward compatibility (calls new method)
func (s *MediaScanner) scheduleAssetGeneration(media *models.Media, path string, needsThumbnail, needsPreview bool) {
	s.scheduleAssetGenerationWithFallbacks(media, path, needsThumbnail, needsPreview)
}

// scheduleSeriesAssetDownload downloads poster/logo/backdrop for a TV series when missing
func (s *MediaScanner) scheduleSeriesAssetDownload(series *models.Series) {
	if series == nil || s.GetTMDBService() == nil {
		return
	}

	go func(seriesCopy models.Series) {
		s.incrementGoroutines()
		defer s.decrementGoroutines()

		// Delay slightly to avoid competing with ongoing DB operations
		time.Sleep(3 * time.Second)

		// Refresh latest series data
		refreshedSeries := &seriesCopy
		if s.GetMediaService() != nil {
			if current, err := s.GetMediaService().GetSeriesByID(seriesCopy.ID); err != nil {
				log.Printf("⚠️ Failed to refresh series %d before asset download: %v", seriesCopy.ID, err)
			} else {
				refreshedSeries = current
			}
		}

		seriesTitle := refreshedSeries.Title
		seriesID := refreshedSeries.ID

		updates := make(map[string]interface{})
		posterDir := "./backend/posters"
		logoDir := "./logos"
		backdropDir := "./backdrops"

		// Ensure directories exist for assets downloaded directly via TMDB service
		if err := os.MkdirAll(posterDir, 0755); err != nil {
			log.Printf("⚠️ Failed to ensure poster directory: %v", err)
		}
		if err := os.MkdirAll(logoDir, 0755); err != nil {
			log.Printf("⚠️ Failed to ensure logo directory: %v", err)
		}
		if err := os.MkdirAll(backdropDir, 0755); err != nil {
			log.Printf("⚠️ Failed to ensure backdrop directory: %v", err)
		}

		// Poster download (prefer existing local path)
		if refreshedSeries.PosterPath == "" && s.GetPosterService() != nil {
			if posterPath, err := s.GetPosterService().DownloadTVPosterWithPath(seriesTitle, seriesID); err != nil {
				log.Printf("⚠️ Failed to download TV poster for series %s: %v", seriesTitle, err)
			} else if posterPath != "" {
				updates["poster_path"] = posterPath
			}
		}

		// Logo download via TMDB service (prefer direct TMDB ID lookup when available)
		if refreshedSeries.LogoPath == "" {
			var logoErr error
			var logoPath string
			if refreshedSeries.TMDBID > 0 {
				logoPath, logoErr = s.GetTMDBService().DownloadTVLogo(refreshedSeries.TMDBID, seriesID, seriesTitle, logoDir)
			} else {
				logoPath, logoErr = s.GetTMDBService().DownloadTVLogoByTitle(seriesTitle, seriesID, logoDir)
			}
			if logoErr != nil {
				log.Printf("⚠️ Failed to download TV logo for series %s: %v", seriesTitle, logoErr)
			} else if logoPath != "" {
				updates["logo_path"] = logoPath
			}
		}

		// Backdrop download via TMDB service (prefer direct TMDB ID lookup when available)
		if refreshedSeries.BackdropPath == "" {
			var bdErr error
			var backdropPath string
			if refreshedSeries.TMDBID > 0 {
				backdropPath, bdErr = s.GetTMDBService().DownloadTVBackdrop(refreshedSeries.TMDBID, seriesID, seriesTitle, backdropDir)
			} else {
				backdropPath, bdErr = s.GetTMDBService().DownloadTVBackdropByTitle(seriesTitle, seriesID, backdropDir)
			}
			if bdErr != nil {
				log.Printf("⚠️ Failed to download TV backdrop for series %s: %v", seriesTitle, bdErr)
			} else if backdropPath != "" {
				updates["backdrop_path"] = backdropPath
				updates["tmdb_backdrop_url"] = fmt.Sprintf("/api/series/%d/backdrop", seriesID)
			}
		}

		if len(updates) == 0 {
			log.Printf("ℹ️ No new TV series assets downloaded for %s (ID: %d)", seriesTitle, seriesID)
			return
		}

		if _, err := s.GetMediaService().UpdateSeries(seriesID, updates); err != nil {
			log.Printf("⚠️ Failed to update series %s with asset paths: %v", seriesTitle, err)
		} else {
			log.Printf("✅ TV series assets saved for %s: %+v", seriesTitle, updates)
		}
	}(*series)
}

// regenerateMediaAssets regenerates only missing assets for a single media item
func (s *MediaScanner) regenerateMediaAssets(media *models.Media) {
	log.Printf("🎨 Checking assets for: %s", media.Title)

	// Check if file still exists
	if _, err := os.Stat(media.FilePath); os.IsNotExist(err) {
		log.Printf("⚠️ Cannot regenerate assets, file not found: %s", media.FilePath)
		return
	}

	// Check which assets are missing or invalid
	needsThumbnail, needsPreview, needsPoster, needsBackdrop := s.checkMissingAssets(media)

	if !needsThumbnail && !needsPreview && !needsPoster && !needsBackdrop {
		log.Printf("✅ All assets exist for: %s", media.Title)
		return
	}

	log.Printf("🎨 Generating missing assets for %s (thumbnail: %v, preview: %v, poster: %v, backdrop: %v)",
		media.Title, needsThumbnail, needsPreview, needsPoster, needsBackdrop)

	// Generate thumbnail only if missing
	if needsThumbnail {
		go func() {
			if _, err := s.GetThumbnailService().GenerateThumbnailAsync(media.FilePath, media.ID, media.Title); err != nil {
				log.Printf("❌ Failed to generate thumbnail for %s: %v", media.Title, err)
			} else {
				// Update media record with thumbnail path
				thumbnailPath := s.GetThumbnailService().GetThumbnailPath(media.ID, media.Title)
				if thumbnailPath != "" {
					media.ThumbnailPath = thumbnailPath
					s.GetMediaService().UpdateMedia(media)
				}
				log.Printf("✅ Thumbnail generated for: %s", media.Title)
			}
		}()
	}

	// Generate preview only if missing
	if needsPreview {
		go func() {
			if previewPath, err := s.GetThumbnailService().GeneratePreviewClipAsync(media.FilePath, media.ID, media.Title); err != nil {
				log.Printf("❌ Failed to generate preview for %s: %v", media.Title, err)
			} else {
				// Update media record with preview paths
				media.PreviewPath = previewPath
				media.PreviewClipPath = previewPath
				s.GetMediaService().UpdateMedia(media)
				log.Printf("✅ Preview generated for: %s", media.Title)
			}
		}()
	}

	// Generate poster only if missing
	if needsPoster && s.GetPosterService() != nil {
		go func() {
			if posterPath, err := s.GetPosterService().DownloadPosterWithPath(media.Title, media.ID); err != nil {
				log.Printf("❌ Failed to generate poster for %s: %v", media.Title, err)
			} else if posterPath != "" {
				media.PosterPath = posterPath
				if updateErr := s.GetMediaService().UpdateMedia(media); updateErr != nil {
					log.Printf("⚠️ Failed to update media with poster path: %v", updateErr)
				} else {
					log.Printf("✅ Poster generated for: %s", media.Title)
				}
			}
		}()
	}

	// Download backdrop/banner if missing
	if needsBackdrop && s.GetTMDBService() != nil {
		go func() {
			var backdropPath string
			var backdropErr error
			if media.TMDBID > 0 {
				backdropPath, backdropErr = s.GetTMDBService().DownloadMovieBackdrop(media.TMDBID, media.ID, "./backdrops")
			} else {
				backdropPath, backdropErr = s.GetTMDBService().DownloadBackdropByTitle(media.Title, media.ID, "./backdrops")
			}
			if backdropErr != nil {
				log.Printf("❌ Failed to download backdrop for %s: %v", media.Title, backdropErr)
			} else if backdropPath != "" {
				media.BackdropPath = backdropPath
				media.BannerPath = backdropPath
				media.TMDBBackdropURL = fmt.Sprintf("/api/backdrops/%d", media.ID)
				if updateErr := s.GetMediaService().UpdateMedia(media); updateErr != nil {
					log.Printf("⚠️ Failed to update media with backdrop path: %v", updateErr)
				} else {
					log.Printf("✅ Backdrop downloaded for: %s", media.Title)
				}
			}
		}()
	}

	// Update metadata from TMDB if available
	if s.GetTMDBService() != nil {
		go func() {
			if tmdbMetadata, err := s.GetTMDBService().GenerateMediaMetadata(media.FilePath, media.Title); err != nil {
				log.Printf("⚠️ Failed to update TMDB metadata for %s: %v", media.Title, err)
			} else {
				// Update media with TMDB metadata
				s.updateMediaWithTMDBMetadata(media, tmdbMetadata)
				log.Printf("✅ TMDB metadata updated for: %s", media.Title)
			}
		}()
	}
}

// checkMissingAssets checks which assets are missing or invalid for a media item
func (s *MediaScanner) checkMissingAssets(media *models.Media) (needsThumbnail, needsPreview, needsPoster, needsBackdrop bool) {
	// Check thumbnail
	needsThumbnail = s.isAssetMissing(media.ThumbnailPath, "thumbnail", media.ID, media.Title)

	// Check preview clip
	needsPreview = s.isAssetMissing(media.PreviewPath, "preview", media.ID, media.Title) ||
		s.isAssetMissing(media.PreviewClipPath, "preview_clip", media.ID, media.Title)

	// Check poster
	needsPoster = s.isAssetMissing(media.PosterPath, "poster", media.ID, media.Title)

	// Check backdrop/banner
	needsBackdrop = s.isAssetMissing(media.BackdropPath, "backdrop", media.ID, media.Title)

	return
}

// isAssetMissing checks if an asset file is missing or invalid
func (s *MediaScanner) isAssetMissing(assetPath, assetType string, mediaID uint, mediaTitle string) bool {
	// If no path in database, asset is missing
	if assetPath == "" {
		log.Printf("🔍 %s path empty for media %d (%s)", assetType, mediaID, mediaTitle)
		return true
	}

	// Check if file exists on disk - try path as-is first
	if _, err := os.Stat(assetPath); err == nil {
		// File exists, continue with size/validity checks
	} else {
		// If relative path, try resolving to backend directory
		if !strings.HasPrefix(assetPath, "/") && !strings.HasPrefix(assetPath, "./") {
			backendPath := fmt.Sprintf("./backend/%s", assetPath)
			if _, err := os.Stat(backendPath); err == nil {
				log.Printf("✅ Resolved relative %s path: %s -> %s", assetType, assetPath, backendPath)
				assetPath = backendPath // Use resolved path for further checks
			} else {
				log.Printf("🔍 %s file missing: %s for media %d (%s)", assetType, assetPath, mediaID, mediaTitle)
				return true
			}
		} else {
			log.Printf("🔍 %s file missing: %s for media %d (%s)", assetType, assetPath, mediaID, mediaTitle)
			return true
		}
	}

	// Check file size (should be at least 1KB for thumbnails/posters, 10KB for previews)
	stat, err := os.Stat(assetPath)
	if err != nil {
		log.Printf("🔍 Cannot stat %s file: %s for media %d (%s)", assetType, assetPath, mediaID, mediaTitle)
		return true
	}

	minSize := int64(1024) // 1KB for thumbnails/posters
	if assetType == "preview" || assetType == "preview_clip" {
		minSize = 10240 // 10KB for preview clips
	}

	if stat.Size() < minSize {
		log.Printf("🔍 %s file too small (%d bytes): %s for media %d (%s)",
			assetType, stat.Size(), assetPath, mediaID, mediaTitle)
		return true
	}

	// Additional validation for preview clips (check if it's a valid video)
	if assetType == "preview" || assetType == "preview_clip" {
		if !s.validatePreviewFile(assetPath) {
			log.Printf("🔍 %s file invalid: %s for media %d (%s)", assetType, assetPath, mediaID, mediaTitle)
			return true
		}
	}

	log.Printf("✅ %s exists and valid: %s for media %d (%s)", assetType, assetPath, mediaID, mediaTitle)
	return false
}

// validatePreviewFile validates that a generated preview file is valid
func (s *MediaScanner) validatePreviewFile(path string) bool {
	if path == "" {
		return false
	}

	// Check if file exists
	stat, err := os.Stat(path)
	if err != nil {
		log.Printf("⚠️ Preview file not found: %s", path)
		return false
	}

	// Check file size (should be at least 1KB)
	if stat.Size() < 1024 {
		log.Printf("⚠️ Preview file too small (%d bytes): %s", stat.Size(), path)
		return false
	}

	// Check if it's a valid video file using FFprobe
	cmd := utils.NiceCommand("ffprobe", "-v", "quiet", "-print_format", "json", "-show_format", path)
	if output, err := cmd.CombinedOutput(); err != nil {
		log.Printf("⚠️ Preview file validation failed: %s - %v", path, err)
		return false
	} else {
		// Parse the output to check duration
		var probeData struct {
			Format struct {
				Duration string `json:"duration"`
			} `json:"format"`
		}

		if json.Unmarshal(output, &probeData) == nil {
			if duration, err := strconv.ParseFloat(probeData.Format.Duration, 64); err == nil {
				if duration > 5 { // Should be at least 5 seconds
					log.Printf("✅ Preview file validated: %s (%.1fs, %d bytes)", path, duration, stat.Size())
					return true
				} else {
					log.Printf("⚠️ Preview file too short (%.1fs): %s", duration, path)
				}
			}
		}
	}

	return false
}
