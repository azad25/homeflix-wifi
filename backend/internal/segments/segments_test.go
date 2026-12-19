package segments

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// A made-up key: the tests check where it may and may not appear.
const testKey = "test-key-0000-1111-zzzz"

type fakes struct {
	tidb, idb, tmdb *httptest.Server
	tidbCalls       atomic.Int32
	idbCalls        atomic.Int32
	auth            atomic.Value // last Authorization header seen by TheIntroDB
	tidbBody        string
	tidbStatus      int
	idbBody         string
}

func setup(t *testing.T) *fakes {
	t.Helper()
	f := &fakes{tidbStatus: 200}
	f.auth.Store("")
	f.tidb = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.tidbCalls.Add(1)
		f.auth.Store(r.Header.Get("Authorization"))
		if r.URL.Path != "/media" || r.URL.Query().Get("tmdb_id") != "1396" || r.URL.Query().Get("tvdb_id") != "" || r.URL.Query().Get("season") != "1" || r.URL.Query().Get("episode") != "2" {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(f.tidbStatus)
		_, _ = w.Write([]byte(f.tidbBody))
	}))
	f.idb = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.idbCalls.Add(1)
		if r.Header.Get("Authorization") != "" {
			t.Errorf("IntroDB got an Authorization header")
		}
		if r.URL.Query().Get("imdb_id") != "tt0903747" || f.idbBody == "" {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write([]byte(f.idbBody))
	}))
	f.tmdb = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tv/1396/external_ids" {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write([]byte(`{"imdb_id":"tt0903747","tvdb_id":81189}`))
	}))
	t.Cleanup(func() { f.tidb.Close(); f.idb.Close(); f.tmdb.Close() })
	oldT, oldI, oldM := TheIntroDBBase, IntroDBBase, TMDBBase
	TheIntroDBBase, IntroDBBase, TMDBBase = f.tidb.URL, f.idb.URL, f.tmdb.URL
	t.Cleanup(func() { TheIntroDBBase, IntroDBBase, TMDBBase = oldT, oldI, oldM })
	t.Setenv("TMDB_API_KEY", "tmdb-test-token.with.dots")
	t.Setenv("HOMEFLIX_SKIP_INTRO", "")
	t.Setenv("HOMEFLIX_SKIP_INTRO_FILE", filepath.Join(t.TempDir(), "settings.json"))
	current.Store(nil)
	idMu.Lock()
	idCache = map[int]struct {
		ids
		at time.Time
	}{}
	idMu.Unlock()
	cooldownMu.Lock()
	cooldown = map[string]time.Time{}
	cooldownMu.Unlock()
	keyProblem.Delete("theintrodb")
	g, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "db.sqlite")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Init(g); err != nil {
		t.Fatal(err)
	}
	return f
}

func q() Query {
	return Query{Key: "media:7", TMDB: 1396, Season: 1, Episode: 2, Duration: 2880, Trusted: true}
}

const goodTIDB = `{"tvdb_id":81189,"type":"tv","season":1,"episode":2,"group_duration_ms":2885000,
 "intro":[{"start_ms":null,"end_ms":45000,"confidence":0.4},{"start_ms":60000,"end_ms":110000,"confidence":0.92}],
 "recap":[{"start_ms":0,"end_ms":30000,"confidence":0.9}],
 "credits":[{"start_ms":2790000,"end_ms":null,"confidence":0.8}]}`

func TestTheIntroDBTimesWithKey(t *testing.T) {
	f := setup(t)
	f.tidbBody = goodTIDB
	if err := Save(Settings{Enabled: true, APIKey: "  Bearer " + testKey + " "}); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)

	r, ok := Lookup(context.Background(), q())
	if !ok {
		t.Fatal("expected times")
	}
	if f.auth.Load().(string) != "Bearer "+testKey {
		t.Fatalf("key not sent as a Bearer token")
	}
	// The low-confidence intro is skipped; the confident one is used.
	if r.Intro == nil || r.Intro.Start != 60 || r.Intro.End != 110 {
		t.Fatalf("intro = %+v", r.Intro)
	}
	if r.Recap == nil || r.Recap.End != 30 {
		t.Fatalf("recap = %+v", r.Recap)
	}
	if r.Credits == nil || r.Credits.Start != 2790 || r.Credits.End != 2880 || r.AfterCredits {
		t.Fatalf("credits = %+v after=%v", r.Credits, r.AfterCredits)
	}
	if r.Source != "theintrodb" {
		t.Fatalf("source = %q", r.Source)
	}
	out, _ := json.Marshal(r)
	view, _ := json.Marshal(Public())
	for _, s := range []string{string(out), string(view), logs.String()} {
		if strings.Contains(s, testKey) {
			t.Fatalf("key leaked: %s", s)
		}
	}
	if !strings.Contains(string(view), `"key_set":true`) || !strings.Contains(string(view), `"key_hint":"zzzz"`) {
		t.Fatalf("view = %s", view)
	}
	// Cached: a second lookup doesn't call out.
	n := f.tidbCalls.Load()
	if _, ok := Lookup(context.Background(), q()); !ok || f.tidbCalls.Load() != n {
		t.Fatalf("second lookup went out again")
	}
	// The settings file is owner-only.
	if st, err := os.Stat(os.Getenv("HOMEFLIX_SKIP_INTRO_FILE")); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("settings file mode: %v %v", st.Mode(), err)
	}
}

func TestNoKeyNoHeader(t *testing.T) {
	f := setup(t)
	f.tidbBody = goodTIDB
	if _, ok := Lookup(context.Background(), q()); !ok {
		t.Fatal("expected times without a key")
	}
	if f.auth.Load().(string) != "" {
		t.Fatal("Authorization sent without a key")
	}
}

func TestOtherCutIsRejected(t *testing.T) {
	f := setup(t)
	// TheIntroDB's times are for a 40-minute cut; this file is 48 minutes.
	f.tidbBody = strings.Replace(goodTIDB, "2885000", "2400000", 1)
	if _, ok := Lookup(context.Background(), q()); ok {
		t.Fatal("times for another cut were used")
	}
}

func TestIntroDBFallback(t *testing.T) {
	f := setup(t)
	f.tidbStatus = 404
	f.idbBody = `{"imdb_id":"tt0903747","intro":{"start_ms":5000,"end_ms":62000,"confidence":0.81},
	 "recap":null,"outro":{"start_ms":2700000,"end_ms":2800000,"confidence":0.7}}`
	r, ok := Lookup(context.Background(), q())
	if !ok || r.Source != "introdb" || r.Intro == nil || r.Intro.End != 62 {
		t.Fatalf("fallback = %+v %v", r, ok)
	}
	// Credits end 80 s before the end: a scene follows.
	if r.Credits == nil || !r.AfterCredits {
		t.Fatalf("after credits = %+v", r)
	}
}

func TestLowConfidenceAndOddTimesDropped(t *testing.T) {
	f := setup(t)
	f.tidbStatus = 404
	f.idbBody = `{"intro":{"start_ms":0,"end_ms":2000000,"confidence":0.9},
	 "outro":{"start_ms":2750000,"end_ms":null,"confidence":0.3}}`
	if r, ok := Lookup(context.Background(), q()); ok {
		t.Fatalf("expected nothing, got %+v", r)
	}
}

func TestAutoMatchNeedsConfirmedRunningTime(t *testing.T) {
	f := setup(t)
	f.tidbBody = strings.Replace(goodTIDB, `"group_duration_ms":2885000,`, "", 1)
	f.idbBody = `{"intro":{"start_ms":5000,"end_ms":62000,"confidence":0.9}}`
	un := q()
	un.Trusted = false
	un.Key = "isp:9"
	if r, ok := Lookup(context.Background(), un); ok {
		t.Fatalf("unconfirmed automatic match was used: %+v", r)
	}
	f.tidbBody = goodTIDB
	un.Key = "isp:10"
	if _, ok := Lookup(context.Background(), un); !ok {
		t.Fatal("confirmed automatic match was not used")
	}
}

func TestRefusedKeyFallsBackWithoutIt(t *testing.T) {
	f := setup(t)
	f.tidb.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.auth.Store(r.Header.Get("Authorization"))
		if r.Header.Get("Authorization") != "" {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(goodTIDB))
	})
	if err := Save(Settings{Enabled: true, APIKey: testKey}); err != nil {
		t.Fatal(err)
	}
	if _, ok := Lookup(context.Background(), q()); !ok {
		t.Fatal("no times after the key was refused")
	}
	if Public().KeyNote == "" {
		t.Fatal("Settings doesn't say the key was refused")
	}
}

func TestOffAndNetworkTrouble(t *testing.T) {
	f := setup(t)
	f.tidbBody = goodTIDB
	if err := Save(Settings{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if _, ok := Lookup(context.Background(), q()); ok || f.tidbCalls.Load() != 0 {
		t.Fatal("lookup ran while switched off")
	}
	_ = Save(Settings{Enabled: true})
	f.tidbStatus = 500
	if _, ok := Lookup(context.Background(), q()); ok {
		t.Fatal("expected nothing on a server error")
	}
	// The failure wasn't cached as a miss.
	var n int64
	store().Model(&MediaSegment{}).Count(&n)
	if n != 0 {
		t.Fatalf("a provider error was cached (%d rows)", n)
	}
}

func TestValidateKey(t *testing.T) {
	for _, k := range []string{"short", "has space inside", strings.Repeat("x", 300), "tab\there1"} {
		if ValidateKey(k) == nil {
			t.Errorf("accepted %q", k)
		}
	}
	if ValidateKey("") != nil || ValidateKey(testKey) != nil {
		t.Error("rejected a good value")
	}
}
