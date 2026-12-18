package scanner

import (
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"homeflix-backend/internal/models"
)

// MediaSearchResult contains information about how media was found and what needs updating
type MediaSearchResult struct {
	FoundBy       string // "path", "filename", "title", "none"
	TitleMismatch bool   // true if title doesn't match expected filename-based title
	PathChanged   bool   // true if file path has changed
	NeedsUpdate   bool   // true if metadata needs updating
}

// findExistingMedia uses file path-based strategies only to ensure complete sync
func (s *MediaScanner) findExistingMedia(path string, info os.FileInfo) (*models.Media, *MediaSearchResult, error) {
	result := &MediaSearchResult{FoundBy: "none"}

	// Strategy 1: Search by exact path (primary method)
	media, err := s.GetMediaService().GetMediaByPath(path)
	if err != nil {
		return nil, result, err
	}
	if media != nil {
		result.FoundBy = "path"
		return media, result, nil
	}

	// Strategy 2: Try path with different separators (Windows/Linux compatibility)
	normalizedPath := filepath.ToSlash(path)
	if normalizedPath != path {
		media, err = s.GetMediaService().GetMediaByPath(normalizedPath)
		if err == nil && media != nil {
			result.FoundBy = "normalized_path"
			// Update the path to current format
			media.FilePath = path
			return media, result, nil
		}
	}

	// Strategy 3: Search by filename only (handle path changes, but no title matching)
	filename := filepath.Base(path)
	if cands, ok := s.movedCandidates(path); ok {
		// Entries whose own file is gone and that carry this file's name
		// (or nearly): the file was moved or renamed.
		var list []models.Media
		for _, p := range cands {
			if m, _ := s.GetMediaService().GetMediaByPath(p); m != nil {
				list = append(list, *m)
			}
		}
		media, err = s.findBestPathMatch(filename, list), nil
	} else {
		media, err = s.findMediaByFilename(filename)
	}
	if err != nil {
		log.Printf("⚠️ Error searching by filename %s: %v", filename, err)
	} else if media != nil {
		result.FoundBy = "filename"
		result.PathChanged = media.FilePath != path

		// Update path if changed
		if result.PathChanged {
			log.Printf("📁 Media path changed from %s to %s, updating", media.FilePath, path)
			media.FilePath = path
			media.FileSize = info.Size()
		}
		return media, result, nil
	}

	// No existing media found - this ensures all files get processed
	return nil, result, nil
}

// detectTitleMismatch checks if the stored title matches what we'd expect from the filename
func (s *MediaScanner) detectTitleMismatch(media *models.Media, path string) bool {
	if media.Title == "" {
		return true // Empty title is definitely a mismatch
	}

	// Extract expected title from current path
	expectedTitle := s.extractExpectedTitle(path)
	if expectedTitle == "" {
		return false // Can't determine expected title
	}

	// Normalize both titles for comparison
	normalizedStored := s.normalizeTitleForComparison(media.Title)
	normalizedExpected := s.normalizeTitleForComparison(expectedTitle)

	// Check for significant differences
	similarity := s.calculateTitleSimilarity(normalizedStored, normalizedExpected)

	// Consider it a mismatch if similarity is below threshold
	return similarity < 0.7 // 70% similarity threshold
}

// needsTitleFix determines if the title needs to be regenerated
func (s *MediaScanner) needsTitleFix(media *models.Media, path string, searchResult *MediaSearchResult) bool {
	// Always fix title if there's a detected mismatch
	if searchResult.TitleMismatch {
		return true
	}

	// Fix if title is empty or too short
	if media.Title == "" || len(strings.TrimSpace(media.Title)) < 3 {
		return true
	}

	// Fix if title looks like a filename (contains dots, underscores, etc.)
	if s.titleLooksLikeFilename(media.Title) {
		return true
	}

	return false
}

// titleLooksLikeFilename checks if a title looks like it wasn't properly cleaned
func (s *MediaScanner) titleLooksLikeFilename(title string) bool {
	// Check for filename-like patterns
	patterns := []string{
		`\.[a-z]{2,4}$`,       // File extensions
		`\d{3,4}p`,            // Resolution indicators
		`x264|x265|h264|h265`, // Codecs
		`BluRay|WEB|HDRip`,    // Source indicators
		`YIFY|RARBG|YTS`,      // Release groups
	}

	titleLower := strings.ToLower(title)
	for _, pattern := range patterns {
		if matched, _ := regexp.MatchString(pattern, titleLower); matched {
			return true
		}
	}

	// Check for excessive dots or underscores
	dotCount := strings.Count(title, ".")
	underscoreCount := strings.Count(title, "_")

	return dotCount > 2 || underscoreCount > 2
}

// extractExpectedTitle extracts what the title should be based on the current path
func (s *MediaScanner) extractExpectedTitle(path string) string {
	metadata := s.extractMetadataWithCache(path)
	return metadata.Title
}

// cleanTitleForSearch creates a cleaned version of title for fuzzy searching
func (s *MediaScanner) cleanTitleForSearch(title string) string {
	if s.GetTMDBService() != nil {
		return s.GetTMDBService().CleanTitle(title)
	}
	return s.cleanTitle(title)
}

// normalizeTitleForComparison normalizes titles for comparison
func (s *MediaScanner) normalizeTitleForComparison(title string) string {
	// Convert to lowercase
	normalized := strings.ToLower(title)

	// Remove common punctuation and separators
	normalized = regexp.MustCompile(`[^\p{L}\p{N}\s]`).ReplaceAllString(normalized, " ")

	// Remove extra spaces
	normalized = regexp.MustCompile(`\s+`).ReplaceAllString(normalized, " ")

	// Trim
	normalized = strings.TrimSpace(normalized)

	return normalized
}

// findMediaByTitle searches for media by title
func (s *MediaScanner) findMediaByTitle(title string) (*models.Media, error) {
	// Use the existing SearchMedia method which searches by title
	mediaList, err := s.GetMediaService().SearchMedia(title)
	if err != nil {
		return nil, err
	}

	// Return the first exact or close match
	normalizedSearch := s.normalizeTitleForComparison(title)
	for _, media := range mediaList {
		normalizedMedia := s.normalizeTitleForComparison(media.Title)
		similarity := s.calculateTitleSimilarity(normalizedSearch, normalizedMedia)
		if similarity > 0.8 { // 80% similarity for exact title search
			return &media, nil
		}
	}

	return nil, nil
}

// findMediaByTitleFuzzy performs fuzzy search by title
func (s *MediaScanner) findMediaByTitleFuzzy(title string) (*models.Media, error) {
	// Use the existing SearchMedia method for fuzzy search
	mediaList, err := s.GetMediaService().SearchMedia(title)
	if err != nil {
		return nil, err
	}

	// Return the first reasonable match
	normalizedSearch := s.normalizeTitleForComparison(title)
	for _, media := range mediaList {
		normalizedMedia := s.normalizeTitleForComparison(media.Title)
		similarity := s.calculateTitleSimilarity(normalizedSearch, normalizedMedia)
		if similarity > 0.6 { // 60% similarity for fuzzy search
			return &media, nil
		}
	}

	return nil, nil
}

// Enhanced findMediaByFilename searches for existing media by filename to handle path corrections
func (s *MediaScanner) findMediaByFilename(filename string) (*models.Media, error) {
	// Strategy 1: Search by relative path structure (most reliable)
	mediaList, err := s.searchMediaByFilenamePattern(filename)
	if err != nil {
		return nil, err
	}

	// Find the best match by comparing directory structure
	if len(mediaList) > 0 {
		bestMatch := s.findBestPathMatch(filename, mediaList)
		if bestMatch != nil {
			return bestMatch, nil
		}
	}

	// Strategy 2: Try common old path patterns (fallback)
	oldPaths := []string{
		"/media/azad/Movies1/" + filename,
		"/media/azad/Movies2/" + filename,
		"/media/azad/Movies3/" + filename,
		"/mnt/media/" + filename,
		"/mnt/usb/" + filename,
		"/home/media/" + filename,
		"/media/" + filename,
		"/Volumes/" + filename, // macOS
	}

	for _, oldPath := range oldPaths {
		media, err := s.GetMediaService().GetMediaByPath(oldPath)
		if err != nil {
			continue // Try next path
		}
		if media != nil {
			return media, nil
		}
	}

	return nil, nil
}

// searchMediaByFilenamePattern searches for media where the file path ends with the given filename
func (s *MediaScanner) searchMediaByFilenamePattern(filename string) ([]models.Media, error) {
	// Get all media and filter by filename match
	allMedia, err := s.GetMediaService().GetAllMedia()
	if err != nil {
		return nil, err
	}

	var matches []models.Media
	for _, media := range allMedia {
		if filepath.Base(media.FilePath) == filename {
			matches = append(matches, media)
		}
	}

	// If no exact filename matches, try fuzzy matching
	if len(matches) == 0 {
		baseNameWithoutExt := strings.TrimSuffix(filename, filepath.Ext(filename))
		fuzzyMatches, err := s.GetMediaService().SearchMedia(baseNameWithoutExt)
		if err != nil {
			return matches, nil // Return empty matches instead of error
		}

		// Filter fuzzy matches to only include those with similar filenames
		for _, media := range fuzzyMatches {
			mediaBaseName := strings.TrimSuffix(filepath.Base(media.FilePath), filepath.Ext(media.FilePath))
			if s.calculateTitleSimilarity(
				s.normalizeTitleForComparison(baseNameWithoutExt),
				s.normalizeTitleForComparison(mediaBaseName),
			) > 0.8 {
				matches = append(matches, media)
			}
		}
	}

	return matches, nil
}

// findFileInCurrentStorage searches for a file in current storage preserving directory structure
func (s *MediaScanner) findFileInCurrentStorage(filename, originalPath string) string {
	// Extract the relative directory structure from the original path
	originalDir := filepath.Dir(originalPath)

	// During Scan & Sync: the one walk of the drives done for this run.
	if s.useTreeSnapshot() {
		best, bestScore := "", -1
		origParts := strings.Split(originalDir, string(os.PathSeparator))
		for _, p := range s.treeSnapshot().byName[filename] {
			score := 0
			for _, op := range origParts {
				for _, cp := range strings.Split(filepath.Dir(p), string(os.PathSeparator)) {
					if strings.EqualFold(op, cp) {
						score++
					}
				}
			}
			if score > bestScore {
				best, bestScore = p, score
			}
		}
		return best
	}

	// Try to find similar directory structure in current media path
	var foundPath string

	// Walk through current media path
	filepath.Walk(s.GetMediaPath(), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}

		if !info.IsDir() && filepath.Base(path) == filename {
			// Check if this is a video file
			if s.isVideoFile(path) {
				// Calculate similarity score based on directory structure
				currentDir := filepath.Dir(path)

				// Simple heuristic: prefer paths with similar directory names
				originalDirParts := strings.Split(originalDir, string(os.PathSeparator))
				currentDirParts := strings.Split(currentDir, string(os.PathSeparator))

				// Count matching directory parts
				matchScore := 0
				for _, origPart := range originalDirParts {
					for _, currPart := range currentDirParts {
						if strings.EqualFold(origPart, currPart) {
							matchScore++
						}
					}
				}

				// If this is the first match or has a better score, use it
				if foundPath == "" || matchScore > 0 {
					foundPath = path
					if matchScore > 2 { // Good match, stop searching
						return filepath.SkipDir
					}
				}
			}
		}

		return nil
	})

	return foundPath
}

// findMediaFileByTitle searches for media files by title similarity
func (s *MediaScanner) findMediaFileByTitle(title string) string {
	var bestMatch string
	var bestScore float64

	normalizedTitle := s.normalizeTitleForComparison(title)

	if s.useTreeSnapshot() {
		t := s.treeSnapshot()
		for _, p := range t.paths {
			if similarity := s.calculateTitleSimilarity(normalizedTitle, t.title(s, p)); similarity > bestScore && similarity > 0.6 {
				bestScore, bestMatch = similarity, p
			}
		}
		return bestMatch
	}

	filepath.Walk(s.GetMediaPath(), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}

		if !info.IsDir() && s.isVideoFile(path) {
			// Extract title from filename
			metadata := s.extractMetadataWithCache(path)
			if metadata.Title != "" {
				normalizedFileTitle := s.normalizeTitleForComparison(metadata.Title)
				similarity := s.calculateTitleSimilarity(normalizedTitle, normalizedFileTitle)

				if similarity > bestScore && similarity > 0.6 { // 60% similarity threshold
					bestScore = similarity
					bestMatch = path
				}
			}
		}

		return nil
	})

	return bestMatch
}

// findBestPathMatch finds the best matching media from a list based on path similarity
func (s *MediaScanner) findBestPathMatch(filename string, mediaList []models.Media) *models.Media {
	if len(mediaList) == 0 {
		return nil
	}

	// If only one match, return it
	if len(mediaList) == 1 {
		return &mediaList[0]
	}

	// Find the best match based on path similarity and file existence
	var bestMatch *models.Media
	bestScore := -1

	for i := range mediaList {
		media := &mediaList[i]

		// Check if file exists at the stored path
		if _, err := os.Stat(media.FilePath); err == nil {
			// File exists, this is likely the correct match
			return media
		}

		// Calculate path similarity score
		score := s.calculatePathSimilarity(filename, media.FilePath)
		if score > bestScore {
			bestScore = score
			bestMatch = media
		}
	}

	return bestMatch
}

// calculatePathSimilarity calculates similarity between filename and stored path
func (s *MediaScanner) calculatePathSimilarity(filename, storedPath string) int {
	score := 0

	// Same filename gets base score
	if filepath.Base(storedPath) == filename {
		score += 10
	}

	// Similar directory structure gets bonus points
	currentMediaPath := strings.ToLower(s.GetMediaPath())
	storedDir := strings.ToLower(filepath.Dir(storedPath))

	// Check for common directory patterns
	commonPatterns := []string{"movies", "films", "videos", "media"}
	for _, pattern := range commonPatterns {
		if strings.Contains(currentMediaPath, pattern) && strings.Contains(storedDir, pattern) {
			score += 2
		}
	}

	return score
}
