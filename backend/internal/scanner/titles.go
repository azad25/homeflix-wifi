package scanner

import (
	"log"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"homeflix-backend/internal/models"
)

// getCachedMetadata retrieves cached metadata and converts to FileMetadata
func (s *MediaScanner) getCachedMetadata(filePath string) *FileMetadata {
	cached, exists := s.GetMetadataCacheEntry(filePath)
	if !exists {
		return nil
	}
	// Convert models.Media to FileMetadata
	genres := []string{}
	if len(cached.Genres) > 0 {
		for _, genre := range cached.Genres {
			genres = append(genres, genre.Name)
		}
	}

	season := 0
	if cached.Season != nil {
		season = *cached.Season
	}

	episode := 0
	if cached.Episode != nil {
		episode = *cached.Episode
	}

	return &FileMetadata{
		Title:       cached.Title,
		Type:        cached.Type,
		Quality:     cached.Quality,
		SeriesTitle: "", // Not stored in models.Media
		Season:      season,
		Episode:     episode,
		Year:        cached.Year,
		Genres:      genres,
	}
}

// extractMetadataWithCacheLocal extracts metadata with local caching
func (s *MediaScanner) extractMetadataWithCacheLocal(filePath string) *FileMetadata {
	return s.extractMetadataWithCache(filePath)
}

// extractMetadataWithCache uses caching to speed up metadata extraction
func (s *MediaScanner) extractMetadataWithCache(filePath string) *FileMetadata {
	// Check cache first
	if cachedMetadata := s.getCachedMetadata(filePath); cachedMetadata != nil {
		return cachedMetadata
	}

	// Extract metadata from path
	return s.extractMetadataFromPath(filePath)
}

func (s *MediaScanner) extractGenresFromPath(path, title string) []string {
	var genres []string
	pathLower := strings.ToLower(path)
	titleLower := strings.ToLower(title)

	// Genre keywords to look for in path and title
	genreKeywords := map[string][]string{
		"Action":      {"action", "fight", "martial", "combat", "war", "battle"},
		"Comedy":      {"comedy", "funny", "humor", "laugh", "comic"},
		"Drama":       {"drama", "dramatic", "emotional"},
		"Horror":      {"horror", "scary", "terror", "nightmare", "zombie", "ghost"},
		"Romance":     {"romance", "romantic", "love", "wedding"},
		"Sci-Fi":      {"sci-fi", "science", "fiction", "space", "alien", "future", "robot"},
		"Fantasy":     {"fantasy", "magic", "wizard", "dragon", "fairy", "mythical"},
		"Thriller":    {"thriller", "suspense", "mystery", "detective"},
		"Crime":       {"crime", "criminal", "police", "detective", "murder", "heist"},
		"Adventure":   {"adventure", "quest", "journey", "expedition"},
		"Animation":   {"animation", "animated", "cartoon", "anime"},
		"Documentary": {"documentary", "docu", "real", "true", "biography"},
		"Family":      {"family", "kids", "children", "disney"},
		"Music":       {"music", "musical", "concert", "band", "singer"},
		"Western":     {"western", "cowboy", "wild west", "frontier"},
		"Sport":       {"sport", "football", "basketball", "soccer", "boxing", "racing"},
	}

	// Check for genre keywords in path and title
	for genre, keywords := range genreKeywords {
		for _, keyword := range keywords {
			if strings.Contains(pathLower, keyword) || strings.Contains(titleLower, keyword) {
				genres = append(genres, genre)
				break // Only add each genre once
			}
		}
	}

	// If no genres found, assign a default based on file location or type
	if len(genres) == 0 {
		if strings.Contains(pathLower, "movie") {
			genres = append(genres, "Drama") // Default for movies
		} else if strings.Contains(pathLower, "tv") || strings.Contains(pathLower, "series") {
			genres = append(genres, "Drama") // Default for TV shows
		} else {
			genres = append(genres, "Drama") // Fallback default
		}
	}

	return genres
}

// enhanceSequelTitleDetection improves title detection for sequels and numbered movies
func (s *MediaScanner) enhanceSequelTitleDetection(title, path string) string {
	if title == "" {
		return title
	}

	// Get the original filename for reference
	filename := filepath.Base(path)
	filename = strings.TrimSuffix(filename, filepath.Ext(filename))

	// Common sequel patterns to detect and preserve
	sequelPatterns := []struct {
		pattern     string
		description string
	}{
		{`(?i)\b(\w+)\s+(\d{1,2})\b`, "Direct sequel number (Movie 2)"},
		{`(?i)\b(\w+)\s+(II|III|IV|V|VI|VII|VIII|IX|X)\b`, "Roman numeral sequels"},
		{`(?i)\b(\w+)\s+(Part|Chapter|Episode|Volume)\s+(\d{1,2})\b`, "Part/Chapter sequels"},
		{`(?i)\b(Table|Ocean's|Fast)\s+(No|&)\s+(\d{1,2})\b`, "Numbered titles"},
		{`(?i)\b(\w+)\s+(Rise|Return|Revenge|Dawn|War|Dark|Last|Final)\s+of\s+`, "Subtitle sequels"},
		{`(?i)\b(\w+)\s+(Legacy|Returns|Forever|Begins|Rises|Reloaded|Revolutions)\b`, "Named sequels"},
	}

	// Check if the current title is missing sequel information that exists in filename
	for _, sp := range sequelPatterns {
		re := regexp.MustCompile(sp.pattern)

		// Check if filename has sequel pattern but title doesn't
		filenameMatches := re.FindStringSubmatch(filename)
		titleMatches := re.FindStringSubmatch(title)

		if len(filenameMatches) > 0 && len(titleMatches) == 0 {
			// Filename has sequel info but title doesn't - try to restore it
			log.Printf("🔍 Found sequel pattern in filename: %s (%s)", filenameMatches[0], sp.description)

			// Try to intelligently add the sequel information to the title
			if len(filenameMatches) >= 3 {
				// For patterns with multiple groups, reconstruct the sequel part
				sequelPart := strings.Join(filenameMatches[1:], " ")
				if !strings.Contains(title, sequelPart) {
					title = title + " " + sequelPart
					log.Printf("🔄 Enhanced title with sequel info: %s", title)
				}
			}
		}
	}

	// Special handling for common franchise patterns
	franchisePatterns := map[string][]string{
		"Terminator": {"Salvation", "Rise of The Machines", "Genisys", "Dark Fate", "Judgment Day"},
		"Shrek":      {"2", "the Third", "Forever After"},
		"Fast":       {"Furious", "Five", "Six", "Seven", "Eight", "Nine", "Ten", "X"},
		"Mission":    {"Impossible", "II", "III", "Ghost Protocol", "Rogue Nation", "Fallout"},
		"John Wick":  {"2", "3", "4", "Chapter 2", "Chapter 3", "Chapter 4"},
	}

	// Check if this might be part of a known franchise
	for franchise, sequels := range franchisePatterns {
		if strings.Contains(strings.ToLower(filename), strings.ToLower(franchise)) {
			for _, sequel := range sequels {
				if strings.Contains(strings.ToLower(filename), strings.ToLower(sequel)) &&
					!strings.Contains(strings.ToLower(title), strings.ToLower(sequel)) {
					title = franchise + " " + sequel
					log.Printf("🎬 Detected franchise sequel: %s", title)
					break
				}
			}
		}
	}

	// Clean up any double spaces and trim
	title = regexp.MustCompile(`\s+`).ReplaceAllString(title, " ")
	title = strings.TrimSpace(title)

	return title
}

// simpleCleanTitle provides a basic, conservative title cleaning
func (s *MediaScanner) simpleCleanTitle(title string) string {
	// Replace separators with spaces
	cleaned := strings.ReplaceAll(title, ".", " ")
	cleaned = strings.ReplaceAll(cleaned, "_", " ")
	cleaned = strings.ReplaceAll(cleaned, "-", " ")

	// Extract year first before cutting
	yearPattern := regexp.MustCompile(`\b(19|20)\d{2}\b`)
	yearMatches := yearPattern.FindAllString(cleaned, -1)
	var extractedYear string
	if len(yearMatches) > 0 {
		extractedYear = yearMatches[len(yearMatches)-1]
	}

	// Find the first occurrence of common quality indicators and cut there
	cutPattern := regexp.MustCompile(`(?i)\s*(1080p|2160p|720p|4K|HD|BluRay|WEB|x264|x265|YIFY|YTS|RARBG)`)
	cutIndex := cutPattern.FindStringIndex(cleaned)
	if cutIndex != nil {
		cleaned = cleaned[:cutIndex[0]]
	}

	// Remove year from middle but preserve for end
	cleaned = yearPattern.ReplaceAllString(cleaned, " ")

	// Clean up spaces
	cleaned = regexp.MustCompile(`\s+`).ReplaceAllString(cleaned, " ")
	cleaned = strings.TrimSpace(cleaned)

	// Title case
	if cleaned != "" {
		words := strings.Fields(cleaned)
		for i, word := range words {
			if len(word) > 0 {
				words[i] = strings.ToUpper(string(word[0])) + strings.ToLower(word[1:])
			}
		}
		cleaned = strings.Join(words, " ")
	}

	// Add year back if we found one
	if extractedYear != "" && cleaned != "" {
		cleaned = cleaned + " (" + extractedYear + ")"
	}

	return cleaned
}

// extractMetadataWithAI extracts metadata from file path with caching
func (s *MediaScanner) extractMetadataWithAI(filePath string) *FileMetadata {
	cachedMetadata := s.getCachedMetadata(filePath)
	if cachedMetadata != nil {
		return cachedMetadata
	}

	// Extract metadata
	extractedMetadata := s.extractMetadataFromPath(filePath)

	// Cache the extracted metadata - convert FileMetadata to models.Media
	season := extractedMetadata.Season
	episode := extractedMetadata.Episode
	mediaModel := &models.Media{
		Title:   extractedMetadata.Title,
		Type:    extractedMetadata.Type,
		Quality: extractedMetadata.Quality,
		Season:  &season,
		Episode: &episode,
		Year:    extractedMetadata.Year,
	}
	s.SetMetadataCache(filePath, mediaModel)

	return extractedMetadata
}

// extractMetadataFromPath extracts metadata from file path
func (s *MediaScanner) extractMetadataFromPath(path string) *FileMetadata {
	filename := filepath.Base(path)

	metadata := &FileMetadata{
		Type:    "movie", // Default type
		Quality: "1080p", // Default quality
	}

	// Extract title from filename
	if s.GetTMDBService() != nil {
		metadata.Title = s.GetTMDBService().CleanTitle(filename)
	} else {
		metadata.Title = s.cleanTitle(filename)
	}

	// Detect if it's a TV series episode (enhanced with path-based detection)
	// Only classify as episode if BOTH filename AND path indicate it's an episode
	isEpisodeByFilename := s.isEpisodeFile(filename)
	isEpisodeByPath := s.isEpisodeFromPath(path)

	if isEpisodeByFilename && isEpisodeByPath {
		metadata.Type = "episode"
		metadata.SeriesTitle, metadata.Season, metadata.Episode = s.extractEpisodeInfoFromPath(path)
	} else if isEpisodeByFilename && !isEpisodeByPath {
		// Filename suggests episode but path doesn't - likely a movie with episode-like naming
		// Keep as movie but extract episode info for potential use
		seriesTitle, season, episode := s.extractEpisodeInfoFromPath(path)
		if seriesTitle == "" || season == 0 {
			// No valid series info found, definitely a movie
			metadata.Type = "movie"
		} else {
			metadata.Type = "episode"
			metadata.SeriesTitle, metadata.Season, metadata.Episode = seriesTitle, season, episode
		}
	}

	// Extract quality from filename
	metadata.Quality = s.extractQuality(filename)

	// Extract year from filename
	metadata.Year = s.extractYear(filename)
	if metadata.Type == "movie" {
		metadata.Title = tidyMovieTitle(metadata.Title)
	}

	// Extract genres from path
	metadata.Genres = s.extractGenresFromPath(path, metadata.Title)

	return metadata
}

// isEpisodeFile checks if filename indicates a TV episode
func (s *MediaScanner) isEpisodeFile(filename string) bool {
	patterns := []string{
		`[Ss]\d{2}\s*[Ee]\d{2}`, // S01E01 or S01 E01 format (with or without space)
		`\d{1,2}x\d{2}`,         // 1x01 format
		`Episode\s*\d+`,         // Episode 1 format
	}

	for _, pattern := range patterns {
		if matched, _ := regexp.MatchString(pattern, filename); matched {
			return true
		}
	}

	return false
}

// isEpisodeFromPath checks if the file path indicates a TV episode based on folder structure
func (s *MediaScanner) isEpisodeFromPath(fullPath string) bool {
	pathParts := strings.Split(filepath.Dir(fullPath), string(filepath.Separator))

	// Look for season folder patterns in the path
	for _, part := range pathParts {
		seasonPatterns := []string{
			`^[Ss]eason\s*\d+$`,
			`^[Ss]\d+$`,
			`^Season\s*\d+$`,
			`\b[Ss]\d{2}\b`,       // Match S01, S02, etc. anywhere in folder name (e.g., "Panchayat S04 (2025)")
			`\b[Ss]eason\s*\d+\b`, // Match "Season 1" anywhere in folder name
		}

		for _, pattern := range seasonPatterns {
			if matched, _ := regexp.MatchString(pattern, part); matched {
				return true
			}
		}
	}

	// Additional check: if file is in root media directory, it's likely a movie
	mediaPath := s.GetMediaPath()
	relPath, _ := filepath.Rel(mediaPath, fullPath)
	pathDepth := len(strings.Split(relPath, string(filepath.Separator)))

	// If file is directly in media root or one level deep without season folders, treat as movie
	if pathDepth <= 2 {
		return false
	}

	return false
}

// extractEpisodeInfo extracts series title, season, and episode from filename and path
func (s *MediaScanner) extractEpisodeInfo(filename string) (string, int, int) {
	// S01E01 format (with or without space)
	re := regexp.MustCompile(`(.+?)[Ss](\d{2})\s*[Ee](\d{2})`)
	matches := re.FindStringSubmatch(filename)
	if len(matches) == 4 {
		seriesTitle := s.cleanTitle(matches[1])
		season, _ := strconv.Atoi(matches[2])
		episode, _ := strconv.Atoi(matches[3])
		return seriesTitle, season, episode
	}

	// 1x01 format
	re = regexp.MustCompile(`(.+?)(\d{1,2})x(\d{2})`)
	matches = re.FindStringSubmatch(filename)
	if len(matches) == 4 {
		seriesTitle := s.cleanTitle(matches[1])
		season, _ := strconv.Atoi(matches[2])
		episode, _ := strconv.Atoi(matches[3])
		return seriesTitle, season, episode
	}

	return "", 0, 0
}

// extractEpisodeInfoFromPath extracts series title, season, and episode from full file path
func (s *MediaScanner) extractEpisodeInfoFromPath(fullPath string) (string, int, int) {
	// First try filename-based extraction
	filename := filepath.Base(fullPath)
	seriesTitle, season, episode := s.extractEpisodeInfo(filename)
	if seriesTitle != "" {
		return seriesTitle, season, episode
	}

	// If filename extraction failed, try path-based extraction
	pathParts := strings.Split(filepath.Dir(fullPath), string(filepath.Separator))

	// Look for season folder patterns
	var seasonNum int
	var seriesTitleFromPath string

	for i := len(pathParts) - 1; i >= 0; i-- {
		part := pathParts[i]

		// Check for season folder patterns
		seasonPatterns := []string{
			`[Ss]eason\s*(\d+)`,
			`[Ss](\d+)`,
			`Season\s*(\d+)`,
		}

		for _, pattern := range seasonPatterns {
			re := regexp.MustCompile(pattern)
			matches := re.FindStringSubmatch(part)
			if len(matches) >= 2 {
				seasonNum, _ = strconv.Atoi(matches[1])
				// Series title is likely the parent folder
				if i > 0 {
					seriesTitleFromPath = s.cleanTitle(pathParts[i-1])
				}
				break
			}
		}

		if seasonNum > 0 {
			break
		}
	}

	// Extract episode number from filename - only if we have season info
	var episodeNum int
	if seasonNum > 0 {
		episodePatterns := []string{
			`[Ee]pisode\s*(\d+)`,
			`[Ee]p\s*(\d+)`,
			`[Ee](\d+)`,
			`\b(\d{1,2})\b`, // 1-2 digit number (not years like 2019)
		}

		for _, pattern := range episodePatterns {
			re := regexp.MustCompile(pattern)
			matches := re.FindStringSubmatch(filename)
			if len(matches) >= 2 {
				num, _ := strconv.Atoi(matches[1])
				// Only accept reasonable episode numbers (1-999), not years
				if num >= 1 && num <= 999 {
					episodeNum = num
					break
				}
			}
		}
	}

	// If we found season info from path, use it
	if seasonNum > 0 && seriesTitleFromPath != "" {
		return seriesTitleFromPath, seasonNum, episodeNum
	}

	return "", 0, 0
}

// extractQuality extracts video quality from filename
func (s *MediaScanner) extractQuality(filename string) string {
	qualities := []string{"2160p", "1440p", "1080p", "720p", "480p", "360p"}

	for _, quality := range qualities {
		if strings.Contains(strings.ToLower(filename), strings.ToLower(quality)) {
			return quality
		}
	}

	return "1080p" // Default quality
}

// extractYear extracts year from filename
func (s *MediaScanner) extractYear(filename string) int {
	re := regexp.MustCompile(`\b(19|20)\d{2}\b`)
	matches := re.FindStringSubmatch(filename)
	if len(matches) > 0 {
		year, _ := strconv.Atoi(matches[0])
		return year
	}

	return 0
}

// cleanTitle cleans a title string while preserving important numbers and sequels
func (s *MediaScanner) cleanTitle(title string) string {
	// Remove file extension
	title = strings.TrimSuffix(title, filepath.Ext(title))

	// Replace common separators with spaces, but preserve important patterns first
	title = strings.ReplaceAll(title, ".", " ")
	title = strings.ReplaceAll(title, "_", " ")
	title = strings.ReplaceAll(title, "-", " ")

	// Remove technical patterns but preserve movie content
	patterns := []string{
		`\[\d{4}p\]`,                                 // Remove [1080p] in brackets
		`\b\d{4}p\b`,                                 // Remove standalone resolution like 1080p
		`\b(?i)(x264|x265|h264|h265|HEVC|AVC)\b`,     // Remove codecs
		`\b(?i)(BluRay|WEBRip|DVDRip|HDTV|WEB-DL)\b`, // Remove sources
		`\b(?i)(YTS|YIFY|RARBG|ETRG)\b`,              // Remove release groups
		`\[(?i)(YTS|YIFY|RARBG|ETRG).*?\]`,           // Remove release group brackets
		`\b(?i)(AAC|DDP|DD|5\.1|7\.1|Atmos)\b`,       // Remove audio formats
		`\b(?i)(10bit|8bit)\b`,                       // Remove bit depth
	}

	for _, pattern := range patterns {
		re := regexp.MustCompile(pattern)
		title = re.ReplaceAllString(title, " ")
	}

	// Remove year patterns (parenthesized at end OR standalone at end)
	yearPattern := regexp.MustCompile(`\s*\(\d{4}\)\s*$`)
	title = yearPattern.ReplaceAllString(title, "")
	standaloneYearPattern := regexp.MustCompile(`\s+(19|20)\d{2}\s*$`)
	title = standaloneYearPattern.ReplaceAllString(title, "")

	// Remove empty brackets and parentheses (but preserve content with meaningful info)
	emptyBrackets := []string{
		`\[\s*\]`, // Empty brackets
		`\(\s*\)`, // Empty parentheses
		`\{\s*\}`, // Empty braces
	}

	for _, pattern := range emptyBrackets {
		re := regexp.MustCompile(pattern)
		title = re.ReplaceAllString(title, " ")
	}

	// Clean up multiple spaces
	title = regexp.MustCompile(`\s+`).ReplaceAllString(title, " ")
	title = strings.TrimSpace(title)

	// Apply title case while preserving important patterns
	if title != "" {
		words := strings.Fields(title)
		for i, word := range words {
			if len(word) > 0 {
				// Preserve certain patterns in uppercase
				upperPatterns := []string{"II", "III", "IV", "V", "VI", "VII", "VIII", "IX", "X", "XI", "XII"}
				isRomanNumeral := false
				for _, pattern := range upperPatterns {
					if strings.ToUpper(word) == pattern {
						words[i] = pattern
						isRomanNumeral = true
						break
					}
				}

				// Don't change roman numerals or already processed words
				if !isRomanNumeral {
					words[i] = strings.ToUpper(string(word[0])) + strings.ToLower(word[1:])
				}
			}
		}
		title = strings.Join(words, " ")
	}

	return title
}

// titleNeedsCleaning checks if a title contains technical terms that need cleaning
func (s *MediaScanner) titleNeedsCleaning(title string) bool {
	technicalPatterns := []string{
		`\d{4}p`,                                 // Resolution like 1080p
		`(?i)(x264|x265|h264|h265|HEVC|AVC)`,     // Codecs
		`(?i)(BluRay|WEBRip|DVDRip|HDTV|WEB-DL)`, // Sources
		`(?i)(YTS|YIFY|RARBG|ETRG)`,              // Release groups
		`(?i)(AAC|DDP|DD|5\.1|7\.1|Atmos)`,       // Audio formats
		`(?i)(10bit|8bit)`,                       // Bit depth
		`\[.*?\]`,                                // Any brackets
	}

	for _, pattern := range technicalPatterns {
		if matched, _ := regexp.MatchString(pattern, title); matched {
			return true
		}
	}
	return false
}

// isSequelTitle checks if a title contains sequel indicators (numbers, roman numerals)
func (s *MediaScanner) isSequelTitle(title string) bool {
	sequelPatterns := []string{
		`\b(2|3|4|5|6|7|8|9|10)\b`,                           // Numbers 2-10
		`\b(II|III|IV|V|VI|VII|VIII|IX|X|XI|XII)\b`,          // Roman numerals
		`\b(Two|Three|Four|Five|Six|Seven|Eight|Nine|Ten)\b`, // Written numbers
		`\b(Part|Chapter)\s+\d+\b`,                           // Part/Chapter numbers
	}

	for _, pattern := range sequelPatterns {
		if matched, _ := regexp.MatchString(`(?i)`+pattern, title); matched {
			return true
		}
	}
	return false
}

var trailingYear = regexp.MustCompile(`^(.*\S)\s*[\(\[\{]?\s*\b(19|20)\d{2}\b.*$`)

// tidyMovieTitle drops a release year (and anything after it) left in a
// cleaned movie title: "Alien 2017" -> "Alien", "Arrival (1990) [" ->
// "Arrival". A year that is the whole title or its start ("1917",
// "2001 A Space Odyssey") is kept.
func tidyMovieTitle(t string) string {
	m := trailingYear.FindStringSubmatch(strings.TrimSpace(t))
	if m == nil {
		return t
	}
	out := strings.TrimRight(strings.TrimSpace(m[1]), " -_.([{")
	if out == "" {
		return t
	}
	return out
}
