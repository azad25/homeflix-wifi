package external

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Source struct {
	Offline     bool       `json:"offline"`
	Failures    int        `json:"-"`
	HealthAt    int64      `json:"health_at"`
	Visibility  Visibility `json:"visibility" gorm:"embedded"`
	Preference  string     `json:"preference"`
	LastImport  *time.Time `json:"last_import"`
	LastAdded   int        `json:"last_added"`
	LastSkipped int        `json:"last_skipped"`
	Connected   *time.Time `json:"connected"`
	ID          uint       `json:"id" gorm:"primaryKey"`
	Name        string     `json:"name"`
	Origin      `gorm:"embedded"`
	Enabled     bool `json:"enabled"`
}

func (Source) TableName() string { return "external_sources" }

type Entry struct {
	Captions    []Caption `json:"captions,omitempty" gorm:"serializer:json"`
	Runtime     int       `json:"runtime,omitempty"`
	Rating      float64   `json:"rating,omitempty"`
	Genres      string    `json:"genres,omitempty"`
	Language    string    `json:"language,omitempty"`
	Description string    `json:"description,omitempty"`
	PosterPath  string    `json:"poster_path,omitempty"`
	BannerPath  string    `json:"banner_path,omitempty"`
	Title       string    `json:"title"`
	Path        string    `json:"path" gorm:"uniqueIndex:idx_external_path"`
	Year        int       `json:"year,omitempty"`
	TMDB        int       `json:"tmdb_id,omitempty"`
	Season      *int      `json:"season,omitempty"`
	Episode     *int      `json:"episode,omitempty"`
	Quality     string    `json:"quality,omitempty"`
	// Hints for the background matcher, never stored: the TMDB id of an
	// earlier automatic match, and the seasons this provider carries.
	Known   int   `json:"-" gorm:"-"`
	Seasons []int `json:"-" gorm:"-"`
}
type Item struct {
	AddedAt   int64      `json:"-" gorm:"autoCreateTime"`
	AutoKey   string     `json:"-"`
	AutoAfter int64      `json:"-"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	RangeOK   bool       `json:"range_ok"`
	ID        uint       `json:"id" gorm:"primaryKey"`
	SourceID  uint       `json:"source_id" gorm:"uniqueIndex:idx_external_path"`
	Entry     `gorm:"embedded"`
}

func (Item) TableName() string { return "external_titles" }

type Batch struct {
	Entries  []Entry `json:"entries"`
	Manifest string  `json:"manifest"`
	Approval string  `json:"approval"`
}
type Review struct {
	New         []Entry `json:"new"`
	Skipped     int     `json:"skipped"`
	LocalMovies int     `json:"local_movies"`
	Digest      string  `json:"digest"`
}

func (s *service) read(ctx context.Context, o Origin, b Batch) ([]Entry, error) {
	if b.Manifest == "" {
		return b.Entries, nil
	}
	if len(b.Entries) != 0 || !validPath(b.Manifest) {
		return nil, errors.New("choose one same-server JSON manifest or manual entries")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	res, err := s.get(ctx, o, http.MethodGet, b.Manifest, "")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20+1))
	if err != nil || len(data) > 1<<20 || json.Unmarshal(data, &b.Entries) != nil {
		return nil, errors.New("expected a JSON array up to 1 MiB, not a website or player page")
	}
	return b.Entries, nil
}

// Append only. A missing entry, partial feed or outage can never remove titles.
func (s *service) review(src Source, entries []Entry) (Review, error) {
	r := Review{New: []Entry{}}
	if len(entries) == 0 || len(entries) > 500 {
		return r, errors.New("provide 1 to 500 entries")
	}
	paths := make([]string, 0, len(entries))
	tmdb := []int{}
	for i := range entries {
		e := &entries[i]
		if len(e.Captions) > 12 {
			return r, fmt.Errorf("too many captions for entry %d", i+1)
		}
		for _, track := range e.Captions {
			if !validCaption(track) {
				return r, fmt.Errorf("invalid caption for entry %d", i+1)
			}
		}
		e.Title = strings.TrimSpace(e.Title)
		e.Description = strings.TrimSpace(e.Description)
		for _, asset := range []string{e.PosterPath, e.BannerPath} {
			if asset != "" && (!validPath(asset) || len(asset) > 2048 || asset == "/") {
				return r, fmt.Errorf("invalid artwork path in entry %d", i+1)
			}
		}
		if e.Rating < 0 || e.Rating > 10 || e.Runtime < 0 || e.Runtime > 10080 || len(e.Genres) > 512 || len(e.Language) > 80 || len(e.Description) > 8192 || e.Title == "" || len(e.Title) > 512 || len(e.Quality) > 64 || e.Year < 0 || e.Year > 9999 || e.TMDB < 0 || !validPath(e.Path) || len(e.Path) > 2048 || e.Path == "/" ||
			(e.Season == nil) != (e.Episode == nil) || e.Season != nil && (*e.Season < 0 || *e.Episode < 1) {
			return r, fmt.Errorf("invalid entry %d", i+1)
		}
		paths = append(paths, e.Path)
		if e.Season == nil && e.TMDB > 0 {
			tmdb = append(tmdb, e.TMDB)
		}
	}
	var existing []string
	if err := s.db.Model(&Item{}).Where("source_id = ? AND path IN ?", src.ID, paths).Pluck("path", &existing).Error; err != nil {
		return r, err
	}
	seen := map[string]bool{}
	for _, p := range existing {
		seen[p] = true
	}
	var ids []int
	if len(tmdb) > 0 {
		var err error
		ids, err = s.lookup(tmdb)
		if err != nil {
			return r, err
		}
	}
	local := map[int]bool{}
	for _, id := range ids {
		local[id] = true
	}
	for _, e := range entries {
		if seen[e.Path] {
			r.Skipped++
			continue
		}
		seen[e.Path] = true
		if e.Season == nil && local[e.TMDB] {
			r.LocalMovies++
		}
		r.New = append(r.New, e)
	}
	payload, _ := json.Marshal([]any{src, r})
	r.Digest = fmt.Sprintf("%x", sha256.Sum256(payload))
	return r, nil
}
