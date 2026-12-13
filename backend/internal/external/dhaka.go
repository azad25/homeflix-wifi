package external

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const dhakaOrigin = "https://dhakamovie.com"

var dhakaFeed = regexp.MustCompile(`^/api/advanced-search\?query=&type=(movies|tv_series)&page=[1-9][0-9]{0,3}&per_page=28&order_by=Updated$`)
var dhakaSlug = regexp.MustCompile(`^[\pL\pM\pN_-]{1,250}$`)
var serverPath = regexp.MustCompile(`^/server[0-9]+/(Movies|Tv_Shows)/`)

func feedPath(kind string, n int) string {
	return fmt.Sprintf("/api/advanced-search?query=&type=%s&page=%d&per_page=28&order_by=Updated", kind, n)
}

// Accept only same-provider assets. Keep encoded and plain episode filenames
// equivalent so a manual URL and the feed cannot create duplicate versions.
func providerPath(raw string, video bool) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, dhakaOrigin+"/") {
		raw = raw[len(dhakaOrigin):]
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	if !validPath(raw) || len(raw) > 2048 {
		return ""
	}
	decoded, err := url.PathUnescape(raw)
	if err != nil || strings.ContainsAny(decoded, "%?#") || !validPath(decoded) {
		return ""
	}
	if video {
		if !serverPath.MatchString(decoded) || !isVideoPath(decoded) {
			return ""
		}
	} else if !strings.HasPrefix(decoded, "/uploads/") {
		return ""
	}
	p := (&url.URL{Path: decoded}).EscapedPath()
	if len(p) > 2048 {
		return ""
	}
	return strings.NewReplacer("%28", "(", "%29", ")").Replace(p)
}

type providerPage struct {
	Data []struct {
		Title, Slug, Quality, Image string
		Year, Rating                any
		Stream                      string `json:"stream_url"`
	} `json:"data"`
	Current int `json:"current_page"`
	Last    int `json:"last_page"`
	Total   int `json:"total"`
}
type providerShow struct {
	Title, Language, Overview, Genres string
	Year, Rating                      any
	TMDB                              any    `json:"tmdb_key"`
	Poster                            string `json:"poster_url"`
	Property                          struct {
		Banner string `json:"backdrop_path"`
	}
	Seasons []struct {
		Number   int `json:"season_number"`
		Episodes []struct {
			Number   int    `json:"episode_number"`
			File     string `json:"file_url"`
			Overview string
			Property struct {
				FilePath string `json:"file_path"`
				Runtime  any
				Quality  string `json:"video_quality"`
			}
		}
	}
}

func number(v any, max int) int {
	n, err := strconv.Atoi(fmt.Sprint(v))
	if err != nil || n < 0 || n > max {
		return 0
	}
	return n
}
func rating(v any) float64 {
	f, err := strconv.ParseFloat(fmt.Sprint(v), 64)
	if err == nil && f >= 0 && f <= 10 {
		return f
	}
	return 0
}
func (s *service) providerJSON(ctx context.Context, src Source, p string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	res, err := s.get(ctx, src.Origin, "GET", p, "")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	const limit = 8 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, out) != nil {
		return errors.New("DhakaMovie returned invalid or oversized JSON")
	}
	return nil
}
func (s *service) listing(ctx context.Context, src Source, kind string, n int) (providerPage, error) {
	var doc struct {
		Success bool
		Results map[string]json.RawMessage
	}
	var page providerPage
	if err := s.providerJSON(ctx, src, feedPath(kind, n), &doc); err != nil {
		return page, err
	}
	key := "movies"
	if kind == "tv_series" {
		key = "series"
	}
	if !doc.Success || json.Unmarshal(doc.Results[key], &page) != nil || page.Current != n || page.Last < n || page.Last > 9999 || len(page.Data) == 0 || len(page.Data) > 28 {
		return page, errors.New("unexpected DhakaMovie catalog page")
	}
	return page, nil
}
func (p providerPage) movies() []Entry {
	var entries []Entry
	for _, m := range p.Data {
		path := providerPath(m.Stream, true)
		title := clean(m.Title, 512)
		if path == "" || title == "" {
			continue
		}
		entries = append(entries, Entry{Title: title, Path: path, Year: number(m.Year, 9999), Rating: rating(m.Rating), PosterPath: providerPath(m.Image, false), Quality: clean(m.Quality, 64)})
	}
	return entries
}
func (s *service) episodes(ctx context.Context, src Source, slug string) ([]Entry, int, error) {
	if !dhakaSlug.MatchString(slug) {
		return nil, 0, errors.New("unsupported series slug")
	}
	var show providerShow
	if err := s.providerJSON(ctx, src, "/api/tv-series/"+url.PathEscape(slug), &show); err != nil {
		return nil, 0, err
	}
	title := clean(show.Title, 512)
	if title == "" || show.Seasons == nil {
		return nil, 0, errors.New("unexpected series details")
	}
	var entries []Entry
	skipped := 0
	for _, season := range show.Seasons {
		for _, ep := range season.Episodes {
			path := providerPath(ep.File, true)
			if path == "" {
				path = providerPath(ep.Property.FilePath, true)
			}
			if path == "" || season.Number < 0 || ep.Number < 1 {
				skipped++
				continue
			}
			desc := clean(ep.Overview, 8192)
			if desc == "" {
				desc = clean(show.Overview, 8192)
			}
			quality := clean(ep.Property.Quality, 64)
			if quality == "" {
				quality = resolution.FindString(path)
			}
			entries = append(entries, Entry{Title: title, Season: &season.Number, Episode: &ep.Number, Year: number(show.Year, 9999), Rating: rating(show.Rating), Path: path, Quality: quality, TMDB: number(show.TMDB, 2147483647), Description: desc, Language: clean(show.Language, 80), Genres: clean(show.Genres, 512), PosterPath: providerPath(show.Poster, false), BannerPath: providerPath(show.Property.Banner, false), Runtime: number(ep.Property.Runtime, 10080)})
		}
	}
	return entries, skipped, nil
}

// Manual discovery uses the same provider API for the common shortcuts.
// Direct video checks and non-provider pages continue through the generic path.
func (s *service) providerPreview(ctx context.Context, src Source, p string) (discovery, bool, error) {
	d := discovery{Page: p, Title: "DhakaMovie", Entries: []Entry{}, Pages: []string{}}
	if src.Address != dhakaOrigin {
		return d, false, nil
	}
	base, q, _ := strings.Cut(p, "?")
	if strings.HasPrefix(base, "/tv-series/") {
		slug := strings.TrimPrefix(base, "/tv-series/")
		if !dhakaSlug.MatchString(slug) {
			return d, false, nil
		}
		entries, _, err := s.episodes(ctx, src, slug)
		if len(entries) > 100 {
			entries = entries[:100]
			d.Limited = true
		}
		d.Entries = append(d.Entries, entries...)
		return d, true, err
	}
	if base != "/" && base != "/movies" && base != "/tv-series" {
		return d, false, nil
	}
	kind := "movies"
	if base == "/tv-series" {
		kind = "tv_series"
	}
	n := 1
	if q != "" {
		values, _ := url.ParseQuery(q)
		n = number(values.Get("page"), 9999)
		if n < 1 {
			return d, false, nil
		}
	}
	page, err := s.listing(ctx, src, kind, n)
	if err != nil {
		return d, true, err
	}
	if kind == "movies" {
		d.Entries = append(d.Entries, page.movies()...)
		if base == "/" {
			d.Pages = append(d.Pages, "/tv-series")
		}
		base = "/movies"
	} else {
		for _, m := range page.Data {
			if dhakaSlug.MatchString(m.Slug) {
				d.Pages = append(d.Pages, "/tv-series/"+m.Slug)
			}
		}
	}
	if page.Last > n {
		d.Pages = append(d.Pages, fmt.Sprintf("%s?page=%d", base, n+1))
	}
	return d, true, nil
}
