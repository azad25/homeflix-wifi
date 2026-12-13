package external

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// One durable checkpoint per provider in external.sqlite. A page of series
// slugs is saved with its cursor so a restart cannot skip a partial page.
type providerIndex struct {
	SourceID    uint      `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Phase       string    `json:"phase"`
	MoviePage   int       `json:"movie_page"`
	MoviePages  int       `json:"movie_pages"`
	SeriesPage  int       `json:"series_page"`
	SeriesPages int       `json:"series_pages"`
	Shows       int       `json:"shows"`
	TotalShows  int       `json:"total_shows"`
	Movies      int       `json:"movies"`
	Episodes    int       `json:"episodes"`
	Added       int       `json:"added"`
	Skipped     int       `json:"skipped"`
	Failed      int       `json:"failed"`
	Current     string    `json:"current"`
	Problem     string    `json:"problem"`
	Queue       []string  `gorm:"serializer:json" json:"-"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (providerIndex) TableName() string { return "external_provider_scans" }

func (s *service) indexRoute(c *gin.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	src, ok := s.source(c, true)
	if !ok {
		return
	}
	if src.Address != dhakaOrigin {
		bad(c, "unsupported provider")
		return
	}
	switch c.Request.Method {
	case "POST":
		if err := s.startIndex(src, true); err != nil {
			failed(c)
			return
		}
	case "DELETE":
		if err := s.stopIndex(src.ID); err != nil {
			failed(c)
			return
		}
	}
	var j providerIndex
	if s.db.First(&j, "source_id = ?", src.ID).Error != nil {
		failed(c)
		return
	}
	c.JSON(200, j)
}

// Called under s.mu. Only enabled DhakaMovie sources opt into indexing.
// A manual stop survives restarts. A completed scan requires an explicit rescan.
func (s *service) startIndex(src Source, manual bool) error {
	if !src.Enabled || src.Address != dhakaOrigin || s.workers[src.ID] != nil {
		return nil
	}
	j := providerIndex{SourceID: src.ID}
	err := s.db.First(&j, "source_id = ?", src.ID).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if !manual && j.Phase != "" && j.Phase != "Scanning" {
		return nil
	}
	if j.Phase == "Completed" || j.Phase == "Partial" {
		j = providerIndex{SourceID: src.ID}
	}
	j.Phase = "Scanning"
	j.Problem = ""
	j.Current = "Starting discovery"
	if err := s.db.Save(&j).Error; err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	if s.workers == nil {
		s.workers = make(map[uint]context.CancelFunc)
	}
	s.workers[src.ID] = cancel
	go s.indexLoop(ctx, src, j)
	return nil
}
func (s *service) stopIndex(id uint) error {
	if cancel := s.workers[id]; cancel != nil {
		cancel()
		delete(s.workers, id)
	}
	return s.db.Model(&providerIndex{}).Where("source_id=? AND phase=?", id, "Scanning").Updates(map[string]any{"phase": "Stopped", "current": ""}).Error
}

func (j *providerIndex) done() bool {
	return j.MoviePages > 0 && j.MoviePage >= j.MoviePages && j.SeriesPages > 0 && j.SeriesPage >= j.SeriesPages && len(j.Queue) == 0
}

// Interleave movies and shows so both appear early in the overview.
func (s *service) indexStep(ctx context.Context, src Source, j *providerIndex) ([]Entry, error) {
	movie := j.MoviePages == 0 || j.MoviePage < j.MoviePages
	series := j.SeriesPages == 0 || j.SeriesPage < j.SeriesPages || len(j.Queue) > 0
	if movie && (!series || j.MoviePage <= j.Shows/3) {
		n := j.MoviePage + 1
		j.Current = fmt.Sprintf("Movies · page %d", n)
		page, err := s.listing(ctx, src, "movies", n)
		if err != nil {
			return nil, err
		}
		entries := page.movies()
		if len(entries) == 0 {
			return nil, errors.New("no supported movie streams on this page")
		}
		j.MoviePage = n
		j.MoviePages = page.Last
		j.Movies += len(entries)
		j.Skipped += len(page.Data) - len(entries)
		return entries, nil
	}
	if len(j.Queue) == 0 {
		n := j.SeriesPage + 1
		j.Current = fmt.Sprintf("TV series · page %d", n)
		page, err := s.listing(ctx, src, "tv_series", n)
		if err != nil {
			return nil, err
		}
		for _, m := range page.Data {
			if !dhakaSlug.MatchString(m.Slug) {
				j.Skipped++
				continue
			}
			j.Queue = append(j.Queue, m.Slug)
		}
		j.SeriesPage = n
		j.SeriesPages = page.Last
		j.TotalShows = page.Total
		return nil, nil
	}
	slug := j.Queue[0]
	j.Current = "TV series · " + slug
	entries, skipped, err := s.episodes(ctx, src, slug)
	if err != nil {
		return nil, err
	}
	j.Queue = j.Queue[1:]
	j.Shows++
	j.Episodes += len(entries)
	j.Skipped += skipped
	return entries, nil
}

// Data and cursor advance together. Never update or remove an existing title.
func (s *service) checkpoint(j *providerIndex, entries []Entry) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if len(entries) > 0 {
			items := make([]Item, len(entries))
			for i, e := range entries {
				items[i] = Item{SourceID: j.SourceID, Entry: e}
			}
			result := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "source_id"}, {Name: "path"}}, DoNothing: true}).CreateInBatches(items, 40)
			if result.Error != nil {
				return result.Error
			}
			j.Added += int(result.RowsAffected)
		}
		return tx.Save(j).Error
	})
}
func (s *service) indexLoop(ctx context.Context, src Source, j providerIndex) {
	retries, consecutive := 0, 0
	for {
		delay := time.Second * time.Duration(1<<retries)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		entries, err := s.indexStep(ctx, src, &j)
		s.mu.Lock()
		if ctx.Err() != nil {
			s.mu.Unlock()
			return
		}
		if err != nil {
			retries++
			j.Problem = err.Error()
			if retries >= 3 {
				j.Failed++
				// A single missing show must not block the rest of the catalog.
				if len(j.Queue) > 0 && j.Current == "TV series · "+j.Queue[0] && consecutive < 2 {
					j.Queue = j.Queue[1:]
					j.Shows++
					consecutive++
					retries = 0
				} else {
					j.Phase = "Failed"
				}
			}
		} else {
			retries = 0
			consecutive = 0
			j.Problem = ""
		}
		if j.done() {
			j.Phase = "Completed"
			if j.Failed > 0 || j.Skipped > 0 {
				j.Phase = "Partial"
			}
			j.Current = ""
		}
		if err := s.checkpoint(&j, entries); err != nil {
			log.Printf("External index checkpoint failed: %v", err)
			j.Phase = "Failed"
			s.db.Model(&providerIndex{}).Where("source_id=?", src.ID).Updates(map[string]any{"phase": "Failed", "problem": "Could not save index. Check disk space."})
		}
		if j.Phase != "Scanning" {
			s.workers[src.ID]()
			delete(s.workers, src.ID)
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
	}
}

// Periodic refresh is an explicit source choice. Stopping a job pauses it
// until a person resumes it, including across a process restart.
func (s *service) scheduledScans() {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for now := range ticker.C {
		s.mu.Lock()
		var src Source
		if s.db.Where("enabled AND daily AND address=?", dhakaOrigin).First(&src).Error == nil {
			var j providerIndex
			if s.db.First(&j, "source_id=?", src.ID).Error == nil && j.Phase != "Stopped" && j.Phase != "Scanning" && now.Sub(j.UpdatedAt) >= 24*time.Hour {
				if err := s.startIndex(src, true); err != nil {
					log.Printf("ISP scheduled refresh: %v", err)
				}
			}
		}
		s.mu.Unlock()
	}
}
