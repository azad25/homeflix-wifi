package scanner

import (
	"context"
	"log"
	"runtime"
	"runtime/debug"
	"syscall"

	"homeflix-backend/internal/services/governor"
)

// Memory monitoring and system stability methods for i5-4590

// MemoryStats holds memory usage information
type MemoryStats struct {
	AllocMB     uint64
	SysMB       uint64
	NumGC       uint32
	Goroutines  int
	HeapObjects uint64
}

// getMemoryStats returns current memory usage statistics
func (s *MediaScanner) getMemoryStats() MemoryStats {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	return MemoryStats{
		AllocMB:     bToMb(m.Alloc),
		SysMB:       bToMb(m.Sys),
		NumGC:       m.NumGC,
		Goroutines:  runtime.NumGoroutine(),
		HeapObjects: m.HeapObjects,
	}
}

// bToMb converts bytes to megabytes
func bToMb(b uint64) uint64 {
	return b / 1024 / 1024
}

// checkMemoryPressure returns true if system is under memory pressure
func (s *MediaScanner) checkMemoryPressure() bool {
	stats := s.getMemoryStats()

	// Conservative limits for i5-4590 with 16GB RAM
	if stats.AllocMB > 2048 { // 2GB allocated memory limit
		log.Printf("⚠️ High memory usage detected: %d MB allocated", stats.AllocMB)
		return true
	}

	if stats.Goroutines > 20 { // Very low goroutine limit
		log.Printf("⚠️ High goroutine count: %d active", stats.Goroutines)
		return true
	}

	return false
}

// forceGarbageCollection triggers garbage collection and memory cleanup
func (s *MediaScanner) forceGarbageCollection() {
	runtime.GC()
	debug.FreeOSMemory()
	log.Printf("🧹 Forced garbage collection completed")
}

// setProcessLimits sets conservative resource limits for i5-4590
func (s *MediaScanner) setProcessLimits() error {
	// Set memory limit to 4GB (conservative for 16GB system)
	var rLimit syscall.Rlimit
	err := syscall.Getrlimit(syscall.RLIMIT_AS, &rLimit)
	if err != nil {
		log.Printf("⚠️ Could not get memory limits: %v", err)
		return err
	}

	// Set virtual memory limit to 4GB
	rLimit.Cur = 4 * 1024 * 1024 * 1024 // 4GB
	err = syscall.Setrlimit(syscall.RLIMIT_AS, &rLimit)
	if err != nil {
		log.Printf("⚠️ Could not set memory limits: %v", err)
		return err
	}

	log.Printf("✅ Process memory limit set to 4GB")
	return nil
}

// probeSlot waits for a scan slot from the resource governor and returns its
// release. Only the expensive steps (ffprobe/ffmpeg) take a slot, so skipping
// unchanged files stays instant.
func probeSlot() func() {
	release, err := governor.Default.Acquire(context.Background(), governor.Scan)
	if err != nil {
		return func() {}
	}
	return release
}
