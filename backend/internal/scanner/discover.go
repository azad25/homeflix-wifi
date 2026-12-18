package scanner

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// discoverFiles lists the movies, episodes and subtitles in every library
// folder (see walkLibrary for what is left out).
func (s *MediaScanner) discoverFiles() ([]FileInfo, error) {
	var files []FileInfo
	err := s.walkLibrary(func(path string, info os.FileInfo, isVideo, isSubtitle bool) {
		files = append(files, FileInfo{Path: path, Info: info, IsVideo: isVideo, IsSubtitle: isSubtitle})
	})
	return files, err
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

// superfastDiscoverFiles: the same list as discoverFiles.
func (s *MediaScanner) superfastDiscoverFiles() ([]FileInfo, error) {
	return s.discoverFiles()
}

// discoverAllVideoFiles lists the movies and episodes in every library folder.
func (s *MediaScanner) discoverAllVideoFiles() ([]string, error) {
	var videoFiles []string
	err := s.walkLibrary(func(path string, _ os.FileInfo, isVideo, _ bool) {
		if isVideo {
			videoFiles = append(videoFiles, path)
		}
	})
	return videoFiles, err
}
