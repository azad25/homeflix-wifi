package scanner

import (
	"fmt"
	"log"
	"path/filepath"
	"sync"
	"time"
)

// processFilesBatchWithProgress processes files in batches with progress updates
func (s *MediaScanner) processFilesBatchWithProgress(files []FileInfo, progress *ProgressTracker) error {
	batchSize := s.GetBatchSize()
	totalBatches := (len(files) + batchSize - 1) / batchSize

	for i := 0; i < len(files); i += batchSize {
		end := i + batchSize
		if end > len(files) {
			end = len(files)
		}

		batch := files[i:end]
		batchNum := (i / batchSize) + 1
		progress.UpdateOperation(fmt.Sprintf("Processing batch %d/%d (%d files)", batchNum, totalBatches, len(batch)))

		worked := s.known.worked.Load()

		// Process batch with progress updates
		for _, file := range batch {
			progress.UpdateOperation(fmt.Sprintf("Processing: %s", filepath.Base(file.Path)))
			progress.UpdateGoroutines(int(s.getActiveGoroutines()))

			if file.IsVideo {
				if err := s.processVideoFileOptimized(file.Path, file.Info); err != nil {
					progress.IncrementError()
					progress.LogWithProgress(fmt.Sprintf("❌ Failed to process %s: %v", filepath.Base(file.Path), err))
				} else {
					progress.IncrementProcessed()
				}
			} else if file.IsSubtitle {
				if err := s.processSubtitleFile(file.Path); err != nil {
					progress.IncrementError()
				} else {
					progress.IncrementProcessed()
				}
			}
		}

		// Small delay between batches to prevent system overload, only
		// after a batch that did real work (5 known files cost nothing;
		// the pause alone used to add 20 ms per file to every scan).
		if end < len(files) && s.known.worked.Load() != worked {
			time.Sleep(100 * time.Millisecond)
		}
	}

	return nil
}

// processFilesSequential processes files one by one to avoid parallel asset generation
func (s *MediaScanner) processFilesSequential(files []FileInfo) error {
	for _, file := range files {
		if file.IsVideo {
			// Check if file needs processing
			if s.shouldSkipFile(file.Path, file.Info) {
				s.IncrementSkippedFiles()
				continue
			}

			// Process video file sequentially
			s.processVideoFile(file.Path, file.Info)
			s.IncrementProcessedFiles()
		} else if file.IsSubtitle {
			// Process subtitle file
			s.processSubtitleFile(file.Path)
			s.IncrementProcessedFiles()
		}
	}

	return nil
}

// processFilesBatch processes files in optimized batches using system resources
func (s *MediaScanner) processFilesBatch(files []FileInfo) error {
	// Separate video and subtitle files with size limits
	var videoFiles, subtitleFiles []FileInfo
	for _, file := range files {
		// Skip files that might cause issues
		if file.Info.Size() > 100*1024*1024*1024 { // Skip files > 100GB
			log.Printf("⚠️ Skipping oversized file: %s (%d bytes)", file.Path, file.Info.Size())
			s.IncrementSkippedFiles()
			continue
		}

		if file.IsVideo && !s.shouldSkipFile(file.Path, file.Info) {
			videoFiles = append(videoFiles, file)
		} else if file.IsSubtitle {
			subtitleFiles = append(subtitleFiles, file)
		} else if file.IsVideo {
			s.IncrementSkippedFiles()
		}
	}

	log.Printf("📊 Batch processing: %d videos, %d subtitles", len(videoFiles), len(subtitleFiles))

	// Process video files in batches with error recovery
	if len(videoFiles) > 0 {
		if err := s.processVideoBatchesWithRecovery(videoFiles); err != nil {
			log.Printf("⚠️ Video batch processing had errors: %v", err)
			// Don't return error, continue with subtitles
		}
	}

	// Process subtitle files with error recovery
	if len(subtitleFiles) > 0 {
		s.processSubtitlesBatchWithRecovery(subtitleFiles)
	}

	return nil
}

// processVideoBatchesWithRecovery processes video files in optimized batches with error recovery
func (s *MediaScanner) processVideoBatchesWithRecovery(videoFiles []FileInfo) error {
	// Calculate optimal batch size based on system resources
	optimalBatchSize := s.calculateOptimalBatchSize()
	log.Printf("🔧 Using batch size: %d (based on system resources)", optimalBatchSize)

	totalBatches := (len(videoFiles) + optimalBatchSize - 1) / optimalBatchSize
	var totalErrors int

	for i := 0; i < len(videoFiles); i += optimalBatchSize {
		end := i + optimalBatchSize
		if end > len(videoFiles) {
			end = len(videoFiles)
		}

		batch := videoFiles[i:end]
		batchNum := (i / optimalBatchSize) + 1

		log.Printf("🔄 Processing video batch %d/%d (%d files)", batchNum, totalBatches, len(batch))

		// Process batch with controlled concurrency and recovery
		func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("🚨 Recovered from panic in batch %d: %v", batchNum, r)
					totalErrors++
				}
			}()

			if err := s.processSingleVideoBatch(batch, batchNum); err != nil {
				log.Printf("⚠️ Batch %d had errors: %v", batchNum, err)
				totalErrors++
			}
		}()

		// Extended pause between batches for i5-4590 stability
		if end < len(videoFiles) {
			time.Sleep(10 * time.Second) // Longer pause to prevent system overload
		}
	}

	if totalErrors > 0 {
		return fmt.Errorf("video batch processing completed with %d batch errors", totalErrors)
	}
	return nil
}

// processVideoBatches provides backward compatibility
func (s *MediaScanner) processVideoBatches(videoFiles []FileInfo) error {
	return s.processVideoBatchesWithRecovery(videoFiles)
}

// processSingleVideoBatch processes a single batch of video files with controlled concurrency and recovery
func (s *MediaScanner) processSingleVideoBatch(batch []FileInfo, batchNum int) error {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var batchErrors []error

	// Ultra-conservative concurrency for i5-4590 stability
	maxConcurrency := 1 // Always single-threaded processing
	semaphore := make(chan struct{}, maxConcurrency)

	for i, file := range batch {
		wg.Add(1)
		go func(fileInfo FileInfo, fileIndex int) {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("🚨 Recovered from panic in batch %d, file %s: %v", batchNum, fileInfo.Path, r)
					mu.Lock()
					batchErrors = append(batchErrors, fmt.Errorf("panic in file %s: %v", fileInfo.Path, r))
					mu.Unlock()
					s.IncrementErrorFiles()
				}
				wg.Done()
			}()

			// Acquire semaphore with timeout to prevent deadlocks
			select {
			case semaphore <- struct{}{}:
				defer func() { <-semaphore }()
			case <-time.After(30 * time.Second):
				log.Printf("⚠️ Timeout acquiring semaphore for %s", fileInfo.Path)
				s.IncrementErrorFiles()
				return
			}

			log.Printf("🔧 Batch %d: Processing file %d/%d: %s", batchNum, fileIndex+1, len(batch), filepath.Base(fileInfo.Path))

			// Process the video file with timeout
			done := make(chan error, 1)
			go func() {
				done <- s.processVideoFileOptimized(fileInfo.Path, fileInfo.Info)
			}()

			select {
			case err := <-done:
				if err != nil {
					mu.Lock()
					batchErrors = append(batchErrors, fmt.Errorf("file %s: %v", fileInfo.Path, err))
					mu.Unlock()
					s.IncrementErrorFiles()
					log.Printf("❌ Batch %d: Error processing %s: %v", batchNum, filepath.Base(fileInfo.Path), err)
				} else {
					s.IncrementProcessedFiles()
					s.IncrementNewFiles()
					log.Printf("✅ Batch %d: Successfully processed %s", batchNum, filepath.Base(fileInfo.Path))
				}
			case <-time.After(5 * time.Minute): // 5 min timeout for large video files (10-50GB+)
				log.Printf("⚠️ Timeout processing %s after 5 minutes", fileInfo.Path)
				mu.Lock()
				batchErrors = append(batchErrors, fmt.Errorf("timeout processing %s", fileInfo.Path))
				mu.Unlock()
				s.IncrementErrorFiles()
			}
		}(file, i)
	}

	wg.Wait()

	if len(batchErrors) > 0 {
		return fmt.Errorf("batch had %d errors: %v", len(batchErrors), batchErrors[0])
	}

	log.Printf("✅ Batch %d completed successfully (%d files)", batchNum, len(batch))
	return nil
}

// processSubtitlesBatchWithRecovery processes subtitle files with error recovery
func (s *MediaScanner) processSubtitlesBatchWithRecovery(subtitleFiles []FileInfo) {
	log.Printf("📝 Processing %d subtitle files with recovery...", len(subtitleFiles))

	var wg sync.WaitGroup
	// Limit subtitle concurrency to prevent resource exhaustion
	maxSubtitleWorkers := min(s.GetMaxWorkers(), 2) // Reduced from 8 to 2
	semaphore := make(chan struct{}, maxSubtitleWorkers)

	for _, file := range subtitleFiles {
		wg.Add(1)
		go func(fileInfo FileInfo) {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("🚨 Recovered from panic processing subtitle %s: %v", fileInfo.Path, r)
				}
				<-semaphore
				wg.Done()
			}()

			semaphore <- struct{}{}

			err := s.processSubtitleFile(fileInfo.Path)
			if err != nil {
				log.Printf("Error processing subtitle file %s: %v", fileInfo.Path, err)
			}
		}(file)
	}

	wg.Wait()
	log.Printf("✅ Subtitle processing completed")
}

// processSubtitlesBatch provides backward compatibility
func (s *MediaScanner) processSubtitlesBatch(subtitleFiles []FileInfo) {
	s.processSubtitlesBatchWithRecovery(subtitleFiles)
}

// calculateOptimalBatchSize calculates optimal batch size based on system resources
func (s *MediaScanner) calculateOptimalBatchSize() int {
	// Base batch size
	baseBatchSize := s.GetBatchSize()

	// Adjust based on available workers
	maxWorkers := s.GetMaxWorkers()
	if maxWorkers >= 8 {
		baseBatchSize = baseBatchSize + (maxWorkers - 4) // Increase batch size for more workers
	}

	// Cap the batch size to prevent memory issues
	maxBatchSize := 50
	if baseBatchSize > maxBatchSize {
		baseBatchSize = maxBatchSize
	}

	// Minimum batch size
	minBatchSize := 5
	if baseBatchSize < minBatchSize {
		baseBatchSize = minBatchSize
	}

	return baseBatchSize
}

// processFilesParallel processes files using optimized worker pools with priority queues
func (s *MediaScanner) processFilesParallel(files []FileInfo) error {
	var wg sync.WaitGroup

	// Start high-priority workers (for new video files)
	maxWorkers := s.GetMaxWorkers()
	for i := 0; i < maxWorkers/2; i++ {
		wg.Add(1)
		go s.priorityWorker(i, &wg)
	}

	// Start low-priority workers (for subtitles and existing files)
	for i := 0; i < maxWorkers/2; i++ {
		wg.Add(1)
		go s.lowPriorityWorker(i+maxWorkers/2, &wg)
	}

	// Separate files into priority queues AFTER workers are started
	s.prioritizeFiles(files)

	// Close queues after all files are queued
	close(s.GetPriorityQueue())
	close(s.GetLowPriorityQueue())

	// Wait for all workers to complete
	wg.Wait()

	return nil
}

// prioritizeFiles separates files into priority queues for optimal processing
func (s *MediaScanner) prioritizeFiles(files []FileInfo) {
	for _, file := range files {
		if file.IsVideo {
			// Check if file needs processing
			if s.shouldSkipFile(file.Path, file.Info) {
				s.IncrementSkippedFiles()
				continue
			}

			// High priority for new video files
			select {
			case s.GetPriorityQueue() <- file:
			default:
				// Priority queue full, use low priority
				s.GetLowPriorityQueue() <- file
			}
		} else {
			// Low priority for subtitles
			s.GetLowPriorityQueue() <- file
		}
	}
}

// priorityWorker handles high-priority video files
func (s *MediaScanner) priorityWorker(id int, wg *sync.WaitGroup) {
	defer wg.Done()

	for file := range s.GetPriorityQueue() {
		if err := s.processVideoFileOptimized(file.Path, file.Info); err != nil {
			log.Printf("❌ Priority Worker %d: Error processing %s: %v", id, file.Path, err)
			s.IncrementErrorFiles()
		} else {
			s.IncrementProcessedFiles()
			s.IncrementNewFiles()
		}
	}
}

// lowPriorityWorker handles subtitles and less critical files
func (s *MediaScanner) lowPriorityWorker(id int, wg *sync.WaitGroup) {
	defer wg.Done()

	for file := range s.GetLowPriorityQueue() {
		var err error
		if file.IsVideo {
			err = s.processVideoFileOptimized(file.Path, file.Info)
		} else if file.IsSubtitle {
			err = s.processSubtitleFile(file.Path)
		}

		if err != nil {
			log.Printf("❌ Low Priority Worker %d: Error processing %s: %v", id, file.Path, err)
			s.IncrementErrorFiles()
		} else {
			s.IncrementProcessedFiles()
		}
	}
}

// worker processes files from the work channel
func (s *MediaScanner) worker(id int, workChan <-chan FileInfo, wg *sync.WaitGroup) {
	defer wg.Done()

	for file := range workChan {
		if s.shouldSkipFile(file.Path, file.Info) {
			s.IncrementSkippedFiles()
			continue
		}

		var err error
		if file.IsVideo {
			err = s.processVideoFileOptimized(file.Path, file.Info)
		} else if file.IsSubtitle {
			err = s.processSubtitleFile(file.Path)
		}

		if err != nil {
			log.Printf("❌ Worker %d: Error processing %s: %v", id, file.Path, err)
			s.IncrementErrorFiles()
		} else {
			s.IncrementProcessedFiles()
		}
	}
}
