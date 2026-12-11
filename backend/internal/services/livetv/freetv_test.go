package livetv

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const freeTVSample = `#EXTM3U x-tvg-url="https://epg.example/a.xml.gz"
#EXTINF:-1 tvg-name="Somoy TV" tvg-logo="https://img/somoy-free.png" tvg-id="Somoy.bd" tvg-country="BD" group-title="Bangladesh",Somoy TV Ⓢ
https://free.example/somoy.m3u8
#EXTINF:-1 tvg-name="Desh TV" tvg-logo="https://img/desh.png" tvg-id="DeshTV.bd" tvg-country="BD" group-title="Bangladesh",Desh TV Ⓖ
https://free.example/desh.m3u8
#EXTINF:-1 tvg-name="BBC One" tvg-logo="https://img/bbc1.png" tvg-id="BBCOne.uk" tvg-country="GB" group-title="UK",BBC One Ⓖ
https://free.example/bbc1.m3u8
#EXTINF:-1 tvg-name="Al Jazeera" tvg-logo="https://img/aje.png" tvg-id="AlJazeeraEnglish.qa" group-title="News",Al Jazeera
https://free.example/aje.m3u8
#EXTINF:-1 tvg-name="Euronews" tvg-logo="https://img/euronews.png" tvg-id="EuronewsEnglish.fr" group-title="News",Euronews Ⓨ
https://www.youtube.com/@euronews/live
#EXTINF:-1 tvg-name="Fox Weather" tvg-logo="https://img/fox.png" tvg-id="FoxWeather.us" group-title="Weather",Fox Weather
https://free.example/foxweather.m3u8
#EXTINF:-1 tvg-name="Twitch Only" tvg-id="TwitchOnly.al" tvg-country="AL" group-title="Albania",Twitch Only Ⓣ
https://www.twitch.tv/someone
#EXTINF:-1 tvg-name="ABP News" tvg-id="[ABP News](https://abplive.com)" tvg-country="IN" group-title="India",ABP News
https://free.example/abp.m3u8
#EXTINF:-1 tvg-name="Pluto Action" group-title="VOD Movies (EN)",Pluto TV Action
https://free.example/pluto-action.m3u8
#EXTINF:-1 tvg-name="MTV Lebanon" tvg-id="MTVLebanon.lb" group-title="Lebanon",MTV Lebanon
https://free.example/mtv.m3u8
#EXTINF:-1 tvg-name="Shop" tvg-id="ShopChannel.bd" tvg-country="BD" group-title="Bangladesh",Shop Channel
https://free.example/shop.m3u8
`

func TestParseM3UEntriesKeepsAttributesAndName(t *testing.T) {
	es := parseM3UEntries(strings.NewReader(freeTVSample))
	if len(es) != 11 {
		t.Fatalf("got %d entries", len(es))
	}
	e := es[0]
	if e.Name != "Somoy TV Ⓢ" || e.Attrs["tvg-id"] != "Somoy.bd" || e.Attrs["tvg-country"] != "BD" || e.URL != "https://free.example/somoy.m3u8" {
		t.Fatalf("entry: %+v", e)
	}
	// A comma inside an attribute value doesn't cut the name.
	x := parseM3UEntries(strings.NewReader("#EXTINF:-1 group-title=\"News, World\",My Name\nhttps://x/y.m3u8\n"))
	if len(x) != 1 || x[0].Name != "My Name" || x[0].Attrs["group-title"] != "News, World" {
		t.Fatalf("entry: %+v", x)
	}
}

func TestBuildCatalogAddsFreeTV(t *testing.T) {
	mux := http.NewServeMux()
	j := func(v interface{}) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { json.NewEncoder(w).Encode(v) }
	}
	mux.HandleFunc("/channels.json", j([]map[string]interface{}{
		{"id": "Somoy.bd", "name": "Somoy TV", "country": "BD", "categories": []string{"news"}},
		{"id": "BBCOne.uk", "name": "BBC One", "country": "UK", "categories": []string{"general"}},
		{"id": "ShopChannel.bd", "name": "Shop Channel", "country": "BD", "categories": []string{"shop"}},
		{"id": "AlJazeeraEnglish.qa", "name": "Al Jazeera English", "country": "QA", "categories": []string{"news"}},
	}))
	mux.HandleFunc("/streams.json", j([]map[string]interface{}{
		{"channel": "Somoy.bd", "url": "https://a.example/somoy.m3u8", "quality": "720p"},
		{"channel": "BBCOne.uk", "url": "https://a.example/bbc1.m3u8"},
	}))
	mux.HandleFunc("/logos.json", j([]map[string]interface{}{}))
	mux.HandleFunc("/freetv.m3u8", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, freeTVSample) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	oldBases, oldFree := sourceBases, FreeTVPlaylist
	sourceBases, FreeTVPlaylist = []string{srv.URL + "/"}, srv.URL+"/freetv.m3u8"
	defer func() { sourceBases, FreeTVPlaylist = oldBases, oldFree }()

	st := Settings{Countries: []string{"BD", "GB", InternationalCountry}, ExcludeCategories: []string{"shop"}, FreeTV: true}
	cat, err := buildCatalog(context.Background(), srv.Client(), srv.Client(), st)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*Channel{}
	for _, c := range cat.Channels {
		got[c.ID] = c
	}
	dump := func() string { b, _ := json.Marshal(cat.Channels); return string(b) }

	// Known channel: Free-TV adds a backup stream, iptv-org's data stays.
	if c := got["Somoy.bd"]; c == nil || len(c.Streams) != 2 || c.Streams[0].URL != "https://a.example/somoy.m3u8" || c.Streams[1].LAN {
		t.Fatalf("Somoy: %s", dump())
	}
	// "UK" from iptv-org is the "GB" the settings use.
	if c := got["BBCOne.uk"]; c == nil || c.Country != "GB" || len(c.Streams) != 2 {
		t.Fatalf("BBC One: %s", dump())
	}
	// New channel only Free-TV has.
	if c := got["DeshTV.bd"]; c == nil || c.Country != "BD" || c.Logo != "https://img/desh.png" || c.Name != "Desh TV" || c.Categories[0] != "general" {
		t.Fatalf("Desh TV: %s", dump())
	}
	// World channels go under International, with iptv-org's categories when known.
	if c := got["AlJazeeraEnglish.qa"]; c == nil || c.Country != InternationalCountry || c.Categories[0] != "news" {
		t.Fatalf("Al Jazeera: %s", dump())
	}
	if c := got["FoxWeather.us"]; c == nil || c.Country != InternationalCountry || c.Categories[0] != "weather" {
		t.Fatalf("Fox Weather: %s", dump())
	}
	// A country group without tvg-country takes the id's country (not selected here).
	if got["MTVLebanon.lb"] != nil {
		t.Fatalf("MTV Lebanon is in LB, not International: %s", dump())
	}
	// YouTube links become YouTube sources.
	if c := got["EuronewsEnglish.fr"]; c == nil || !isYouTube(c.Streams[0]) || c.Streams[0].URL != "youtube:@euronews" {
		t.Fatalf("Euronews: %s", dump())
	}
	// Left out: Twitch, other countries, VOD groups, excluded categories.
	for _, id := range []string{"TwitchOnly.al", "ShopChannel.bd"} {
		if got[id] != nil {
			t.Fatalf("%s should be left out: %s", id, dump())
		}
	}
	for _, c := range cat.Channels {
		if strings.Contains(c.Name, "Pluto") || strings.Contains(c.Name, "ABP") {
			t.Fatalf("%s should be left out: %s", c.Name, dump())
		}
	}

	// Turned off: only iptv-org.
	st.FreeTV = false
	cat, err = buildCatalog(context.Background(), srv.Client(), srv.Client(), st)
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.Channels) != 2 {
		t.Fatalf("without Free-TV: %s", dump())
	}
}

func TestOldSettingsGetNewSourcesOnce(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOMEFLIX_LIVETV_DIR", dir)
	old := `{"enabled":true,"countries":["BD","US"],"exclude_categories":[],"custom_playlists":[],"hide_offline":true,"official_youtube":true,"youtube_channels":[]}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewService()
	st := s.Settings()
	if !st.FreeTV || !contains(st.Countries, InternationalCountry) || st.SourcesVersion != currentSourcesVersion {
		t.Fatalf("not migrated: %+v", st)
	}
	// Turning them off sticks, also when an older settings page saves.
	st.FreeTV = false
	st.Countries = []string{"BD"}
	st.SourcesVersion = 0
	if err := s.UpdateSettings(st); err != nil {
		t.Fatal(err)
	}
	s2 := NewService()
	if st := s2.Settings(); st.FreeTV || contains(st.Countries, InternationalCountry) {
		t.Fatalf("migrated twice: %+v", st)
	}

	// A fresh install starts with them on.
	t.Setenv("HOMEFLIX_LIVETV_DIR", t.TempDir())
	if st := NewService().Settings(); !st.FreeTV || !contains(st.Countries, InternationalCountry) {
		t.Fatalf("defaults: %+v", st)
	}
}
