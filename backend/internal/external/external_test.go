package external

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestOriginAndPath(t *testing.T) {
	o := Origin{"https://media.example.org", "172.17.50.240"}
	if err := o.validate(); err != nil {
		t.Fatal(err)
	}
	for _, ip := range []string{"localhost", "127.0.0.1", "0.0.0.0", "169.254.169.254", "::1", "224.0.0.1"} {
		if (Origin{o.Address, ip}).validate() == nil {
			t.Error(ip)
		}
	}
	for _, address := range []string{"http://example.org", "https://a@example.org", "https://example.org/path", "https://example.org:8443", "https://example.org?name=a"} {
		if (Origin{address, o.IP}).validate() == nil {
			t.Error(address)
		}
	}
	for _, p := range []string{"https://other.org/video", "//other.org", "/a/%2e%2e/b", "/%2fother.org", "/file?token=secret", "/file#fragment", "/bad%00"} {
		if validPath(p) {
			t.Error(p)
		}
	}
	if !validPath("/Movies/Season%2001/1.mp4") {
		t.Fatal("encoded space rejected")
	}
}

func TestExternalLifecycle(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "homeflix.db")
	remote := filepath.Join(dir, "external")
	t.Setenv("HOMEFLIX_EXTERNAL_DIR", remote)
	db, err := gorm.Open(sqlite.Open(main), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql, _ := db.DB()
	sql.SetMaxOpenConns(1)
	defer sql.Close()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	t.Setenv("HOMEFLIX_EXTERNAL_ADMIN_TOKEN", "")
	Register(router.Group("/api"), nil, nil)
	if _, err := os.Stat(remote); !os.IsNotExist(err) || len(router.Routes()) != 0 {
		t.Fatal("disabled feature created tables or routes")
	}
	for _, q := range []string{"CREATE TABLE media (id INTEGER PRIMARY KEY, type TEXT, tmdb_id INTEGER, deleted_at datetime, title TEXT, file_path TEXT)", "INSERT INTO media VALUES (1,'movie',123,NULL,'Custom title','/keep.mp4')"} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	lookup := func(ids []int) ([]int, error) {
		var matches []int
		err := db.Raw("SELECT DISTINCT tmdb_id FROM media WHERE deleted_at IS NULL AND type = ? AND tmdb_id IN ?", "movie", ids).Scan(&matches).Error
		return matches, err
	}
	token := strings.Repeat("x", 40)
	t.Setenv("HOMEFLIX_EXTERNAL_ADMIN_TOKEN", token)
	t.Setenv("HOMEFLIX_EXTERNAL_PRESET", "off")
	calls := 0
	feed := `[{"title":"Film","captions":[{"path":"/film.srt","language":"bn"}],"tmdb_id":123,"description":"Sample overview","banner_path":"/cover.jpg","poster_path":"/bad.svg","path":"/film.mp4"},{"title":"Repeat","path":"/film.mp4"}]`
	register(router.Group("/api"), lookup, func(ctx context.Context, o Origin, method, path, r string) (*http.Response, error) {
		calls++
		res := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(feed))}
		switch path {
		case "/":
			if method != "HEAD" {
				t.Error("expected HEAD")
			}
		case "/shows/Example-S05E06-1080P.mp4":
			if method != "HEAD" {
				t.Fatal("direct video discovery requested the body")
			}
			res.Header.Set("Content-Type", "video/mp4")
		case "/movies":
			res.Header.Set("Content-Type", "text/html; charset=utf-8")
			res.Body = io.NopCloser(strings.NewReader(`<a href="/film.mp4">Example</a>`))
		case "/catalog.json":
		case "/cover.jpg":
			res.Body = io.NopCloser(strings.NewReader("\xff\xd8\xffsample"))
		case "/bad.svg":
			res.Body = io.NopCloser(strings.NewReader("<svg></svg>"))
		case "/4K.mp4":
			res.StatusCode = 200
		case "/film.srt":
			res.Body = io.NopCloser(strings.NewReader("1\n00:00:01,000 --> 00:00:02,500\nবাংলা\n"))
		case "/film.mp4":
			if r == "bytes=0-1023" {
				res.StatusCode = 206
				res.Header.Set("Content-Type", "video/mp4")
				res.Header.Set("Content-Range", "bytes 0-1023/4096")
				res.Body = io.NopCloser(strings.NewReader(strings.Repeat("v", 1024)))
				break
			}

			if r != "bytes=1-2" {
				t.Fatal(r)
			}
			res.StatusCode = 206
			res.Header.Set("Content-Type", "video/mp4")
			res.Header.Set("Content-Range", "bytes 1-2/10")
			res.Header.Set("Set-Cookie", "private")
			res.Body = io.NopCloser(strings.NewReader("ab"))
		default:
			t.Fatal(path)
		}
		return res, nil
	}, func(e Entry) (Metadata, error) {
		return Metadata{Name: "Matched film", Poster: "/poster.jpg", Backdrop: "https://invalid.example/cover.jpg"}, nil
	})
	call := func(method, path, data string, status int, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/admin/external"+path, strings.NewReader(data))
		req.RemoteAddr = "192.168.0.12:1000"
		req.Header.Set("Authorization", "Bearer "+token)
		for i := 0; i < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: expected %d got %d %s", method, path, status, w.Code, w.Body)
		}
		return w
	}
	source := `{"name":"Test","address":"https://media.example.org","ip":"172.17.50.240"}`
	call("POST", "/test", source, 401, "Authorization", "")
	call("POST", "/test", source, 403, "X-Forwarded-For", "127.0.0.1")
	if calls != 0 {
		t.Fatal("unauthorized network request")
	}
	call("POST", "/test", source, 200)
	if call("GET", "", "", 200).Body.String() != "[]" {
		t.Fatal("test saved a source")
	}
	call("POST", "", source, 200)
	beforeScan := calls
	call("POST", "/1/discover", `{"page":"https://different.example/movies"}`, 400)
	call("POST", "/1/discover", `{"page":"/movies?token=secret"}`, 400)
	var found discovery
	if err := json.Unmarshal(call("POST", "/1/discover", `{"page":"https://media.example.org/movies"}`, 200).Body.Bytes(), &found); err != nil || len(found.Entries) != 1 || calls != beforeScan+1 {
		t.Fatal("expected one request and one candidate", err, found)
	}
	if err := json.Unmarshal(call("POST", "/1/discover", `{"page":"https://media.example.org/shows/Example-S05E06-1080P.mp4"}`, 200).Body.Bytes(), &found); err != nil || len(found.Entries) != 1 || found.Entries[0].Title != "Example" || found.Entries[0].Episode == nil || *found.Entries[0].Episode != 6 {
		t.Fatal("bad video discovery", found)
	}
	call("POST", "/1/discover", `{"page":"/video.mp4?season=1"}`, 400)
	if call("GET", "/1/items", "", 200).Body.String() != "[]" {
		t.Fatal("discovery wrote rows")
	}
	batch := `{"manifest":"/catalog.json"}`
	var r Review
	if err := json.Unmarshal(call("POST", "/1/review", batch, 200).Body.Bytes(), &r); err != nil || len(r.New) != 1 || r.LocalMovies != 1 || r.Skipped != 1 {
		t.Fatal(r, err)
	}
	if call("GET", "/1/items", "", 200).Body.String() != "[]" {
		t.Fatal("review mutated catalog")
	}
	approved := `{"manifest":"/catalog.json","approval":"` + r.Digest + `"}`
	orig := feed
	feed = `[{"title":"Other","path":"/other.mp4"}]`
	call("POST", "/1/import", approved, 409)
	feed = orig
	call("POST", "/1/import", approved, 200)
	call("POST", "/1/import", approved, 409)
	feed = "[]"
	call("POST", "/1/review", batch, 400)
	call("POST", "/1/items/1/metadata", "", 200)
	var page Page
	if err := json.Unmarshal(call("GET", "/1/browse?q=matched&kind=movie", "", 200).Body.Bytes(), &page); err != nil || page.Total != 1 || len(page.Cards) != 1 || !page.Cards[0].Local || page.Cards[0].Metadata == nil || page.Cards[0].Metadata.Poster != "/poster.jpg" || page.Cards[0].Metadata.Backdrop != "" {
		t.Fatal("bad enriched results", page, err)
	}
	// Same TMDB numeric ID, two editions, a TV special and two episodes.
	entries := []Entry{
		{Title: "Another edition", Path: "/4K.mp4", TMDB: 123, Quality: "4K"},
		{Title: "Special", Path: "/special.mp4", TMDB: 123, Season: ptr(0), Episode: ptr(1)},
		{Title: "Show", Path: "/e1.mp4", TMDB: 123, Season: ptr(1), Episode: ptr(1)},
		{Title: "Show", Path: "/e2.mp4", TMDB: 123, Season: ptr(1), Episode: ptr(2)},
	}
	for i := 0; i < 25; i++ {
		entries = append(entries, Entry{Title: "Untitled", Path: fmt.Sprintf("/%d.mp4", i)})
	}
	add := Batch{Entries: entries}
	body, _ := json.Marshal(add)
	var plan Review
	if err := json.Unmarshal(call("POST", "/1/review", string(body), 200).Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	add.Approval = plan.Digest
	body, _ = json.Marshal(add)
	call("POST", "/1/import", string(body), 200)
	read := func(query string) Page {
		var result Page
		if err := json.Unmarshal(call("GET", "/1/browse"+query, "", 200).Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	if p := read("?q=another"); len(p.Cards) != 1 || len(p.Cards[0].Versions) != 2 || !p.Cards[0].Local || p.Cards[0].Metadata == nil {
		t.Fatal("version grouping lost", p)
	}
	if p := read("?kind=episode"); len(p.Cards) != 3 || p.Cards[0].Local || p.Cards[0].Metadata != nil {
		t.Fatal("episode collision", p)
	}
	if p := read("?page=2"); p.Total != 29 || len(p.Cards) != 5 || p.Pages != 2 {
		t.Fatal("bad paging", p)
	}
	if p := read("?q=%25"); p.Total != 0 {
		t.Fatal("wildcard search", p)
	}
	call("GET", "/1/browse?page=-1", "", 400)
	call("POST", "/1/items/6/metadata", "", 400)
	call("POST", "/1/items/1/probe", "", 200)
	call("POST", "/1/items/2/probe", "", 200)
	if p := read("?kind=episode"); p.Summary.Movies != 26 || p.Summary.Episodes != 3 || p.Summary.Versions != 30 || p.Summary.Passed != 1 || p.Summary.Failed != 1 || p.Summary.Banners != 1 || p.Summary.Descriptions != 1 || p.Source.LastAdded != 29 || p.Source.LastImport == nil {
		t.Fatalf("wrong overview: %+v, source: %+v", p.Summary, p.Source)
	}
	call("GET", "/1/items/1/art/poster", "", 502)
	if got := call("GET", "/1/items/1/art/banner", "", 200).Header().Get("Content-Type"); got != "image/jpeg" {
		t.Fatal(got)
	}
	call("POST", "/1/review", `{"entries":[{"title":"bad","path":"/file.mp4","poster_path":"https://other.org/a.jpg"}]}`, 400)
	call("PUT", "/1", `{"preference":"isp_only"}`, 204)
	call("POST", "/1/items/1/metadata", "", 400)
	if p := read("?q=matched"); p.Total != 0 {
		t.Fatal("TMDB search leaked into ISP only mode")
	}
	if p := read("?q=another"); p.Cards[0].Metadata != nil || p.Source.Preference != "isp_only" {
		t.Fatal("TMDB artwork leaked into ISP only mode")
	}
	call("PUT", "/1", `{"preference":"isp"}`, 204)
	if p := read("?q=matched"); p.Cards[0].Metadata == nil || p.Source.Preference != "isp" {
		t.Fatal("previous TMDB details lost")
	}
	stream := "/1/items/1/stream"
	grant := call("POST", stream, "", 204).Result().Cookies()[0]
	if !grant.HttpOnly || grant.Path != "/api/admin/external"+stream || strings.Contains(grant.Value, token) {
		t.Fatal("unsafe playback cookie")
	}
	creds := grant.Name + "=" + grant.Value
	call("GET", stream, "", 206, "Authorization", "", "Cookie", creds, "Range", "bytes=1-2")
	call("GET", "/1/items/2/stream", "", 401, "Authorization", "", "Cookie", creds)
	call("GET", "/1/browse", "", 401, "Authorization", "", "Cookie", creds)
	call("POST", stream, "", 401, "Authorization", "", "Cookie", creds)
	call("GET", stream, "", 403, "Authorization", "", "Cookie", creds, "X-Forwarded-For", "192.168.1.10")
	if call("DELETE", stream, "", 204).Result().Cookies()[0].MaxAge >= 0 {
		t.Fatal("cookie not removed")
	}
	if got := call("GET", "/1/items/1/subtitles?track=0", "", 200).Body.String(); !strings.Contains(got, "বাংলা") {
		t.Fatal(got)
	}
	call("GET", "/1/items/1/subtitles?track=1", "", 404)

	call("GET", stream, "", 416, "Range", "bytes=1-2,5-6")
	w := call("GET", stream, "", 206, "Range", "bytes=1-2")
	if w.Body.String() != "ab" || w.Header().Get("Set-Cookie") != "" || w.Header().Get("Content-Range") != "bytes 1-2/10" {
		t.Fatal("invalid stream relay")
	}
	call("PUT", "/1", `{"enabled":false}`, 204)
	call("GET", stream, "", 409)
	call("POST", "/1/discover", `{"page":"/movies"}`, 409)
	call("POST", "/1/items/1/metadata", "", 409)
	call("DELETE", "/1", "", 204)
	var n int64
	other, err := openCatalog(remote)
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := other.DB()
	defer pool.Close()
	after, err := os.ReadFile(main)
	if err != nil || !bytes.Equal(before, after) || db.Migrator().HasTable(&Source{}) || db.Migrator().HasTable(&Item{}) {
		t.Fatal("library file changed")
	}
	if other.Model(&Metadata{}).Count(&n).Error != nil || n != 0 {
		t.Fatal("orphaned metadata")
	}
	if other.Model(&Item{}).Count(&n).Error != nil || n != 0 {
		t.Fatal("orphaned items")
	}
	if db.Table("media").Where("title = 'Custom title' AND file_path = '/keep.mp4' AND deleted_at IS NULL").Count(&n).Error != nil || n != 1 {
		t.Fatal("local library changed")
	}
}

func TestRangeLength(t *testing.T) {
	for _, test := range []struct {
		req, resp string
		want      int64
	}{
		{"bytes=0-1023", "bytes 0-1023/123456", 1024},
		{"bytes=0-1023", "bytes 0-2047/123456", -1},
		{"bytes=2-", "bytes 2-9/10", 8},
		{"bytes=-5", "bytes 5-9/10", 5},
		{"bytes=0-5", "bytes 0-3/4", 4},
		{"bytes=2-3", "bytes 0-1/10", -1},
		{"bytes=1-4", "bytes 1-4/4", -1},
		{"bytes=1-4", "bogus", -1},
	} {
		if got := rangeLength(test.req, test.resp); got != test.want {
			t.Errorf("%s %s: got %d", test.req, test.resp, got)
		}
	}
}

func TestRejectUnknownDatabase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, catalogName)
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE media (id INTEGER PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	pool.Close()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := openCatalog(dir); err == nil {
		t.Fatal("adopted foreign database")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("foreign database changed")
	}
}

func ptr(n int) *int { return &n }
