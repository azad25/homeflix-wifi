package external

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// bridged reports whether virtual IDs are safe to hand out: a local media or
// series row at or above TVBase disables them, as it does for Android TV.
func (s *service) bridged() bool {
	if s.catalog == nil {
		return false
	}
	if s.catalog.Occupied == nil {
		return true
	}
	used, err := s.catalog.Occupied()
	return err == nil && !used
}

// link sets Href on presented titles so the web app opens ISP titles in the
// regular HomeFlix movie and series pages. Movies open their best version
// (highest resolution, MP4 on a tie, as the TV feed picks), or the local copy
// when the source prefers local copies. Episodes open their series.
func (s *service) link(items []Item, views []viewerItem) {
	ok := s.bridged()
	var prefer []Item
	at := map[uint]int{}
	for i := range views {
		v := &views[i]
		v.Href = fmt.Sprintf("/isp/%d/%d", v.SourceID, v.ID)
		if !ok || i >= len(items) || items[i].ID != v.ID || v.ID > tvMaxItem {
			continue
		}
		item := items[i]
		if item.Season != nil {
			var anchor uint
			if s.versionQuery(item).Select("min(id)").Scan(&anchor).Error == nil && anchor > 0 && anchor <= tvMaxItem {
				v.Href = "/tv-series/" + decimal(tvID(anchor)+1)
			}
			continue
		}
		best := item
		if versions, err := s.versions(item); err == nil {
			for _, other := range versions {
				if other.ID <= tvMaxItem && (tvQuality(other) > tvQuality(best) || tvQuality(other) == tvQuality(best) && other.ID > best.ID) {
					best = other
				}
			}
		}
		v.Href = "/movie/" + decimal(tvID(best.ID))
		var src Source
		if s.catalog.Movies != nil && s.db.Select("prefer_local").First(&src, item.SourceID).Error == nil && src.Visibility.PreferLocal {
			if item.TMDB == 0 {
				item.TMDB = v.TMDB
			}
			at[item.ID] = i
			prefer = append(prefer, item)
		}
	}
	if len(prefer) == 0 {
		return
	}
	for id, local := range s.catalog.Movies(prefer) {
		if i, found := at[id]; found && local != 0 {
			views[i].Href = "/movie/" + decimal(local)
		}
	}
}

// LogoLookup returns the TMDB file path of a title's logo, or "" when TMDB
// lists none.
type LogoLookup func(tmdb int, series bool) (string, error)

const noLogo = "-"

func logoTarget(m Metadata) (int, bool) {
	parts := strings.Split(m.Identity, ":")
	series := len(parts) == 3 && parts[0] == "auto" && parts[1] == "series"
	id := m.MatchID
	if id <= 0 && len(parts) > 0 {
		id, _ = strconv.Atoi(parts[len(parts)-1])
	}
	return id, series
}

// logoOne fills one missing title logo. It only uses titles that already have
// a TMDB match (automatic series and movie matches and loaded movie details),
// only for sources with automatic matching switched on, newest releases first.
// A failed request marks the title as checked so one broken ID never blocks
// the queue; a later re-match clears the mark.
func (s *service) logoOne(lookup LogoLookup) time.Duration {
	var m Metadata
	q := s.db.Table("external_metadata d").Select("d.*").
		Joins("JOIN external_sources s ON s.id=d.source_id").
		Where("s.enabled AND s.enrich AND s.preference!='isp_only' AND coalesce(d.logo,'')='' AND (d.identity LIKE 'auto:%' OR d.identity LIKE 'movie:%')").
		Order("coalesce(d.logo,''), d.date DESC").Limit(1).Find(&m)
	if q.Error != nil || m.Identity == "" {
		return 10 * time.Minute
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return 5 * time.Second
	}
	delay := 2 * time.Second
	value := noLogo
	if id, series := logoTarget(m); id > 0 {
		path, err := lookup(id, series)
		if err != nil {
			delay = 5 * time.Minute
		} else if artwork(path) != "" {
			value = path
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db.Model(&Metadata{}).Where("source_id=? AND identity=?", m.SourceID, m.Identity).Update("logo", value).Error != nil {
		return time.Minute
	}
	return delay
}

func (s *service) runLogos(lookup LogoLookup) {
	for {
		time.Sleep(s.logoOne(lookup))
	}
}
