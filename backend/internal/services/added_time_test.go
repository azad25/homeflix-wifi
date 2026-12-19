package services

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAddedAt(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "film.mkv")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	// A row made later than the file (rescan, rebuilt database): the file's time.
	if got := AddedAt(p, now.Add(48*time.Hour)); got.After(now.Add(time.Minute)) {
		t.Fatalf("later row: %v", got)
	}
	// A row older than the file: the row's time.
	old := now.AddDate(-2, 0, 0)
	if got := AddedAt(p, old); !got.Equal(old) {
		t.Fatalf("older row: %v", got)
	}
	// No file: created_at.
	if got := AddedAt(filepath.Join(dir, "gone.mkv"), old); !got.Equal(old) {
		t.Fatalf("missing file: %v", got)
	}
	if got := AddedAt("https://example.com/x", old); !got.Equal(old) {
		t.Fatalf("url: %v", got)
	}
}
