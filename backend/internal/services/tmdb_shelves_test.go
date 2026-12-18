package services

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestShelfAndTrailer(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch r.URL.Path {
		case "/trending/all/week":
			fmt.Fprint(w, `{"results":[
				{"id":1,"media_type":"movie","title":"Heat","backdrop_path":"/h.jpg","release_date":"1995-12-15","vote_average":8.3},
				{"id":2,"media_type":"tv","name":"Severance","backdrop_path":"/s.jpg","first_air_date":"2022-02-18"},
				{"id":3,"media_type":"person","name":"Someone"},
				{"id":4,"media_type":"movie","title":"No Art"}]}`)
		case "/movie/1/videos":
			fmt.Fprint(w, `{"results":[
				{"key":"teaser1","site":"YouTube","type":"Teaser","official":true},
				{"key":"fan","site":"YouTube","type":"Trailer","official":false},
				{"key":"official","site":"YouTube","type":"Trailer","official":true},
				{"key":"vimeo","site":"Vimeo","type":"Trailer","official":true}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	shelfCache.Range(func(k, _ interface{}) bool { shelfCache.Delete(k); return true })
	tm := &TMDBService{apiKey: "k", baseURL: srv.URL, httpClient: srv.Client()}

	items, title, err := tm.Shelf("trending", 1)
	if err != nil || title != "Trending This Week" || len(items) != 2 || items[1].Title != "Severance" || items[1].MediaType != "tv" || items[1].Date != "2022-02-18" {
		t.Fatalf("shelf %v %q %+v", err, title, items)
	}
	tm.Shelf("trending", 1)
	if calls != 1 {
		t.Fatalf("shelf not cached (%d calls)", calls)
	}
	if key, err := tm.Trailer("movie", 1); err != nil || key != "official" {
		t.Fatalf("trailer %q %v", key, err)
	}
	if _, _, err := tm.Shelf("nope", 1); err == nil {
		t.Fatal("unknown shelf accepted")
	}
}

func TestDiscover(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/discover/tv" {
			http.NotFound(w, r)
			return
		}
		query = r.URL.RawQuery
		fmt.Fprint(w, `{"results":[
			{"id":7,"name":"New Show","backdrop_path":"/n.jpg","poster_path":"/p.jpg","first_air_date":"2026-12-01","genre_ids":[18]},
			{"id":8,"name":"No Art","first_air_date":"2026-12-02"}]}`)
	}))
	defer srv.Close()
	shelfCache.Range(func(k, _ interface{}) bool { shelfCache.Delete(k); return true })
	tm := &TMDBService{apiKey: "k", baseURL: srv.URL, httpClient: srv.Client()}
	items, err := tm.Discover("tv", map[string][]string{"with_genres": {"18|35"}})
	if err != nil || len(items) != 1 || items[0].Title != "New Show" || items[0].MediaType != "tv" || items[0].Date != "2026-12-01" {
		t.Fatalf("discover %v %+v", err, items)
	}
	if query != "with_genres=18%7C35" {
		t.Fatalf("query %q", query)
	}
	if _, err := tm.Discover("person", nil); err == nil {
		t.Fatal("bad media type accepted")
	}
}
