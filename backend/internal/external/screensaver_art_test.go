package external

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// artServer answers artwork requests with a PNG of the given size, 404 for
// an unknown path, and counts the requests.
func artServer(sizes map[string][2]int, calls *atomic.Int32) fetchFunc {
	return func(_ context.Context, _ Origin, _ string, path string, _ string) (*http.Response, error) {
		if calls != nil {
			calls.Add(1)
		}
		size, ok := sizes[path]
		if !ok {
			return &http.Response{StatusCode: 404, Body: io.NopCloser(bytes.NewReader(nil))}, nil
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, size[0], size[1]))); err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: 200, ContentLength: int64(buf.Len()), Body: io.NopCloser(&buf)}, nil
	}
}

func TestPlaceholderPath(t *testing.T) {
	for p, want := range map[string]bool{
		"":                                   true,
		"/":                                  true,
		"/images/no-image.jpg":               true,
		"/img/noposter.png":                  true,
		"/posters/No_Poster.webp":            true,
		"/uploads/placeholder.jpg":           true,
		"/uploads/poster-placeholder.jpg":    true,
		"/assets/default.jpg":                true,
		"/assets/default-banner.png":         true,
		"/a/coming-soon.jpg":                 true,
		"/a/404.jpg":                         true,
		"/a/1x1.png":                         true,
		"/a/poster.gif":                      true,
		"/a/poster.svg":                      true,
		"/img.php?file=noimage.jpg":          true,
		"/uploads/default/12345.jpg":         false,
		"/posters/the-dark-knight-2008.jpg":  false,
		"/posters/4045.jpg":                  false,
		"/posters/blankman-1994.jpg":         false,
		"/posters/the-missing-link-2019.jpg": false,
		"/assets/not-found.png":              true,
		"/img.php?id=123":                    false,
		"/p.jpg":                             false,
	} {
		if got := placeholderPath(p); got != want {
			t.Errorf("placeholderPath(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestProperSize(t *testing.T) {
	for _, c := range []struct {
		w, h   int
		poster bool
		want   bool
	}{
		{400, 600, true, true},
		{1000, 1500, true, true},
		{200, 300, true, true},
		{150, 225, true, false},    // too small
		{600, 600, true, false},    // square
		{1280, 720, true, false},   // landscape
		{400, 800, true, false},    // too tall
		{1280, 720, false, true},   // 16:9
		{1920, 800, false, true},   // 2.4:1
		{960, 540, false, true},    // smallest
		{780, 439, false, false},   // too small
		{1200, 1200, false, false}, // square
		{3000, 1000, false, false}, // too wide
		{400, 600, false, false},   // portrait
		{0, 0, false, false},
	} {
		if got := properSize(c.w, c.h, c.poster); got != c.want {
			t.Errorf("properSize(%d, %d, %v) = %v, want %v", c.w, c.h, c.poster, got, c.want)
		}
	}
}

func TestImageSize(t *testing.T) {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewGray(image.Rect(0, 0, 321, 123)))
	if w, h, ok := imageSize(buf.Bytes()); !ok || w != 321 || h != 123 {
		t.Fatalf("png = %d %d %v", w, h, ok)
	}
	riff := func(chunk string, body []byte) []byte {
		b := append([]byte("RIFF\x00\x00\x00\x00WEBP"+chunk+"\x00\x00\x00\x00"), body...)
		return append(b, make([]byte, 16)...)
	}
	vp8x := make([]byte, 10)
	vp8x[4], vp8x[5], vp8x[6] = 0x7f, 0x07, 0x00 // 1919 + 1
	vp8x[7], vp8x[8], vp8x[9] = 0x37, 0x04, 0x00 // 1079 + 1
	if w, h, ok := imageSize(riff("VP8X", vp8x)); !ok || w != 1920 || h != 1080 {
		t.Fatalf("vp8x = %d %d %v", w, h, ok)
	}
	vp8 := make([]byte, 10)
	vp8[3], vp8[4], vp8[5] = 0x9d, 0x01, 0x2a
	binary.LittleEndian.PutUint16(vp8[6:], 1280)
	binary.LittleEndian.PutUint16(vp8[8:], 720)
	if w, h, ok := imageSize(riff("VP8 ", vp8)); !ok || w != 1280 || h != 720 {
		t.Fatalf("vp8 = %d %d %v", w, h, ok)
	}
	vp8l := make([]byte, 5)
	vp8l[0] = 0x2f
	binary.LittleEndian.PutUint32(vp8l[1:], uint32(400-1)|uint32(600-1)<<14)
	if w, h, ok := imageSize(riff("VP8L", vp8l)); !ok || w != 400 || h != 600 {
		t.Fatalf("vp8l = %d %d %v", w, h, ok)
	}
	if _, _, ok := imageSize([]byte("<html>")); ok {
		t.Fatal("html decoded as an image")
	}
}

func TestScreensaverRejectsImproperArt(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{Name: "ISP", Enabled: true, Visibility: Visibility{Published: true, TV: true}, Origin: Origin{Address: "https://private.example", IP: "192.168.1.12"}}
	if err = db.Create(&src).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	add := func(title, poster, banner string) Item {
		t.Helper()
		it := Item{SourceID: src.ID, AddedAt: now, Entry: Entry{Title: title, Year: 2025, Path: "/" + title + ".mp4", PosterPath: poster, BannerPath: banner}}
		if err := db.Create(&it).Error; err != nil {
			t.Fatal(err)
		}
		return it
	}
	good := add("Good", "/p.jpg", "/b.jpg")
	add("Placeholder poster", "/images/no-image.jpg", "/b.jpg")
	add("Default banner", "/p.jpg", "/default-banner.jpg")
	add("Square banner", "/p.jpg", "/square.jpg")
	add("Small poster", "/tiny.jpg", "/b.jpg")
	add("Poster as banner", "/p.jpg", "/p.jpg")
	add("Broken banner", "/p.jpg", "/gone.jpg")
	add("No banner", "/p.jpg", "")
	// Matched TMDB artwork needs no provider art and no request.
	matched := func(title, poster, key string, m Metadata) {
		t.Helper()
		it := add(title, poster, "")
		m.SourceID, m.Identity = src.ID, key
		if err := db.Model(&it).Update("auto_key", key).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
	}
	matched("Matched", "", "auto:movie:1", Metadata{MatchID: 1, Name: "Matched", Poster: "/poster.jpg", Backdrop: "/backdrop.jpg"})
	// A TMDB backdrop doesn't excuse a placeholder poster from the provider.
	matched("Mixed", "/noposter.png", "auto:movie:2", Metadata{MatchID: 2, Name: "Mixed", Backdrop: "/backdrop.jpg"})

	var calls atomic.Int32
	b := tvBridge{&service{db: db, get: artServer(map[string][2]int{
		"/p.jpg": {400, 600}, "/b.jpg": {1280, 720}, "/square.jpg": {800, 800}, "/tiny.jpg": {100, 150},
	}, &calls)}, TVCatalog{Occupied: func() (bool, error) { return false, nil }}}
	ctx := context.Background()
	anchors, err := b.newestAnchors(ctx, false, 50)
	if err != nil {
		t.Fatal(err)
	}
	titles := func() map[string]ScreensaverTitle {
		out := map[string]ScreensaverTitle{}
		list, complete := b.screensaverTitles(ctx, anchors, false)
		if !complete {
			t.Fatal("artwork checks cut short")
		}
		for _, x := range list {
			out[x.Title] = x
		}
		return out
	}
	got := titles()
	if len(got) != 2 || got["Matched"].Poster == "" || got["Matched"].Backdrop == "" {
		t.Fatalf("slides = %+v", got)
	}
	if x, ok := got["Good"]; !ok || x.ID != tvID(good.ID) {
		t.Fatalf("good title missing: %+v", got)
	}
	// /p.jpg twice (poster, banner), /b.jpg, /square.jpg, /tiny.jpg, /gone.jpg.
	if n := calls.Load(); n != 5 {
		t.Fatalf("artwork requests = %d, want 5", n)
	}
	// Verdicts are kept: the next screen saver reads no image.
	calls.Store(0)
	if again := titles(); len(again) != 2 || calls.Load() != 0 {
		t.Fatalf("second pass: %d slides, %d requests", len(again), calls.Load())
	}
}

func TestArtFileOKAndTMDBImages(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, w, h int) string {
		t.Helper()
		var buf bytes.Buffer
		png.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h)))
		p := dir + "/" + name
		if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	poster, banner := write("poster.png", 400, 600), write("banner.png", 1920, 1080)
	if !ArtFileOK(poster, true) || ArtFileOK(poster, false) || !ArtFileOK(banner, false) || ArtFileOK(banner, true) {
		t.Fatal("size rule on files")
	}
	if ArtFileOK(write("placeholder.png", 1920, 1080), false) || ArtFileOK(dir+"/missing.png", false) || ArtFileOK("", true) {
		t.Fatal("placeholder or missing file accepted")
	}
	// A replaced file is checked again.
	write("banner.png", 500, 500)
	if ArtFileOK(banner, false) {
		t.Fatal("stale verdict after the file changed")
	}
	if !IsTMDBImage("https://image.tmdb.org/t/p/w780/abc.jpg") || IsTMDBImage("https://image.tmdb.org/t/p/") || IsTMDBImage("/api/x") || IsTMDBImage("") {
		t.Fatal("TMDB image check")
	}
}

func TestScreensaverFeedIsKept(t *testing.T) {
	db, err := openCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	src := Source{Name: "ISP", Enabled: true, Visibility: Visibility{Published: true, TV: true}, Origin: Origin{Address: "https://private.example", IP: "192.168.1.12"}}
	db.Create(&src)
	db.Create(&Item{SourceID: src.ID, AddedAt: time.Now().Unix(), Entry: Entry{Title: "Film", Year: 2025, Path: "/f.mp4", PosterPath: "/p.jpg", BannerPath: "/b.jpg"}})
	var calls atomic.Int32
	b := tvBridge{&service{db: db, get: artServer(map[string][2]int{"/p.jpg": {400, 600}, "/b.jpg": {1280, 720}}, &calls)}, TVCatalog{Occupied: func() (bool, error) { return false, nil }}}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/api/screensaver", nil)
	if f := b.screensaver(c); len(f.New) != 1 {
		t.Fatalf("feed = %+v", f)
	}
	// Kept: a new title doesn't show until the feed is rebuilt.
	db.Create(&Item{SourceID: src.ID, AddedAt: time.Now().Unix(), Entry: Entry{Title: "Later", Year: 2025, Path: "/l.mp4", PosterPath: "/p.jpg", BannerPath: "/b.jpg"}})
	if f := b.screensaver(c); len(f.New) != 1 {
		t.Fatalf("feed rebuilt early: %+v", f)
	}
	b.saver.until = time.Time{}
	if f := b.screensaver(c); len(f.New) != 2 {
		t.Fatalf("rebuilt feed = %+v", f)
	}
}
