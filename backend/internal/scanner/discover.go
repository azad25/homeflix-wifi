package scanner

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// discoverFiles performs safe file discovery with resource limits
func (s *MediaScanner) discoverFiles() ([]FileInfo, error) {
	var files []FileInfo
	var mu sync.Mutex

	// Minimal buffer size for i5-4590 memory constraints
	fileChan := make(chan FileInfo, 20) // Further reduced for stability
	done := make(chan bool)

	// Start collector goroutine with proper cleanup
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("⚠️ Collector goroutine recovered from panic: %v", r)
			}
			done <- true
		}()

		for file := range fileChan {
			mu.Lock()
			files = append(files, file)
			mu.Unlock()
		}
	}()

	// Use sequential walking to prevent goroutine explosion - scan all media paths
	var walkErr error
	for _, mediaPath := range s.GetMediaPaths() {
		log.Printf("🔍 Scanning media path: %s", mediaPath)
		err := filepath.Walk(mediaPath, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				log.Printf("⚠️ Error accessing path %s: %v", path, err)
				s.IncrementErrorFiles()
				return nil // Continue scanning
			}

			if info.IsDir() {
				// Skip hidden, system directories, and problematic paths
				dirName := filepath.Base(path)
				if strings.HasPrefix(dirName, ".") ||
					dirName == "System Volume Information" ||
					strings.Contains(path, "$RECYCLE.BIN") ||
					strings.HasPrefix(dirName, "$") {
					return filepath.SkipDir
				}
				return nil
			}

			// Skip files matching skip patterns
			fileName := filepath.Base(path)
			for _, pattern := range s.GetSkipPatterns() {
				if matched, _ := filepath.Match(pattern, fileName); matched {
					return nil
				}
			}

			// Skip files that are too large (>100GB) to prevent memory issues
			if info.Size() > 100*1024*1024*1024 {
				log.Printf("⚠️ Skipping oversized file: %s (%d bytes)", path, info.Size())
				return nil
			}

			// Ultra-fast file type detection using extension first
			ext := strings.ToLower(filepath.Ext(path))
			isVideo := s.isVideoFileByExtension(ext)
			isSubtitle := s.isSubtitleFileByExtension(ext)

			if isVideo || isSubtitle {
				fileInfo := FileInfo{
					Path:       path,
					Info:       info,
					IsVideo:    isVideo,
					IsSubtitle: isSubtitle,
				}

				// Use non-blocking send to prevent deadlocks
				select {
				case fileChan <- fileInfo:
				default:
					// Channel full, add directly with mutex
					mu.Lock()
					files = append(files, fileInfo)
					mu.Unlock()
				}
			}

			return nil
		})

		if err != nil {
			log.Printf("⚠️ Error scanning media path %s: %v", mediaPath, err)
			walkErr = err // Store the last error, but continue with other paths
		}
	}

	// Close channel and wait for collector to finish
	close(fileChan)
	<-done

	return files, walkErr
}

// isVideoFileByExtension performs ultra-fast video detection by extension only
func (s *MediaScanner) isVideoFileByExtension(ext string) bool {
	videoExts := map[string]bool{
		".mp4": true, ".mkv": true, ".avi": true, ".mov": true,
		".wmv": true, ".flv": true, ".webm": true, ".m4v": true,
		".mpg": true, ".mpeg": true, ".3gp": true, ".ogv": true,
		".ts": true, ".m2ts": true, ".mts": true, ".vob": true,
	}
	return videoExts[ext]
}

// shouldSkipFile determines if a file should be skipped based on cache and modification time
func (s *MediaScanner) shouldSkipFile(path string, info os.FileInfo) bool {
	// For comprehensive scans (startup), don't skip any files to ensure complete detection
	// This ensures all TV series episodes are properly detected and organized
	return false
}

// countFilesByType counts files by type for statistics
func (s *MediaScanner) countFilesByType(files []FileInfo, video, subtitle bool) int {
	count := 0
	for _, file := range files {
		if (video && file.IsVideo) || (subtitle && file.IsSubtitle) {
			count++
		}
	}
	return count
}

func (s *MediaScanner) isVideoFile(path string) bool {
	// Extension only. (Sniffing the content of unknown files used to let
	// other kinds of files in; processVideoFile applies the full rule.)
	return s.isVideoFileByExtension(strings.ToLower(filepath.Ext(path)))
}

// parallelWalk performs parallel directory walking for maximum speed
func (s *MediaScanner) parallelWalk(root string, walkFn filepath.WalkFunc) error {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error

	// Start with the root directory
	wg.Add(1)
	go func() {
		defer wg.Done()

		err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return nil
			}

			// Call the walk function
			if walkErr := walkFn(path, info, err); walkErr != nil {
				if walkErr == filepath.SkipDir {
					return walkErr
				}
				mu.Lock()
				if firstErr == nil {
					firstErr = walkErr
				}
				mu.Unlock()
			}

			return nil
		})

		if err != nil {
			mu.Lock()
			if firstErr == nil {
				firstErr = err
			}
			mu.Unlock()
		}
	}()

	wg.Wait()
	return firstErr
}

// superfastDiscoverFiles performs the fastest possible file discovery
func (s *MediaScanner) superfastDiscoverFiles() ([]FileInfo, error) {
	var files []FileInfo
	var mu sync.Mutex

	// Pre-allocate slice with reasonable size to prevent memory issues
	files = make([]FileInfo, 0, 500) // Reduced from 1000 to 500

	// Use optimized file walking
	err := filepath.Walk(s.GetMediaPath(), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // Skip errors, continue scanning
		}

		if info.IsDir() {
			// Skip system directories immediately
			dirName := filepath.Base(path)
			if strings.HasPrefix(dirName, ".") ||
				dirName == "System Volume Information" ||
				dirName == "$RECYCLE.BIN" {
				return filepath.SkipDir
			}
			return nil
		}

		// Ultra-fast extension check
		ext := strings.ToLower(filepath.Ext(path))
		if ext == "" {
			return nil
		}

		// Check video extensions
		if s.isVideoFileByExtension(ext) {
			mu.Lock()
			files = append(files, FileInfo{
				Path:       path,
				Info:       info,
				IsVideo:    true,
				IsSubtitle: false,
			})
			mu.Unlock()
		} else if s.isSubtitleFileByExtension(ext) {
			mu.Lock()
			files = append(files, FileInfo{
				Path:       path,
				Info:       info,
				IsVideo:    false,
				IsSubtitle: true,
			})
			mu.Unlock()
		}

		return nil
	})

	return files, err
}

// discoverAllVideoFiles recursively finds all video files in the media directory
func (s *MediaScanner) discoverAllVideoFiles() ([]string, error) {
	var videoFiles []string
	videoExtensions := map[string]bool{
		".mp4": true, ".mkv": true, ".avi": true, ".mov": true, ".wmv": true,
		".flv": true, ".webm": true, ".m4v": true, ".3gp": true, ".ts": true,
		".mpg": true, ".mpeg": true, ".m2v": true, ".asf": true, ".rm": true,
		".rmvb": true, ".vob": true, ".ogv": true, ".dv": true, ".qt": true,
		".divx": true, ".xvid": true, ".f4v": true, ".m2ts": true, ".mts": true,
	}

	err := filepath.Walk(s.mediaPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // Continue walking even if there's an error with one file
		}

		// Skip directories
		if info.IsDir() {
			return nil
		}

		// Skip system files and recycle bin
		if strings.Contains(path, "$RECYCLE.BIN") || strings.HasPrefix(filepath.Base(path), "$") {
			return nil
		}

		// Skip hidden files
		if strings.HasPrefix(filepath.Base(path), ".") {
			return nil
		}

		// Check if it's a video file
		ext := strings.ToLower(filepath.Ext(path))
		if videoExtensions[ext] {
			videoFiles = append(videoFiles, path)
		}

		return nil
	})

	return videoFiles, err
}
