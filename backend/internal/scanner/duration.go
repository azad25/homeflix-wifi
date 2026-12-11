package scanner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"homeflix-backend/internal/models"
	"homeflix-backend/internal/utils"
)

func (s *MediaScanner) extractVideoMetadata(media *models.Media, path string) error {
	defer probeSlot()() // ffprobe/ffmpeg: share the host with playback (governor)
	// Use FFprobe to extract video metadata
	cmd := utils.NiceCommand("ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		path)

	output, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("failed to run ffprobe: %v", err)
	}

	var probeData struct {
		Format struct {
			Duration string `json:"duration"`
			Size     string `json:"size"`
			BitRate  string `json:"bit_rate"`
		} `json:"format"`
		Streams []struct {
			CodecType string `json:"codec_type"`
			CodecName string `json:"codec_name"`
			Width     int    `json:"width"`
			Height    int    `json:"height"`
			BitRate   string `json:"bit_rate"`
			Duration  string `json:"duration"`
		} `json:"streams"`
	}

	if err := json.Unmarshal(output, &probeData); err != nil {
		return fmt.Errorf("failed to parse ffprobe output: %v", err)
	}

	// Extract duration and convert to seconds with robust fallbacks
	var durationSeconds int

	// Try to get duration from format first
	if probeData.Format.Duration != "" && probeData.Format.Duration != "N/A" {
		if duration, err := strconv.ParseFloat(probeData.Format.Duration, 64); err == nil && duration > 0 {
			durationSeconds = int(duration)
			log.Printf("📏 Duration from format: %.2f seconds for %s", duration, filepath.Base(path))
		}
	}

	// If format duration failed, try to get from video stream
	if durationSeconds == 0 {
		for _, stream := range probeData.Streams {
			if stream.CodecType == "video" {
				// Try to extract duration from video stream if available
				if stream.Duration != "" && stream.Duration != "N/A" {
					if duration, err := strconv.ParseFloat(stream.Duration, 64); err == nil && duration > 0 {
						durationSeconds = int(duration)
						log.Printf("📏 Duration from video stream: %.2f seconds for %s", duration, filepath.Base(path))
						break
					}
				}
			}
		}
	}

	// If still no duration, try alternative ffprobe command with different parameters
	if durationSeconds == 0 {
		log.Printf("⚠️ No duration found in standard probe, trying alternative method for %s", filepath.Base(path))

		altCmd := utils.NiceCommand("ffprobe",
			"-v", "error",
			"-show_entries", "format=duration",
			"-of", "csv=p=0",
			path)

		if altOutput, err := altCmd.Output(); err == nil {
			durationStr := strings.TrimSpace(string(altOutput))
			if durationStr != "" && durationStr != "N/A" {
				if duration, err := strconv.ParseFloat(durationStr, 64); err == nil && duration > 0 {
					durationSeconds = int(duration)
					log.Printf("📏 Duration from alternative probe: %.2f seconds for %s", duration, filepath.Base(path))
				}
			}
		}
	}

	// Final fallback: estimate duration from file size and bitrate
	if durationSeconds == 0 {
		log.Printf("⚠️ Still no duration, attempting estimation for %s", filepath.Base(path))

		// Get file size
		if stat, err := os.Stat(path); err == nil {
			fileSize := stat.Size()

			// Try to get bitrate from format
			if probeData.Format.BitRate != "" {
				if bitrate, err := strconv.ParseInt(probeData.Format.BitRate, 10, 64); err == nil && bitrate > 0 {
					// Duration = (file_size_in_bits) / bitrate
					estimatedDuration := (fileSize * 8) / bitrate
					if estimatedDuration > 60 && estimatedDuration < 86400 { // Between 1 minute and 24 hours
						durationSeconds = int(estimatedDuration)
						log.Printf("📏 Estimated duration from file size and bitrate: %d seconds for %s", durationSeconds, filepath.Base(path))
					}
				}
			}
		}
	}

	// ULTIMATE FALLBACK: Use ffmpeg to actually play and measure duration
	if durationSeconds == 0 {
		log.Printf("🚨 CRITICAL: No duration found by any method, using ffmpeg measurement for %s", filepath.Base(path))
		durationSeconds = s.measureVideoDurationWithFFmpeg(path)
	}

	// PENULTIMATE FALLBACK: Try frame counting method
	if durationSeconds == 0 {
		log.Printf("🚨 CRITICAL: Trying frame counting method for %s", filepath.Base(path))
		durationSeconds = s.estimateDurationByFrameCounting(path)
	}

	// ABSOLUTE FINAL FALLBACK: Estimate based on file size with standard video assumptions
	if durationSeconds == 0 {
		log.Printf("🚨 EMERGENCY: All methods failed, using file size estimation for %s", filepath.Base(path))
		if stat, err := os.Stat(path); err == nil {
			fileSize := stat.Size()
			// Use multiple bitrate assumptions for better estimation
			estimations := []int64{
				(fileSize * 8) / (1 * 1024 * 1024), // 1 Mbps
				(fileSize * 8) / (2 * 1024 * 1024), // 2 Mbps
				(fileSize * 8) / (4 * 1024 * 1024), // 4 Mbps
				(fileSize * 8) / (8 * 1024 * 1024), // 8 Mbps
			}

			// Choose the most reasonable estimation (between 5 minutes and 4 hours)
			for _, est := range estimations {
				if est >= 300 && est <= 14400 { // 5 minutes to 4 hours
					durationSeconds = int(est)
					log.Printf("📏 Emergency file size estimation: %d seconds (%.1f MB file, assumed bitrate) for %s",
						durationSeconds, float64(fileSize)/(1024*1024), filepath.Base(path))
					break
				}
			}

			// If still no reasonable estimate, use middle ground
			if durationSeconds == 0 {
				durationSeconds = int(estimations[1]) // Use 2 Mbps assumption
				if durationSeconds < 60 {
					durationSeconds = 1800 // 30 minutes minimum
				}
				if durationSeconds > 14400 {
					durationSeconds = 7200 // 2 hours maximum
				}
				log.Printf("📏 Emergency fallback estimation: %d seconds for %s", durationSeconds, filepath.Base(path))
			}
		}
	}

	// Set the duration, ensuring it's never 0 for valid video files
	if durationSeconds > 0 {
		media.Duration = durationSeconds
		log.Printf("✅ Final duration set: %d seconds (%.2f minutes) for %s", durationSeconds, float64(durationSeconds)/60.0, filepath.Base(path))
	} else {
		// Last resort: set a minimum duration to prevent 0 duration
		media.Duration = 60 // 1 minute default
		log.Printf("⚠️ Could not determine duration, setting default 60 seconds for %s", filepath.Base(path))
	}

	// Extract video stream information
	for _, stream := range probeData.Streams {
		if stream.CodecType == "video" {
			media.Codec = stream.CodecName
			if stream.Width > 0 && stream.Height > 0 {
				media.Resolution = fmt.Sprintf("%dx%d", stream.Width, stream.Height)
			}
			if bitrate, err := strconv.Atoi(stream.BitRate); err == nil {
				media.Bitrate = bitrate
			}
			break
		}
	}

	return nil
}

// measureVideoDurationWithFFmpeg uses ffmpeg to actually measure video duration by processing
func (s *MediaScanner) measureVideoDurationWithFFmpeg(path string) int {
	// Called from extractVideoMetadata, which already holds a scan slot.
	log.Printf("🎬 Measuring video duration with FFmpeg for: %s", filepath.Base(path))

	// Method 1: Use ffmpeg with null output to measure duration
	cmd := utils.NiceCommand("ffmpeg",
		"-i", path,
		"-f", "null",
		"-",
		"-v", "error",
		"-stats")

	// Capture stderr where ffmpeg outputs progress information
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	// Set timeout to prevent hanging (10 min for large files - this decodes the entire file)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd = exec.CommandContext(ctx, cmd.Args[0], cmd.Args[1:]...)
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err == nil {
		// Parse the stderr output for duration information
		output := stderr.String()
		if duration := s.parseDurationFromFFmpegOutput(output); duration > 0 {
			log.Printf("📏 FFmpeg measurement successful: %d seconds for %s", duration, filepath.Base(path))
			return duration
		}
	}

	// Method 2: Use ffmpeg with very fast preset to get duration
	cmd2 := utils.NiceCommand("ffmpeg",
		"-i", path,
		"-t", "1", // Only process 1 second
		"-f", "null",
		"-",
		"-v", "quiet",
		"-stats")

	var stderr2 bytes.Buffer
	cmd2.Stderr = &stderr2

	ctx2, cancel2 := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel2()
	cmd2 = exec.CommandContext(ctx2, cmd2.Args[0], cmd2.Args[1:]...)
	cmd2.Stderr = &stderr2

	if err := cmd2.Run(); err == nil {
		output := stderr2.String()
		if duration := s.parseDurationFromFFmpegOutput(output); duration > 0 {
			log.Printf("📏 FFmpeg quick measurement successful: %d seconds for %s", duration, filepath.Base(path))
			return duration
		}
	}

	// Method 3: Use mediainfo as alternative if available
	if duration := s.measureWithMediaInfo(path); duration > 0 {
		return duration
	}

	log.Printf("❌ All FFmpeg measurement methods failed for %s", filepath.Base(path))
	return 0
}

// parseDurationFromFFmpegOutput extracts duration from ffmpeg stderr output
func (s *MediaScanner) parseDurationFromFFmpegOutput(output string) int {
	// Look for patterns like "Duration: 01:23:45.67" or "time=01:23:45.67"
	patterns := []string{
		`Duration: (\d{2}):(\d{2}):(\d{2})\.(\d{2})`,
		`time=(\d{2}):(\d{2}):(\d{2})\.(\d{2})`,
		`Duration: (\d{2}):(\d{2}):(\d{2})`,
		`time=(\d{2}):(\d{2}):(\d{2})`,
	}

	for _, pattern := range patterns {
		re := regexp.MustCompile(pattern)
		matches := re.FindStringSubmatch(output)
		if len(matches) >= 4 {
			hours, _ := strconv.Atoi(matches[1])
			minutes, _ := strconv.Atoi(matches[2])
			seconds, _ := strconv.Atoi(matches[3])

			totalSeconds := hours*3600 + minutes*60 + seconds
			if totalSeconds > 0 {
				return totalSeconds
			}
		}
	}

	return 0
}

// measureWithMediaInfo tries to use mediainfo command if available
func (s *MediaScanner) measureWithMediaInfo(path string) int {
	// Try mediainfo command
	cmd := exec.Command("mediainfo", "--Inform=General;%Duration%", path)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd = exec.CommandContext(ctx, cmd.Args[0], cmd.Args[1:]...)

	output, err := cmd.Output()
	if err != nil {
		return 0 // mediainfo not available or failed
	}

	durationStr := strings.TrimSpace(string(output))
	if durationStr == "" {
		return 0
	}

	// mediainfo returns duration in milliseconds
	if durationMs, err := strconv.ParseInt(durationStr, 10, 64); err == nil {
		durationSeconds := int(durationMs / 1000)
		if durationSeconds > 0 {
			log.Printf("📏 MediaInfo measurement successful: %d seconds for %s", durationSeconds, filepath.Base(path))
			return durationSeconds
		}
	}

	return 0
}

// estimateDurationByFrameCounting uses ffmpeg to count frames and estimate duration
func (s *MediaScanner) estimateDurationByFrameCounting(path string) int {
	log.Printf("🎞️ Attempting frame counting duration estimation for: %s", filepath.Base(path))

	// Use ffmpeg to get frame count and frame rate
	cmd := utils.NiceCommand("ffprobe",
		"-v", "error",
		"-select_streams", "v:0",
		"-count_frames",
		"-show_entries", "stream=nb_frames,r_frame_rate",
		"-of", "csv=p=0",
		path)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd = exec.CommandContext(ctx, cmd.Args[0], cmd.Args[1:]...)

	output, err := cmd.Output()
	if err != nil {
		log.Printf("⚠️ Frame counting failed for %s: %v", filepath.Base(path), err)
		return 0
	}

	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(lines) < 1 {
		return 0
	}

	parts := strings.Split(lines[0], ",")
	if len(parts) < 2 {
		return 0
	}

	// Parse frame count
	frameCount, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || frameCount <= 0 {
		return 0
	}

	// Parse frame rate (format: "25/1" or "29.97")
	frameRateStr := strings.TrimSpace(parts[1])
	var frameRate float64

	if strings.Contains(frameRateStr, "/") {
		rateParts := strings.Split(frameRateStr, "/")
		if len(rateParts) == 2 {
			num, err1 := strconv.ParseFloat(rateParts[0], 64)
			den, err2 := strconv.ParseFloat(rateParts[1], 64)
			if err1 == nil && err2 == nil && den != 0 {
				frameRate = num / den
			}
		}
	} else {
		frameRate, _ = strconv.ParseFloat(frameRateStr, 64)
	}

	if frameRate <= 0 || frameRate > 120 { // Sanity check
		frameRate = 25.0 // Default assumption
	}

	// Calculate duration: frames / fps
	duration := int(float64(frameCount) / frameRate)

	if duration > 10 && duration < 86400 { // Between 10 seconds and 24 hours
		log.Printf("📏 Frame counting successful: %d frames at %.2f fps = %d seconds for %s",
			frameCount, frameRate, duration, filepath.Base(path))
		return duration
	}

	log.Printf("⚠️ Frame counting gave unrealistic duration (%d seconds) for %s", duration, filepath.Base(path))
	return 0
}

// FixZeroDurations scans all media with 0 duration and attempts to fix them
func (s *MediaScanner) FixZeroDurations() error {
	log.Printf("🔧 Starting zero duration fix scan...")

	// Get all media with 0 duration
	mediaList, err := s.GetMediaService().GetAllMedia()
	if err != nil {
		return fmt.Errorf("failed to query all media: %v", err)
	}

	// Filter for media with 0 duration
	var zeroDurationMedia []models.Media
	for _, media := range mediaList {
		if media.Duration == 0 {
			zeroDurationMedia = append(zeroDurationMedia, media)
		}
	}
	mediaList = zeroDurationMedia

	if len(mediaList) == 0 {
		log.Printf("✅ No media with zero duration found")
		return nil
	}

	log.Printf("🔍 Found %d media items with zero duration, attempting to fix...", len(mediaList))

	fixed := 0
	failed := 0

	for _, media := range mediaList {
		// Check if file still exists
		if _, err := os.Stat(media.FilePath); os.IsNotExist(err) {
			log.Printf("⚠️ File no longer exists, skipping: %s", media.FilePath)
			continue
		}

		log.Printf("🔧 Fixing duration for: %s", media.Title)

		// Extract video metadata to get duration
		if err := s.extractVideoMetadata(&media, media.FilePath); err != nil {
			log.Printf("❌ Failed to extract metadata for %s: %v", media.Title, err)
			failed++
			continue
		}

		// Update the media in database
		if err := s.GetMediaService().UpdateMedia(&media); err != nil {
			log.Printf("❌ Failed to update media %s: %v", media.Title, err)
			failed++
			continue
		}

		log.Printf("✅ Fixed duration for %s: %d seconds (%.2f minutes)", media.Title, media.Duration, float64(media.Duration)/60.0)
		fixed++
	}

	log.Printf("🔧 Duration fix complete: %d fixed, %d failed", fixed, failed)
	return nil
}

// getVideoDurationSeconds gets video duration in seconds using ffprobe
func (s *MediaScanner) getVideoDurationSeconds(videoPath string) int {
	cmd := utils.NiceCommand("ffprobe",
		"-v", "quiet",
		"-show_entries", "format=duration",
		"-of", "csv=p=0",
		videoPath)

	output, err := cmd.Output()
	if err != nil {
		log.Printf("⚠️ ffprobe failed for %s: %v", videoPath, err)
		return 0
	}

	durationStr := strings.TrimSpace(string(output))
	if durationFloat, err := strconv.ParseFloat(durationStr, 64); err == nil {
		return int(durationFloat)
	}

	log.Printf("⚠️ Could not parse duration '%s' for %s", durationStr, videoPath)
	return 0
}
