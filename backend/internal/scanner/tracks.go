package scanner

import (
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"strconv"
	"strings"

	"homeflix-backend/internal/models"
	"homeflix-backend/internal/utils"
)

// processMediaTracks analyzes video file and extracts internal subtitle and audio tracks
func (s *MediaScanner) processMediaTracks(media *models.Media) error {
	if media.FilePath == "" {
		return nil
	}

	log.Printf("🎬 Analyzing tracks for: %s", filepath.Base(media.FilePath))

	// Store the stream profile (video/audio codec, container, bit depth) so
	// play-time streaming decisions are a DB lookup, never an ffprobe
	if s.streamProfileService != nil {
		if err := s.streamProfileService.EnsureProfile(media); err != nil {
			log.Printf("⚠️ Failed to store stream profile for %s: %v", media.Title, err)
		}
	}

	// Use ffprobe to get track information
	tracks, err := s.analyzeMediaTracks(media.FilePath)
	if err != nil {
		log.Printf("⚠️ Failed to analyze tracks for %s: %v", media.Title, err)
		return nil // Don't fail the entire process
	}

	// Process subtitle tracks
	for _, track := range tracks.SubtitleTracks {
		track.MediaID = media.ID

		// Check if track already exists
		existingTracks, _ := s.GetMediaService().GetSubtitleTracks(media.ID)
		exists := false
		for _, existing := range existingTracks {
			if existing.StreamIndex == track.StreamIndex && existing.TrackType == "internal" {
				exists = true
				break
			}
		}

		if !exists {
			err = s.GetMediaService().CreateSubtitleTrack(&track)
			if err != nil {
				log.Printf("⚠️ Failed to create subtitle track: %v", err)
			} else {
				log.Printf("✅ Added internal subtitle track: %s (stream %d)", track.Language, track.StreamIndex)
			}
		}
	}

	// Process audio tracks
	for _, track := range tracks.AudioTracks {
		track.MediaID = media.ID

		// Check if track already exists
		existingTracks, _ := s.GetMediaService().GetAudioTracks(media.ID)
		exists := false
		for _, existing := range existingTracks {
			if existing.StreamIndex == track.StreamIndex {
				exists = true
				break
			}
		}

		if !exists {
			err = s.GetMediaService().CreateAudioTrack(&track)
			if err != nil {
				log.Printf("⚠️ Failed to create audio track: %v", err)
			} else {
				log.Printf("✅ Added audio track: %s (stream %d, %dch)", track.Language, track.StreamIndex, track.Channels)
			}
		}
	}

	return nil
}

// MediaTracks holds the analyzed track information
type MediaTracks struct {
	SubtitleTracks []models.SubtitleTrack
	AudioTracks    []models.AudioTrack
}

// analyzeMediaTracks uses ffprobe to extract track information from media files
func (s *MediaScanner) analyzeMediaTracks(filePath string) (*MediaTracks, error) {
	defer probeSlot()() // ffprobe/ffmpeg: share the host with playback (governor)
	// Use ffprobe to get detailed stream information
	cmd := utils.NiceCommand("ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_streams",
		filePath)

	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe failed: %v", err)
	}

	// Parse ffprobe output
	var probeResult struct {
		Streams []struct {
			Index       int               `json:"index"`
			CodecType   string            `json:"codec_type"`
			CodecName   string            `json:"codec_name"`
			Tags        map[string]string `json:"tags"`
			Channels    int               `json:"channels"`
			SampleRate  string            `json:"sample_rate"`
			BitRate     string            `json:"bit_rate"`
			Disposition struct {
				Default         int `json:"default"`
				Forced          int `json:"forced"`
				HearingImpaired int `json:"hearing_impaired"`
			} `json:"disposition"`
		} `json:"streams"`
	}

	err = json.Unmarshal(output, &probeResult)
	if err != nil {
		return nil, fmt.Errorf("failed to parse ffprobe output: %v", err)
	}

	tracks := &MediaTracks{
		SubtitleTracks: []models.SubtitleTrack{},
		AudioTracks:    []models.AudioTrack{},
	}

	subtitleIndex := 0
	audioIndex := 0

	for _, stream := range probeResult.Streams {
		switch stream.CodecType {
		case "subtitle":
			language := s.extractLanguageFromTags(stream.Tags)
			title := s.extractTitleFromTags(stream.Tags, language, "subtitle")

			track := models.SubtitleTrack{
				StreamIndex: subtitleIndex, // Use subtitle-specific index for ffmpeg extraction
				Language:    language,
				Title:       title,
				CodecName:   stream.CodecName,
				TrackType:   "internal",
				IsDefault:   stream.Disposition.Default == 1,
				IsForced:    stream.Disposition.Forced == 1,
				IsHearing:   stream.Disposition.HearingImpaired == 1,
			}

			tracks.SubtitleTracks = append(tracks.SubtitleTracks, track)
			subtitleIndex++

		case "audio":
			language := s.extractLanguageFromTags(stream.Tags)
			title := s.extractTitleFromTags(stream.Tags, language, "audio")

			sampleRate := 0
			if stream.SampleRate != "" {
				sampleRate, _ = strconv.Atoi(stream.SampleRate)
			}

			bitrate := 0
			if stream.BitRate != "" {
				bitrate, _ = strconv.Atoi(stream.BitRate)
			}

			track := models.AudioTrack{
				StreamIndex: audioIndex, // Use audio-specific index
				Language:    language,
				Title:       title,
				CodecName:   stream.CodecName,
				Channels:    stream.Channels,
				SampleRate:  sampleRate,
				Bitrate:     bitrate,
				TrackType:   "internal",
				IsDefault:   stream.Disposition.Default == 1,
			}

			tracks.AudioTracks = append(tracks.AudioTracks, track)
			audioIndex++
		}
	}

	return tracks, nil
}

// extractLanguageFromTags extracts language from ffprobe tags
func (s *MediaScanner) extractLanguageFromTags(tags map[string]string) string {
	// Check various tag keys for language information
	languageKeys := []string{"language", "lang", "LANGUAGE", "LANG"}

	for _, key := range languageKeys {
		if lang, exists := tags[key]; exists && lang != "" {
			return s.normalizeLanguage(lang)
		}
	}

	return "Unknown"
}

// extractTitleFromTags extracts title from ffprobe tags
func (s *MediaScanner) extractTitleFromTags(tags map[string]string, language, trackType string) string {
	// Check various tag keys for title information
	titleKeys := []string{"title", "TITLE", "handler_name", "HANDLER_NAME"}

	for _, key := range titleKeys {
		if title, exists := tags[key]; exists && title != "" {
			return title
		}
	}

	// Generate default title
	if trackType == "audio" {
		return fmt.Sprintf("%s Audio", language)
	}
	return fmt.Sprintf("%s Subtitles", language)
}

// normalizeLanguage converts language codes to full language names
func (s *MediaScanner) normalizeLanguage(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))

	languageMap := map[string]string{
		"en":  "English",
		"eng": "English",
		"es":  "Spanish",
		"spa": "Spanish",
		"fr":  "French",
		"fre": "French",
		"de":  "German",
		"ger": "German",
		"it":  "Italian",
		"ita": "Italian",
		"pt":  "Portuguese",
		"por": "Portuguese",
		"ru":  "Russian",
		"rus": "Russian",
		"ja":  "Japanese",
		"jpn": "Japanese",
		"ko":  "Korean",
		"kor": "Korean",
		"zh":  "Chinese",
		"chi": "Chinese",
		"ar":  "Arabic",
		"ara": "Arabic",
		"nl":  "Dutch",
		"dut": "Dutch",
		"sv":  "Swedish",
		"swe": "Swedish",
		"no":  "Norwegian",
		"nor": "Norwegian",
		"da":  "Danish",
		"dan": "Danish",
		"fi":  "Finnish",
		"fin": "Finnish",
		"pl":  "Polish",
		"pol": "Polish",
		"cs":  "Czech",
		"cze": "Czech",
		"hu":  "Hungarian",
		"hun": "Hungarian",
		"tr":  "Turkish",
		"tur": "Turkish",
		"he":  "Hebrew",
		"heb": "Hebrew",
		"hi":  "Hindi",
		"hin": "Hindi",
		"th":  "Thai",
		"tha": "Thai",
		"vi":  "Vietnamese",
		"vie": "Vietnamese",
	}

	if fullName, exists := languageMap[lang]; exists {
		return fullName
	}

	// If not found, capitalize first letter
	if len(lang) > 0 {
		return strings.ToUpper(lang[:1]) + lang[1:]
	}

	return "Unknown"
}
