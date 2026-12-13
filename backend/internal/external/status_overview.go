package external

import (
	"time"

	"github.com/gin-gonic/gin"
)

// libraryCounts summarises one source's catalog by title, as the apps group it.
type libraryCounts struct {
	SourceID uint  `json:"-"`
	Movies   int64 `json:"movies"`
	Series   int64 `json:"series"`
	Episodes int64 `json:"episodes"`
	Versions int64 `json:"versions"`
	// Titles with a TMDB match, titles still queued, and titles TMDB had no
	// single clear match for (rechecked every 30 days).
	Matched int64 `json:"matched"`
	Waiting int64 `json:"waiting"`
	NoMatch int64 `json:"no_match"`
	// Titles kept out of the apps until they have a poster and a banner.
	Hidden   int64 `json:"hidden"`
	Trailers int64 `json:"trailers"`
	Logos    int64 `json:"logos"`
}

type sourceOverview struct {
	ID         uint           `json:"id"`
	Name       string         `json:"name"`
	Enabled    bool           `json:"enabled"`
	Published  bool           `json:"published"`
	Offline    bool           `json:"offline"`
	HealthAt   int64          `json:"health_at"`
	Daily      bool           `json:"daily"`
	Enrich     bool           `json:"enrich"`
	Preference string         `json:"preference"`
	LastImport *time.Time     `json:"last_import"`
	Scan       *providerIndex `json:"scan"`
	Library    libraryCounts  `json:"library"`
}

// overview reports every ISP source for the Scanner settings tab: the
// provider scan, catalog size, TMDB matching progress and hidden titles.
func (s *service) overview(c *gin.Context, configured bool) {
	var sources []Source
	if s.db.WithContext(c.Request.Context()).Order("id").Find(&sources).Error != nil {
		failed(c)
		return
	}
	now := time.Now().Unix()
	var counts []libraryCounts
	q := s.db.WithContext(c.Request.Context()).Raw(`SELECT source_id,
 sum(CASE WHEN series=0 THEN 1 ELSE 0 END) AS movies, sum(series) AS series, sum(episodes) AS episodes, sum(versions) AS versions,
 sum(matched) AS matched,
 sum(CASE WHEN matched=0 AND pending=1 THEN 1 ELSE 0 END) AS waiting,
 sum(CASE WHEN matched=0 AND pending=0 THEN 1 ELSE 0 END) AS no_match,
 sum(1-ready) AS hidden, sum(trailer) AS trailers, sum(logo) AS logos
FROM (SELECT t.source_id,
  max(t.season IS NOT NULL) AS series, sum(t.season IS NOT NULL) AS episodes, count(*) AS versions,
  max(coalesce(t.auto_key,'')!='') AS matched,
  max(coalesce(t.auto_after,0)<=?) AS pending,
  max(`+artReady+`) AS ready,
  max(coalesce(d.trailer,'')!='') AS trailer,
  max(coalesce(d.logo,'') NOT IN ('','-')) AS logo
 FROM external_titles t JOIN external_sources s ON s.id=t.source_id `+autoJoin+`
 GROUP BY t.source_id, t.season IS NULL, `+titleGroup+`)
GROUP BY source_id`, now).Scan(&counts)
	if q.Error != nil {
		failed(c)
		return
	}
	bySource := map[uint]libraryCounts{}
	for _, n := range counts {
		bySource[n.SourceID] = n
	}
	var scans []providerIndex
	if s.db.WithContext(c.Request.Context()).Find(&scans).Error != nil {
		failed(c)
		return
	}
	scanOf := map[uint]*providerIndex{}
	for i := range scans {
		scanOf[scans[i].SourceID] = &scans[i]
	}
	out := make([]sourceOverview, 0, len(sources))
	for _, src := range sources {
		out = append(out, sourceOverview{ID: src.ID, Name: src.Name, Enabled: src.Enabled, Published: src.Visibility.Published, Offline: src.Offline, HealthAt: src.HealthAt, Daily: src.Visibility.Daily, Enrich: src.Visibility.Enrich, Preference: src.Preference, LastImport: src.LastImport, Scan: scanOf[src.ID], Library: bySource[src.ID]})
	}
	c.JSON(200, gin.H{"configured": configured, "sources": out})
}
