package utils

import (
	"encoding/binary"
	"fmt"
	"os"
)

const movieHashChunkSize = 65536 // 64KB

// ComputeMovieHash implements the OpenSubtitles moviehash: file size plus the
// little-endian uint64 sum of the first and last 64KB. Subtitles found by
// this hash were ripped from the exact same release, so they are in sync by
// construction - no fuzzy title matching needed.
func ComputeMovieHash(filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	size := fi.Size()
	if size < movieHashChunkSize {
		return "", fmt.Errorf("file too small for moviehash: %d bytes", size)
	}

	return MovieHashAt(f.ReadAt, size)
}

// MovieHashAt also accepts a validated, range-backed reader.
func MovieHashAt(readAt func([]byte, int64) (int, error), size int64) (string, error) {
	if size < movieHashChunkSize {
		return "", fmt.Errorf("file too small for moviehash")
	}
	hash := uint64(size)

	sumChunk := func(offset int64) error {
		buf := make([]byte, movieHashChunkSize)
		if n, err := readAt(buf, offset); err != nil {
			return err
		} else if n != len(buf) {
			return fmt.Errorf("short moviehash read")
		}
		for i := 0; i < movieHashChunkSize; i += 8 {
			hash += binary.LittleEndian.Uint64(buf[i : i+8])
		}
		return nil
	}

	if err := sumChunk(0); err != nil {
		return "", err
	}
	if err := sumChunk(size - movieHashChunkSize); err != nil {
		return "", err
	}

	return fmt.Sprintf("%016x", hash), nil
}
