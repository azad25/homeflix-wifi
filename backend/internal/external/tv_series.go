package external

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

func (b tvBridge) seriesID(item Item) (uint, error) {
	var id uint
	err := b.versionQuery(item).Select("min(id)").Scan(&id).Error
	return tvID(id) + 1, err
}

func tvQuality(v Item) int {
	q := strings.ToLower(v.Quality)
	if strings.Contains(q, "4k") {
		q = "2160"
	}
	score := 0
	for _, n := range []int{2160, 1440, 1080, 720, 576, 480} {
		if strings.Contains(q, strconv.Itoa(n)) {
			score = n
			break
		}
	}
	if strings.HasSuffix(strings.ToLower(v.Path), ".mp4") {
		score++
	}
	return score
}

func (b tvBridge) details(c *gin.Context, path string, item Item, src Source) {
	var sid uint
	if item.Season != nil {
		var err error
		sid, err = b.seriesID(item)
		if err != nil {
			failed(c)
			return
		}
	}
	if path == "media/:id" || path == "series/:id" {
		views, err := b.presentItems([]Item{item})
		if err != nil {
			failed(c)
			return
		}
		c.JSON(200, tvMedia(views[0], sid, path == "series/:id"))
		return
	}
	if item.Season == nil {
		c.Status(404)
		return
	}
	season, err := strconv.Atoi(c.Param("season"))
	if path == "series/:id/seasons/:season/episodes" && err != nil {
		c.Status(400)
		return
	}
	all, err := b.versions(item)
	if err != nil {
		failed(c)
		return
	}
	seasons := []gin.H{}
	counts := map[int]int{}
	var episodes []Item
	for _, v := range all {
		if v.Season == nil || v.Episode == nil || v.ID > tvMaxItem {
			continue
		}
		n := *v.Season
		if path == "series/:id/seasons/:season/episodes" && n != season {
			continue
		}
		if path == "media/:id/next-episode" && (n < *item.Season || n == *item.Season && *v.Episode <= *item.Episode) {
			continue
		}
		if k := len(episodes); k > 0 && *episodes[k-1].Season == n && *episodes[k-1].Episode == *v.Episode {
			if tvQuality(v) >= tvQuality(episodes[k-1]) {
				episodes[k-1] = v
			}
			continue
		}
		if path == "media/:id/next-episode" && len(episodes) > 0 {
			break
		}
		if counts[n] == 0 {
			seasons = append(seasons, gin.H{"id": tvID(v.ID), "season_number": n, "name": fmt.Sprintf("Season %d", n)})
		}
		counts[n]++
		seasons[len(seasons)-1]["episode_count"] = counts[n]
		episodes = append(episodes, v)
	}
	if path == "series/:id/seasons" {
		c.JSON(200, seasons)
		return
	}
	views, err := b.presentItems(episodes)
	if err != nil {
		failed(c)
		return
	}
	local := map[[2]int]uint{}
	if src.Visibility.PreferLocal && b.local != nil {
		for _, row := range b.local(item.Entry) {
			local[[2]int{row.Season, row.Episode}] = row.ID
		}
	}
	out := []gin.H{}
	for _, v := range views {
		m := tvMedia(v, sid, false)
		if id := local[[2]int{*v.Season, *v.Episode}]; id > 0 {
			m["id"] = id
			m["uuid"] = "local-" + decimal(id)
			m["file_path"] = "/api/stream/" + decimal(id)
		}
		out = append(out, m)
	}
	if path == "media/:id/next-episode" {
		if len(out) == 0 {
			c.Status(404)
			return
		}
		c.JSON(200, out[0])
		return
	}
	c.JSON(200, out)
}
