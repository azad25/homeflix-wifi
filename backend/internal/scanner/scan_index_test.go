package scanner

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"homeflix-backend/internal/adapters"
	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func scanTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.Genre{}, &models.Series{}, &models.Season{}, &models.Media{},
		&models.Subtitle{}, &models.SubtitleTrack{}, &models.AudioTrack{}); err != nil {
		t.Fatal(err)
	}
	return db
}

// video makes a sparse file big enough to count as a movie or episode.
func video(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(40 << 20); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func touch(t *testing.T, path string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte("1\n00:00:01,000 --> 00:00:02,000\nhi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newTestScanner(t *testing.T, root string, db *gorm.DB) *MediaScanner {
	t.Helper()
	svc := adapters.NewMediaServiceAdapter(services.NewMediaService(db))
	return NewMediaScanner(root, svc, nil, nil, nil, nil, nil, nil, nil, nil, nil)
}

func TestWalkLibraryLeavesOutJunk(t *testing.T) {
	root := t.TempDir()
	keep := []string{
		"Movies/Heat (1995)/Heat.1995.1080p.mkv",
		"TV/Dark/Season 1/Dark.S01E01.mkv",
	}
	for _, p := range keep {
		video(t, filepath.Join(root, p))
	}
	for _, p := range []string{
		".git/objects/x.mkv",
		"Movies/Heat (1995)/Featurettes/Making.Of.mkv",
		"Movies/Heat (1995)/Heat-sample.mkv",
		"hls_cache/abc/seg.mp4",
		"previews/preview_12.mp4",
		"app/node_modules/pkg/video.mp4",
		"$RECYCLE.BIN/old.mkv",
	} {
		video(t, filepath.Join(root, p))
	}
	os.WriteFile(filepath.Join(root, "Movies", "tiny.mp4"), []byte("x"), 0o644)
	touch(t, filepath.Join(root, "Movies/Heat (1995)/Heat.1995.1080p.en.srt"))
	touch(t, filepath.Join(root, "app/node_modules/pkg/x.srt"))

	s := newTestScanner(t, root, scanTestDB(t))
	files, err := s.discoverFiles()
	if err != nil {
		t.Fatal(err)
	}
	var vids, subs []string
	for _, f := range files {
		rel, _ := filepath.Rel(root, f.Path)
		if f.IsVideo {
			vids = append(vids, rel)
		} else {
			subs = append(subs, rel)
		}
	}
	sort.Strings(vids)
	sort.Strings(keep)
	if fmt.Sprint(vids) != fmt.Sprint(keep) {
		t.Fatalf("videos = %v, want %v", vids, keep)
	}
	if len(subs) != 1 {
		t.Fatalf("subtitles = %v, want the one next to Heat", subs)
	}
}

func TestSubtitleFileIsStoredOnce(t *testing.T) {
	root := t.TempDir()
	db := scanTestDB(t)
	mv := filepath.Join(root, "Heat.1995.mkv")
	sub := filepath.Join(root, "Heat.1995.en.srt")
	video(t, mv)
	touch(t, sub)
	m := models.Media{UUID: "heat", Title: "Heat", Type: "movie", FilePath: mv}
	db.Create(&m)

	s := newTestScanner(t, root, db)
	s.beginScan()
	for i := 0; i < 3; i++ {
		if err := s.processSubtitleFile(sub); err != nil {
			t.Fatal(err)
		}
	}
	s.endScan()
	var tracks, legacy int64
	db.Model(&models.SubtitleTrack{}).Where("media_id = ?", m.ID).Count(&tracks)
	db.Model(&models.Subtitle{}).Where("media_id = ?", m.ID).Count(&legacy)
	if tracks != 1 || legacy != 1 {
		t.Fatalf("after 3 scans: %d tracks, %d subtitles; want 1 and 1", tracks, legacy)
	}
}

func TestRepeatedSubtitleRowsAreTidied(t *testing.T) {
	db := scanTestDB(t)
	m := models.Media{UUID: "m", Title: "M", Type: "movie", FilePath: "/x/m.mkv"}
	db.Create(&m)
	for i := 0; i < 4; i++ {
		db.Create(&models.SubtitleTrack{MediaID: m.ID, Language: "English", FilePath: "/x/m.en.srt", TrackType: "external"})
		db.Create(&models.Subtitle{MediaID: m.ID, Language: "English", FilePath: "/x/m.en.srt"})
	}
	db.Create(&models.SubtitleTrack{MediaID: m.ID, Language: "eng", StreamIndex: 2, TrackType: "internal"})
	n, err := services.NewMediaService(db).DedupeExternalSubtitles()
	if err != nil {
		t.Fatal(err)
	}
	var tracks, legacy int64
	db.Model(&models.SubtitleTrack{}).Count(&tracks)
	db.Model(&models.Subtitle{}).Count(&legacy)
	if n != 6 || tracks != 2 || legacy != 1 {
		t.Fatalf("removed %d; left %d tracks (want 2: one external, one internal), %d subtitles (want 1)", n, tracks, legacy)
	}
}

func TestRemovedTitleIsNotProcessedAgain(t *testing.T) {
	root := t.TempDir()
	db := scanTestDB(t)
	p := filepath.Join(root, "Gone.2001.mkv")
	video(t, p)
	m := models.Media{UUID: "gone", Title: "Gone", Type: "movie", FilePath: p}
	db.Create(&m)
	db.Delete(&m)

	s := newTestScanner(t, root, db)
	s.beginScan()
	defer s.endScan()
	info, _ := os.Stat(p)
	if err := s.processVideoFile(p, info); err != nil {
		t.Fatal(err)
	}
	if got := s.GetScanStats().SkippedFiles; got != 1 {
		t.Fatalf("skipped = %d, want 1", got)
	}
	var live int64
	db.Model(&models.Media{}).Count(&live)
	if live != 0 {
		t.Fatalf("a removed title came back")
	}
}

func TestSameFileNameIsNotAMove(t *testing.T) {
	root := t.TempDir()
	db := scanTestDB(t)
	a := filepath.Join(root, "Show A/Season 1/Episode 1.mkv")
	b := filepath.Join(root, "Show B/Season 1/Episode 1.mkv")
	video(t, a)
	video(t, b)
	db.Create(&models.Media{UUID: "a", Title: "A", Type: "episode", FilePath: a})

	s := newTestScanner(t, root, db)
	s.beginScan()
	defer s.endScan()
	if cands, ok := s.movedCandidates(b); !ok || len(cands) != 0 {
		t.Fatalf("Show B's episode matched Show A's entry: %v", cands)
	}
	// Once Show A's file is really gone, the same name is a move.
	moved := filepath.Join(root, "Shows/Show A/Season 1/Episode 1.mkv")
	video(t, moved)
	os.Remove(a)
	if cands, _ := s.movedCandidates(moved); len(cands) != 1 || cands[0] != a {
		t.Fatalf("moved file candidates = %v, want %s", cands, a)
	}
}

func TestNeedsMetadataUpdate(t *testing.T) {
	s := &MediaScanner{}
	sid := uint(3)
	tech := models.Media{Title: "x", Duration: 10, Resolution: "1080p", Codec: "h264"}
	matched := tech
	matched.Type, matched.TMDBID = "movie", 42 // TMDB has no cast for it
	unmatched := tech
	unmatched.Type = "movie"
	ep := tech
	ep.Type, ep.SeriesID, ep.EpisodeTitle = "episode", &sid, "Pilot"
	epNoName := ep
	epNoName.EpisodeTitle = ""
	noProbe := matched
	noProbe.Duration = 0
	for _, c := range []struct {
		name string
		m    models.Media
		want bool
	}{
		{"matched movie, no cast on TMDB", matched, false},
		{"unmatched movie", unmatched, true},
		{"episode with its name", ep, false},
		{"episode without its name", epNoName, true},
		{"not probed yet", noProbe, true},
	} {
		if got := s.needsMetadataUpdate(&c.m); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
