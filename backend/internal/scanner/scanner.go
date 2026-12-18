package scanner

import (
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"homeflix-backend/internal/interfaces"
	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"
)

type MediaScanner struct {
	mediaPath              string   // Primary media path (for backward compatibility)
	mediaPaths             []string // All media paths to scan
	mediaService           interfaces.MediaServiceInterface
	thumbnailService       interfaces.ThumbnailServiceInterface
	posterService          interfaces.PosterServiceInterface
	geminiService          interfaces.GeminiServiceInterface
	celeryService          interfaces.CeleryServiceInterface
	alacService            interfaces.ALACAudioServiceInterface
	tmdbService            interfaces.TMDBServiceInterface
	recommendationService  interfaces.RecommendationServiceInterface
	notificationService    interfaces.NotificationServiceInterface
	openSubtitlesService   *services.OpenSubtitlesService
	subtitleMatcherService *services.SubtitleMatcherService
	streamProfileService   *services.StreamProfileService

	// Scan statistics
	startTime      time.Time
	totalFiles     int
	processedFiles int32
	errorFiles     int32
	skippedFiles   int32
	scanDuration   time.Duration
	lastScanTime   time.Time
	newFiles       int32
	updatedFiles   int32

	// Resource management
	activeGoroutines int32
	maxGoroutines    int32
	resourceMutex    sync.RWMutex
	maxWorkers       int
	batchSize        int

	// Progress tracking
	currentPhase     string
	currentOperation string
	progressTicker   *time.Ticker
	progressStop     chan bool
	progressMutex    sync.RWMutex

	// Caching
	metadataCache map[string]*models.Media
	cacheMutex    sync.RWMutex
	scanCache     map[string]time.Time

	// Queues
	priorityQueue    chan FileInfo
	lowPriorityQueue chan FileInfo

	// Skip patterns
	skipPatterns []string

	// What a scan already knows about the library (see scan_index.go).
	known scanState
}

type ScanStats struct {
	TotalFiles     int
	ProcessedFiles int
	SkippedFiles   int
	ErrorFiles     int
	NewFiles       int
	UpdatedFiles   int
	ScanDuration   time.Duration
	StartTime      time.Time
}

type FileInfo struct {
	Path       string
	Info       os.FileInfo
	IsVideo    bool
	IsSubtitle bool
}

// FileMetadata holds metadata extracted from file paths
type FileMetadata struct {
	Title       string
	Type        string
	Quality     string
	SeriesTitle string
	Season      int
	Episode     int
	Year        int
	Genres      []string
}

// FileInfo conversion not needed - using single type

func NewMediaScanner(mediaPath string, mediaService interfaces.MediaServiceInterface, thumbnailService interfaces.ThumbnailServiceInterface, posterService interfaces.PosterServiceInterface, geminiService interfaces.GeminiServiceInterface, celeryService interfaces.CeleryServiceInterface, alacService interfaces.ALACAudioServiceInterface, tmdbService interfaces.TMDBServiceInterface, recommendationService interfaces.RecommendationServiceInterface, notificationService interfaces.NotificationServiceInterface, openSubtitlesService *services.OpenSubtitlesService) *MediaScanner {
	// Initialize subtitle matcher service
	var subtitleMatcherService *services.SubtitleMatcherService
	if openSubtitlesService != nil {
		// Convert mediaService to *services.MediaService for subtitle matcher
		if concreteMediaService, ok := mediaService.(*services.MediaService); ok {
			subtitleMatcherService = services.NewSubtitleMatcherService(openSubtitlesService, concreteMediaService)
		}
	}

	return &MediaScanner{
		mediaPath:              mediaPath,
		mediaPaths:             []string{mediaPath}, // Initialize with primary path
		mediaService:           mediaService,
		thumbnailService:       thumbnailService,
		posterService:          posterService,
		geminiService:          geminiService,
		celeryService:          celeryService,
		alacService:            alacService,
		tmdbService:            tmdbService,
		recommendationService:  recommendationService,
		notificationService:    notificationService,
		openSubtitlesService:   openSubtitlesService,
		subtitleMatcherService: subtitleMatcherService,
		maxGoroutines:          8, // Reduced for i5-4590 stability
		maxWorkers:             1, // Single worker to prevent crashes
		batchSize:              5, // Smaller batches for stability
		progressStop:           make(chan bool),
		metadataCache:          make(map[string]*models.Media),
		scanCache:              make(map[string]time.Time),
		priorityQueue:          make(chan FileInfo, 100),
		lowPriorityQueue:       make(chan FileInfo, 500),
		skipPatterns:           []string{"$RECYCLE.BIN", ".DS_Store", "Thumbs.db"},
	}
}

// SetSubtitleMatcherService allows setting the subtitle matcher after construction.
// Used in server.go to wire the concrete MediaService without going through the adapter.
func (s *MediaScanner) SetSubtitleMatcherService(svc *services.SubtitleMatcherService) {
	s.subtitleMatcherService = svc
}

// SetStreamProfileService wires the probe-once stream profile service so the
// scanner fills codec/container columns for every new file at scan time.
func (s *MediaScanner) SetStreamProfileService(svc *services.StreamProfileService) {
	s.streamProfileService = svc
}

// Resource monitoring methods for goroutine throttling
func (s *MediaScanner) canSpawnGoroutine() bool {
	s.resourceMutex.RLock()
	defer s.resourceMutex.RUnlock()
	return atomic.LoadInt32(&s.activeGoroutines) < s.maxGoroutines
}

func (s *MediaScanner) incrementGoroutines() {
	atomic.AddInt32(&s.activeGoroutines, 1)
	s.resourceMutex.RLock()
	active := atomic.LoadInt32(&s.activeGoroutines)
	s.resourceMutex.RUnlock()
	if active%10 == 0 { // Log every 10 goroutines
		log.Printf("🔧 Active goroutines: %d/%d", active, s.maxGoroutines)
	}
}

func (s *MediaScanner) decrementGoroutines() {
	atomic.AddInt32(&s.activeGoroutines, -1)
}

func (s *MediaScanner) getActiveGoroutines() int32 {
	return atomic.LoadInt32(&s.activeGoroutines)
}

// waitForBackgroundOperations waits for background goroutines to complete with timeout
func (s *MediaScanner) waitForBackgroundOperations(timeout time.Duration) {
	start := time.Now()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		active := s.getActiveGoroutines()
		if active == 0 {
			log.Printf("✅ All background operations completed")
			return
		}

		if time.Since(start) > timeout {
			log.Printf("⚠️ Timeout waiting for background operations (%d still active)", active)
			return
		}

		select {
		case <-ticker.C:
			log.Printf("⏳ Waiting for %d background operations to complete...", active)
		default:
			time.Sleep(500 * time.Millisecond)
		}
	}
}

// isSystemOverloaded checks if the system is under heavy load
func (s *MediaScanner) isSystemOverloaded() bool {
	active := s.getActiveGoroutines()
	return float32(active)/float32(s.maxGoroutines) > 0.8 // 80% threshold
}

// Getter methods for scanner properties
func (s *MediaScanner) GetMediaPath() string {
	return s.mediaPath
}

// GetMediaPaths returns all configured media paths
func (s *MediaScanner) GetMediaPaths() []string {
	return s.mediaPaths
}

// SetMediaPaths updates the list of media paths to scan
func (s *MediaScanner) SetMediaPaths(paths []string) {
	s.mediaPaths = paths
	// Keep the first path as primary for backward compatibility
	if len(paths) > 0 {
		s.mediaPath = paths[0]
	}
}

// AddMediaPath adds a new media path to scan
func (s *MediaScanner) AddMediaPath(path string) {
	for _, existingPath := range s.mediaPaths {
		if existingPath == path {
			return // Path already exists
		}
	}
	s.mediaPaths = append(s.mediaPaths, path)
}

// RemoveMediaPath removes a media path from scanning
func (s *MediaScanner) RemoveMediaPath(path string) {
	for i, existingPath := range s.mediaPaths {
		if existingPath == path {
			s.mediaPaths = append(s.mediaPaths[:i], s.mediaPaths[i+1:]...)
			// Update primary path if needed
			if path == s.mediaPath && len(s.mediaPaths) > 0 {
				s.mediaPath = s.mediaPaths[0]
			}
			break
		}
	}
}

func (s *MediaScanner) GetMediaService() interfaces.MediaServiceInterface {
	return s.mediaService
}

func (s *MediaScanner) GetThumbnailService() interfaces.ThumbnailServiceInterface {
	return s.thumbnailService
}

func (s *MediaScanner) GetPosterService() interfaces.PosterServiceInterface {
	return s.posterService
}

func (s *MediaScanner) GetTMDBService() interfaces.TMDBServiceInterface {
	return s.tmdbService
}

func (s *MediaScanner) GetALACService() interfaces.ALACAudioServiceInterface {
	return s.alacService
}

func (s *MediaScanner) GetMaxWorkers() int {
	return s.maxWorkers
}

func (s *MediaScanner) GetBatchSize() int {
	return s.batchSize
}

func (s *MediaScanner) GetSkipPatterns() []string {
	return s.skipPatterns
}

func (s *MediaScanner) GetLastScanTime() time.Time {
	return s.lastScanTime
}

func (s *MediaScanner) GetPriorityQueue() chan FileInfo {
	return s.priorityQueue
}

func (s *MediaScanner) GetLowPriorityQueue() chan FileInfo {
	return s.lowPriorityQueue
}

func (s *MediaScanner) GetCacheMutex() *sync.RWMutex {
	return &s.cacheMutex
}

func (s *MediaScanner) GetScanCache() map[string]time.Time {
	return s.scanCache
}

func (s *MediaScanner) GetMetadataCacheEntry(key string) (*models.Media, bool) {
	s.cacheMutex.RLock()
	defer s.cacheMutex.RUnlock()
	media, exists := s.metadataCache[key]
	return media, exists
}

// Setter methods for scanner properties
func (s *MediaScanner) SetStartTime(t time.Time) {
	s.startTime = t
}

func (s *MediaScanner) SetTotalFiles(count int) {
	s.totalFiles = count
}

func (s *MediaScanner) SetScanDuration(d time.Duration) {
	s.scanDuration = d
}

func (s *MediaScanner) SetLastScanTime(t time.Time) {
	s.lastScanTime = t
}

func (s *MediaScanner) SetMaxWorkersValue(workers int) {
	s.maxWorkers = workers
}

func (s *MediaScanner) SetBatchSizeValue(size int) {
	s.batchSize = size
}

func (s *MediaScanner) SetMetadataCache(key string, media *models.Media) {
	s.cacheMutex.Lock()
	defer s.cacheMutex.Unlock()
	s.metadataCache[key] = media
}

// Counter increment methods
func (s *MediaScanner) IncrementProcessedFiles() {
	atomic.AddInt32(&s.processedFiles, 1)
}

func (s *MediaScanner) IncrementErrorFiles() {
	atomic.AddInt32(&s.errorFiles, 1)
}

func (s *MediaScanner) IncrementSkippedFiles() {
	atomic.AddInt32(&s.skippedFiles, 1)
}

func (s *MediaScanner) IncrementNewFiles() {
	atomic.AddInt32(&s.newFiles, 1)
}

// loadLastScanTime loads the last scan timestamp
func (s *MediaScanner) loadLastScanTime() {
	// Try to load from a cache file
	cacheFile := filepath.Join(s.GetMediaPath(), ".homeflix_scan_cache")
	if data, err := os.ReadFile(cacheFile); err == nil {
		if timestamp, err := time.Parse(time.RFC3339, string(data)); err == nil {
			s.SetLastScanTime(timestamp)
			log.Printf("📅 Last scan time loaded: %v", s.GetLastScanTime())
			return
		}
	}

	// Default to 24 hours ago if no cache
	s.SetLastScanTime(time.Now().Add(-24 * time.Hour))
	log.Printf("📅 Using default last scan time: %v", s.GetLastScanTime())
}

// saveLastScanTime saves the last scan timestamp
func (s *MediaScanner) saveLastScanTime() {
	cacheFile := filepath.Join(s.GetMediaPath(), ".homeflix_scan_cache")
	data := s.GetLastScanTime().Format(time.RFC3339)
	if err := os.WriteFile(cacheFile, []byte(data), 0644); err != nil {
		log.Printf("⚠️ Failed to save scan cache: %v", err)
	}
}

// GetScanStats returns current scan statistics
func (s *MediaScanner) GetScanStats() ScanStats {
	return ScanStats{
		TotalFiles:     s.totalFiles,
		ProcessedFiles: int(atomic.LoadInt32(&s.processedFiles)),
		SkippedFiles:   int(atomic.LoadInt32(&s.skippedFiles)),
		ErrorFiles:     int(atomic.LoadInt32(&s.errorFiles)),
		NewFiles:       int(atomic.LoadInt32(&s.newFiles)),
		UpdatedFiles:   int(atomic.LoadInt32(&s.updatedFiles)),
		ScanDuration:   s.scanDuration,
		StartTime:      s.startTime,
	}
}

// GetBatchProcessingStats returns detailed batch processing statistics
func (s *MediaScanner) GetBatchProcessingStats() map[string]interface{} {
	scanStats := s.GetScanStats()
	stats := map[string]interface{}{
		"maxWorkers":        s.GetMaxWorkers(),
		"batchSize":         s.GetBatchSize(),
		"totalFiles":        scanStats.TotalFiles,
		"processedFiles":    scanStats.ProcessedFiles,
		"skippedFiles":      scanStats.SkippedFiles,
		"errorFiles":        scanStats.ErrorFiles,
		"newFiles":          scanStats.NewFiles,
		"updatedFiles":      scanStats.UpdatedFiles,
		"scanDuration":      s.GetScanStats().ScanDuration.String(),
		"processingRate":    0.0,
		"systemUtilization": "optimal",
	}

	// Calculate processing rate (files per second)
	if scanStats.ScanDuration.Seconds() > 0 {
		stats["processingRate"] = float64(scanStats.ProcessedFiles) / scanStats.ScanDuration.Seconds()
	}

	// Determine system utilization level
	maxWorkers := s.GetMaxWorkers()
	batchSize := s.GetBatchSize()
	if maxWorkers >= 8 && batchSize >= 15 {
		stats["systemUtilization"] = "high"
	} else if maxWorkers >= 4 && batchSize >= 10 {
		stats["systemUtilization"] = "medium"
	} else {
		stats["systemUtilization"] = "low"
	}

	return stats
}

// SetMaxWorkers configures the number of worker goroutines
func (s *MediaScanner) SetMaxWorkers(workers int) {
	if workers > 0 && workers <= 16 {
		s.SetMaxWorkersValue(workers)
		log.Printf("⚙️ Set max workers to %d", workers)
	}
}

// SetBatchSize configures the batch size for processing
func (s *MediaScanner) SetBatchSize(size int) {
	if size > 0 && size <= 100 {
		s.SetBatchSizeValue(size)
		log.Printf("⚙️ Set batch size to %d", size)
	}
}

// AutoTuneBatchProcessing automatically adjusts batch processing parameters based on system performance
func (s *MediaScanner) AutoTuneBatchProcessing() {
	log.Printf("🔧 Auto-tuning batch processing parameters...")

	// Measure current system load (simplified approach)
	startTime := time.Now()

	// Measure performance and adjust parameters
	scanStats := s.GetScanStats()
	if scanStats.ProcessedFiles > 0 && scanStats.ScanDuration > 0 {
		currentRate := float64(scanStats.ProcessedFiles) / scanStats.ScanDuration.Seconds()

		// Adjust parameters based on processing rate
		if currentRate > 2.0 { // High performance
			if s.GetMaxWorkers() < 12 {
				newWorkers := min(s.GetMaxWorkers()+2, 12)
				s.SetMaxWorkersValue(newWorkers)
				log.Printf("🚀 Increased workers to %d (high performance detected)", newWorkers)
			}
			if s.GetBatchSize() < 30 {
				newBatchSize := min(s.GetBatchSize()+5, 30)
				s.SetBatchSizeValue(newBatchSize)
				log.Printf("🚀 Increased batch size to %d (high performance detected)", newBatchSize)
			}
		} else if currentRate < 0.5 { // Low performance
			if s.GetMaxWorkers() > 4 {
				newWorkers := max(s.GetMaxWorkers()-1, 4)
				s.SetMaxWorkersValue(newWorkers)
				log.Printf("🐌 Decreased workers to %d (low performance detected)", newWorkers)
			}
			if s.GetBatchSize() > 10 {
				newBatchSize := max(s.GetBatchSize()-2, 10)
				s.SetBatchSizeValue(newBatchSize)
				log.Printf("🐌 Decreased batch size to %d (low performance detected)", newBatchSize)
			}
		}

		log.Printf("📊 Current processing rate: %.2f files/second", currentRate)
	}

	// Adjust queue sizes based on new parameters
	newPriorityQueueSize := s.GetMaxWorkers() * 10
	newLowPriorityQueueSize := s.GetMaxWorkers() * 50

	if cap(s.GetPriorityQueue()) != newPriorityQueueSize {
		// Note: Queue resizing would require stopping and restarting workers
		log.Printf("🔧 Queue size adjustment needed: priority=%d, low-priority=%d", newPriorityQueueSize, newLowPriorityQueueSize)
	}

	tuningDuration := time.Since(startTime)
	log.Printf("✅ Auto-tuning completed in %v", tuningDuration)
}

// min returns the minimum of two integers
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// max returns the maximum of two integers
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// rescanRetryAfter: how long an unchanged file with incomplete metadata or
// assets waits before a scan retries it (a missing poster or TMDB match
// rarely appears within a day; a changed file is always processed again).
var rescanRetryAfter = 72 * time.Hour

// libraryRoots: the folders the library is scanned from.
func (s *MediaScanner) libraryRoots() []string {
	roots := append([]string{}, s.GetMediaPaths()...)
	if p := s.GetMediaPath(); p != "" {
		roots = append(roots, p)
	}
	return roots
}
