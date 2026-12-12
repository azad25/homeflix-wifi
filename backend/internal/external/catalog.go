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
	ID      uint   `json:"id" gorm:"primaryKey"`
	Name    string `json:"name"`
	Origin  `gorm:"embedded"`
	Enabled bool `json:"enabled"`
}

func (Source) TableName() string { return "external_sources" }

type Entry struct {
	Title   string `json:"title"`
	Path    string `json:"path" gorm:"uniqueIndex:idx_external_path"`
	Year    int    `json:"year,omitempty"`
	TMDB    int    `json:"tmdb_id,omitempty"`
	Season  *int   `json:"season,omitempty"`
	Episode *int   `json:"episode,omitempty"`
	Quality string `json:"quality,omitempty"`
}
type Item struct {
	ID       uint `json:"id" gorm:"primaryKey"`
	SourceID uint `json:"source_id" gorm:"uniqueIndex:idx_external_path"`
	Entry    `gorm:"embedded"`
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
		e.Title = strings.TrimSpace(e.Title)
		if e.Title == "" || len(e.Title) > 512 || len(e.Quality) > 64 || e.Year < 0 || e.Year > 9999 || e.TMDB < 0 || !validPath(e.Path) || len(e.Path) > 2048 || e.Path == "/" ||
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
