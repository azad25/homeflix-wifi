package services

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// TMDB shelves: ready-made rows (trending, popular, top rated, ...) for the
// Home, Movies and TV Shows pages, and on-demand trailer lookup for hover
// previews. Lists are cached for 3 hours, trailers for a day.

// ShelfItem is one title in a TMDB shelf.
type ShelfItem struct {
	ID           int     `json:"id"`
	MediaType    string  `json:"media_type"` // movie | tv
	Title        string  `json:"title"`
	Overview     string  `json:"overview,omitempty"`
	PosterPath   string  `json:"poster_path,omitempty"`
	BackdropPath string  `json:"backdrop_path,omitempty"`
	Date         string  `json:"date,omitempty"` // release / first air date
	Rating       float64 `json:"rating,omitempty"`
	GenreIDs     []int   `json:"genre_ids,omitempty"`
	Language     string  `json:"original_language,omitempty"`
	// Set by the handler when the title is already in the library.
	LocalID int `json:"local_id,omitempty"`
	// Set by the handler when an ISP source has the title: the web page
	// that opens it, and the ID the apps' lists carry for it (0 when only
	// the ISP page can open it).
	ISPHref string `json:"isp_href,omitempty"`
	ISPID   uint   `json:"isp_id,omitempty"`
}

type shelfDef struct {
	Path  string
	Media string // "" = mixed (trending/all)
	Title string
}

// Shelves are the lists the frontend can ask for.
var Shelves = map[string]shelfDef{
	"trending":         {"/trending/all/week", "", "Trending This Week"},
	"trending-movies":  {"/trending/movie/week", "movie", "Trending Movies"},
	"popular-movies":   {"/movie/popular", "movie", "Popular Movies"},
	"top-rated-movies": {"/movie/top_rated", "movie", "Top Rated Movies"},
	"now-playing":      {"/movie/now_playing", "movie", "In Theaters Now"},
	"upcoming":         {"/movie/upcoming", "movie", "Coming to Theaters"},
	"trending-tv":      {"/trending/tv/week", "tv", "Trending Shows"},
	"popular-tv":       {"/tv/popular", "tv", "Popular Shows"},
	"top-rated-tv":     {"/tv/top_rated", "tv", "Top Rated Shows"},
	"airing-today":     {"/tv/airing_today", "tv", "Airing Today"},
	"on-the-air":       {"/tv/on_the_air", "tv", "New Episodes This Week"},
}

type shelfCacheEntry struct {
	at    time.Time
	items []ShelfItem
	key   string
}

var shelfCache sync.Map

func (t *TMDBService) tmdbGet(path string, q url.Values, out interface{}) error {
	if t == nil || t.apiKey == "" {
		return fmt.Errorf("TMDB is not configured")
	}
	if q == nil {
		q = url.Values{}
	}
	req, err := http.NewRequest("GET", t.baseURL+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+t.apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := t.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("TMDB API error: %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// shelfResponse is a TMDB list answer (a list, trending or discover).
type shelfResponse struct {
	Results []struct {
		ID           int     `json:"id"`
		MediaType    string  `json:"media_type"`
		Title        string  `json:"title"`
		Name         string  `json:"name"`
		Overview     string  `json:"overview"`
		PosterPath   string  `json:"poster_path"`
		BackdropPath string  `json:"backdrop_path"`
		ReleaseDate  string  `json:"release_date"`
		FirstAirDate string  `json:"first_air_date"`
		VoteAverage  float64 `json:"vote_average"`
		GenreIDs     []int   `json:"genre_ids"`
		Language     string  `json:"original_language"`
		Adult        bool    `json:"adult"`
	} `json:"results"`
}

// items are the answer's titles, without adult or artless ones. media is
// the list's media type ("" for mixed lists, which say it per title).
func (r shelfResponse) items(media string) []ShelfItem {
	items := make([]ShelfItem, 0, len(r.Results))
	for _, r := range r.Results {
		mt := media
		if mt == "" {
			mt = r.MediaType
		}
		if r.Adult || (mt != "movie" && mt != "tv") || r.BackdropPath == "" {
			continue // people in trending/all, or no artwork to show
		}
		it := ShelfItem{ID: r.ID, MediaType: mt, Title: r.Title, Overview: r.Overview, PosterPath: r.PosterPath,
			BackdropPath: r.BackdropPath, Date: r.ReleaseDate, Rating: r.VoteAverage, GenreIDs: r.GenreIDs,
			Language: r.Language}
		if mt == "tv" {
			it.Title, it.Date = r.Name, r.FirstAirDate
		}
		items = append(items, it)
	}
	return items
}

// TMDBAnimation is TMDB's Animation genre (the same id for films and series).
const TMDBAnimation = 16

// IsAnimation reports a TMDB title that is animation or anime: the Animation
// genre, or a Japanese-language series (TMDB lists most anime as both; some
// anime series carry only Action & Adventure or Sci-Fi & Fantasy).
func (s ShelfItem) IsAnimation() bool {
	for _, g := range s.GenreIDs {
		if g == TMDBAnimation {
			return true
		}
	}
	return s.MediaType == "tv" && s.Language == "ja"
}

// Logo returns the URL of a title's TMDB logo ("" if it has none): English
// or textless first, PNG first, then the most voted. Cached for a day.
func (t *TMDBService) Logo(mediaType string, id int) (string, error) {
	if mediaType != "movie" && mediaType != "tv" || id <= 0 {
		return "", fmt.Errorf("bad title")
	}
	key := fmt.Sprintf("logo:%s:%d", mediaType, id)
	if v, ok := shelfCache.Load(key); ok {
		if e := v.(shelfCacheEntry); time.Since(e.at) < 24*time.Hour {
			return e.key, nil
		}
	}
	var resp struct {
		Logos []struct {
			FilePath string  `json:"file_path"`
			Language string  `json:"iso_639_1"`
			Votes    float64 `json:"vote_average"`
		} `json:"logos"`
	}
	if err := t.tmdbGet(fmt.Sprintf("/%s/%d/images", mediaType, id), url.Values{"include_image_language": {"en,null"}}, &resp); err != nil {
		return "", err
	}
	best, bestScore := "", -1.0
	for _, l := range resp.Logos {
		if l.FilePath == "" || l.Language != "" && l.Language != "en" {
			continue
		}
		score := l.Votes
		if l.Language == "en" {
			score += 20
		}
		if strings.HasSuffix(strings.ToLower(l.FilePath), ".png") {
			score += 10
		}
		if score > bestScore {
			best, bestScore = l.FilePath, score
		}
	}
	logo := ""
	if best != "" {
		logo = "https://image.tmdb.org/t/p/w500" + best
	}
	shelfCache.Store(key, shelfCacheEntry{at: time.Now(), key: logo})
	return logo, nil
}

// NewTMDBServiceAt is a TMDB client for another server (tests use a fake one).
func NewTMDBServiceAt(baseURL, apiKey string, client *http.Client) *TMDBService {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &TMDBService{apiKey: apiKey, baseURL: baseURL, httpClient: client}
}

// ResetShelfCache forgets every cached TMDB list (for tests).
func ResetShelfCache() {
	shelfCache.Range(func(k, _ interface{}) bool { shelfCache.Delete(k); return true })
}

// Discover runs a TMDB discover query (media "movie" or "tv") and returns
// its titles the way Shelf does, cached for 3 hours like the shelves.
func (t *TMDBService) Discover(media string, q url.Values) ([]ShelfItem, error) {
	if media != "movie" && media != "tv" {
		return nil, fmt.Errorf("bad media type")
	}
	key := "discover:" + media + ":" + q.Encode()
	if v, ok := shelfCache.Load(key); ok {
		if e := v.(shelfCacheEntry); time.Since(e.at) < 3*time.Hour {
			return e.items, nil
		}
	}
	var resp shelfResponse
	if err := t.tmdbGet("/discover/"+media, q, &resp); err != nil {
		return nil, err
	}
	items := resp.items(media)
	shelfCache.Store(key, shelfCacheEntry{at: time.Now(), items: items})
	return items, nil
}

// Shelf returns a named list (see Shelves), without adult or artless titles.
func (t *TMDBService) Shelf(name string, page int) ([]ShelfItem, string, error) {
	def, ok := Shelves[name]
	if !ok {
		return nil, "", fmt.Errorf("unknown shelf %q", name)
	}
	if page < 1 {
		page = 1
	}
	key := name + ":" + strconv.Itoa(page)
	if v, ok := shelfCache.Load(key); ok {
		if e := v.(shelfCacheEntry); time.Since(e.at) < 3*time.Hour {
			return e.items, def.Title, nil
		}
	}
	var resp shelfResponse
	if err := t.tmdbGet(def.Path, url.Values{"page": {strconv.Itoa(page)}}, &resp); err != nil {
		return nil, def.Title, err
	}
	items := resp.items(def.Media)
	shelfCache.Store(key, shelfCacheEntry{at: time.Now(), items: items})
	return items, def.Title, nil
}

// Trailer returns the YouTube key of a title's best trailer ("" if none):
// an official trailer, else any trailer, else a teaser.
func (t *TMDBService) Trailer(mediaType string, id int) (string, error) {
	if mediaType != "movie" && mediaType != "tv" {
		return "", fmt.Errorf("bad media type")
	}
	key := fmt.Sprintf("trailer:%s:%d", mediaType, id)
	if v, ok := shelfCache.Load(key); ok {
		if e := v.(shelfCacheEntry); time.Since(e.at) < 24*time.Hour {
			return e.key, nil
		}
	}
	var resp struct {
		Results []struct {
			Key      string `json:"key"`
			Site     string `json:"site"`
			Type     string `json:"type"`
			Official bool   `json:"official"`
		} `json:"results"`
	}
	if err := t.tmdbGet(fmt.Sprintf("/%s/%d/videos", mediaType, id), nil, &resp); err != nil {
		return "", err
	}
	best, bestScore := "", 0
	for _, v := range resp.Results {
		if v.Site != "YouTube" || v.Key == "" {
			continue
		}
		score := 0
		switch v.Type {
		case "Trailer":
			score = 3
		case "Teaser":
			score = 1
		}
		if score > 0 && v.Official {
			score++
		}
		if score > bestScore {
			best, bestScore = v.Key, score
		}
	}
	shelfCache.Store(key, shelfCacheEntry{at: time.Now(), key: best})
	return best, nil
}

// Get calls a TMDB v3 endpoint and decodes the JSON response into out.
func (t *TMDBService) Get(path string, q url.Values, out interface{}) error {
	return t.tmdbGet(path, q, out)
}
