package external

import (
	"github.com/gin-gonic/gin"
	"net/url"
	"strings"
	"time"
)

// Chrome may omit Fetch Metadata on plain HTTP LAN hosts. In that case
// accept only a same-host HomeFlix origin, never a missing or opaque origin.
func homeOrigin(c *gin.Context) bool {
	if c.GetHeader("Sec-Fetch-Site") != "" {
		return sameSite(c)
	}
	origin, err := url.Parse(c.GetHeader("Origin"))
	if err != nil || origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" {
		return false
	}
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	host := (&url.URL{Host: c.Request.Host}).Hostname()
	return origin.Scheme == scheme && host != "" && strings.EqualFold(origin.Hostname(), host) &&
		(strings.EqualFold(origin.Host, c.Request.Host) || origin.Port() == "3008")
}

// New ISP titles become notifications: those added in the last arrivalDays
// days, newest first, at most ArrivalLimit of them (one per title).
const (
	arrivalDays  = 21
	arrivalRows  = 120
	ArrivalLimit = 12
)

// Build notifications at read time so unpublished sources disappear without
// writing external IDs into the local library or Redis notification history.
type Arrival struct {
	ID, Title, Poster, Banner, Logo, Trailer, Overview string
	Movie, Series, Episode                             uint
	Added                                              int64
}

func (b tvBridge) arrivals(c *gin.Context, tv bool) []Arrival {
	scope := activeSources + " AND s.home"
	if tv {
		scope += " AND s.tv"
	}
	var rows []Item
	err := b.db.WithContext(c.Request.Context()).Table("external_titles t").
		Joins("JOIN external_sources s ON t.source_id=s.id AND "+scope).
		Where("t.id<=? AND t.added_at>=?", tvMaxItem, time.Now().AddDate(0, 0, -arrivalDays).Unix()).
		Select("t.*").Order("t.id DESC").Limit(arrivalRows).Find(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil
	}
	views, err := b.presentItems(rows)
	if err != nil {
		return nil
	}
	// A notification tile shows the title's poster or its banner, so one
	// proper image (same rule as the screen saver) is enough; an image that
	// fails the rule is left out of the tile. Requiring both used to drop
	// nearly every ISP title, since many have a poster and no banner.
	art, _ := b.artFor(c.Request.Context(), rows, views)
	seen := map[string]bool{}
	var out []Arrival
	for i, v := range views {
		if i >= len(art) || !art[i][0] && !art[i][1] {
			continue
		}
		if !art[i][0] {
			v.Poster = ""
		}
		if !art[i][1] {
			v.Banner = ""
		}
		key := strings.ToLower(strings.TrimSpace(v.Title)) + "/" + decimal(uint(v.Year))
		if v.Season != nil {
			key = "series/" + key
		}
		if seen[key] {
			continue
		}
		a := Arrival{ID: "isp-" + decimal(v.ID), Title: v.Title, Poster: v.Poster, Banner: v.Banner, Logo: v.Logo, Trailer: v.Trailer, Overview: v.Description, Added: rows[i].AddedAt}
		if v.Season != nil {
			sid, err := b.seriesID(rows[i])
			if err != nil {
				continue
			}
			a.Series = sid
			a.Episode = tvID(v.ID)
		} else {
			a.Movie = tvID(v.ID)
		}
		seen[key] = true
		out = append(out, a)
		if len(out) == ArrivalLimit {
			break
		}
	}
	return out
}
