package handlers

import (
	"testing"

	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"
)

func TestFixNotificationArt(t *testing.T) {
	db := matchDB(t)
	dir := t.TempDir()
	poster := writePNG(t, dir, "poster.png", 400, 600)
	backdrop := writePNG(t, dir, "backdrop.png", 1280, 720)
	square := writePNG(t, dir, "square.png", 800, 800)
	tmdbPoster := "https://image.tmdb.org/t/p/w500/poster.jpg"
	tmdbBack := "https://image.tmdb.org/t/p/w1280/back.jpg"

	files := models.Media{Title: "Files", Type: "movie", UUID: "f", FilePath: "/f.mp4", PosterPath: poster, BackdropPath: backdrop,
		TMDBTrailerURL: "https://www.youtube.com/watch?v=abcdefghijk"}
	tmdb := models.Media{Title: "TMDB art", Type: "movie", UUID: "t", FilePath: "/t.mp4", PosterPath: square, TMDBBackdropURL: tmdbBack}
	bare := models.Media{Title: "No art", Type: "movie", UUID: "n", FilePath: "/n.mp4", PosterPath: square}
	show := models.Series{Title: "Show", UUID: "s", TMDBPosterURL: tmdbPoster, TMDBBackdropURL: tmdbBack}
	for _, row := range []any{&files, &tmdb, &bare, &show} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	episode := models.Media{Title: "Show S1E1", Type: "episode", UUID: "e", FilePath: "/e.mp4", SeriesID: &show.ID}
	if err := db.Create(&episode).Error; err != nil {
		t.Fatal(err)
	}

	list := []services.Notification{
		{ID: "a", MovieIDs: []uint{files.ID}, BackdropURL: "/api/admin/assets/banner_1.jpg"},
		{ID: "b", MovieIDs: []uint{tmdb.ID}},
		{ID: "c", MovieIDs: []uint{bare.ID}, PosterURL: "/api/posters/3"},
		{ID: "d", EpisodeIDs: []uint{episode.ID}},
		{ID: "e", TMDBIDs: []int{9}, PosterURL: tmdbPoster, BackdropURL: "https://image.tmdb.org/t/p/w1280/poster.jpg", TrailerKey: "https://youtu.be/zyxwvutsrqp"},
		{ID: "f", TMDBIDs: []int{8}, PosterURL: "https://image.tmdb.org/t/p/w500"},
		{ID: "g", Event: "low_storage", Title: "Storage is running low"},
		{ID: "isp-4", MovieIDs: []uint{1600000008}, PosterURL: "/api/isp/1/items/4/art/poster"},
		{ID: "h", TMDBIDs: []int{7}, MediaDetails: []services.NotificationMedia{
			{ID: int(bare.ID), SourceType: "local"},
			{ID: int(files.ID), SourceType: "local"},
		}},
	}
	got := map[string]services.Notification{}
	for _, n := range fixNotificationArt(db, list) {
		got[n.ID] = n
	}
	check := func(id, poster, backdrop string) {
		t.Helper()
		n, ok := got[id]
		if !ok {
			t.Fatalf("%s dropped", id)
		}
		if n.PosterURL != poster || n.BackdropURL != backdrop {
			t.Fatalf("%s: poster %q backdrop %q", id, n.PosterURL, n.BackdropURL)
		}
	}
	check("a", "/api/posters/1", "/api/backdrops/1")
	if got["a"].TrailerKey != "abcdefghijk" {
		t.Fatalf("library trailer = %q", got["a"].TrailerKey)
	}
	check("b", "", tmdbBack) // square poster file rejected
	if _, ok := got["c"]; ok {
		t.Fatal("tile without proper art kept")
	}
	check("d", tmdbPoster, tmdbBack) // episode uses its series' art
	check("e", tmdbPoster, "")        // poster reused as backdrop dropped
	if got["e"].TrailerKey != "zyxwvutsrqp" {
		t.Fatalf("trailer key = %q", got["e"].TrailerKey)
	}
	if _, ok := got["f"]; ok {
		t.Fatal("empty TMDB image kept")
	}
	if _, ok := got["g"]; !ok {
		t.Fatal("server event dropped")
	}
	check("isp-4", "/api/isp/1/items/4/art/poster", "")
	h := got["h"]
	if len(h.MediaDetails) != 1 || h.MediaDetails[0].PosterURL != "/api/posters/1" || h.PosterURL != "/api/posters/1" || h.BackdropURL != "/api/backdrops/1" {
		t.Fatalf("details = %+v, top = %q %q", h.MediaDetails, h.PosterURL, h.BackdropURL)
	}
}

func TestKeepArrivals(t *testing.T) {
	var list []services.Notification
	for i := 0; i < 10; i++ {
		list = append(list, services.Notification{ID: "gen", Timestamp: int64(1000 + i)})
	}
	list = append(list, services.Notification{ID: "isp-1", Timestamp: 10}, services.Notification{ID: "isp-2", Timestamp: 20})
	out := keepArrivals(list, 2, 5)
	if len(out) != 5 || out[3].ID != "isp-2" || out[4].ID != "isp-1" || out[0].Timestamp != 1009 {
		t.Fatalf("%+v", out)
	}
	if got := keepArrivals(list[:10], 0, 50); len(got) != 10 {
		t.Fatal("feed without arrivals changed")
	}
}
