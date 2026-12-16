package external

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

// Counts always cover one entire source, independent of the current search or page.
type Overview struct {
	Movies       int `json:"movies"`
	Episodes     int `json:"episodes"`
	Versions     int `json:"versions"`
	Passed       int `json:"passed"`
	Failed       int `json:"failed"`
	Posters      int `json:"posters"`
	Banners      int `json:"banners"`
	Descriptions int `json:"descriptions"`
}

func overview(dbKey string) string {
	return `SELECT count(*) AS versions,
 count(DISTINCT CASE WHEN t.season IS NULL THEN (` + dbKey + `) END) AS movies,
 count(DISTINCT CASE WHEN t.season IS NOT NULL THEN (` + dbKey + `) END) AS episodes,
 count(CASE WHEN t.checked_at IS NOT NULL AND t.range_ok=1 THEN 1 END) AS passed,
 count(CASE WHEN t.checked_at IS NOT NULL AND t.range_ok=0 THEN 1 END) AS failed,
 count(DISTINCT CASE WHEN t.poster_path<>'' OR a.poster<>'' OR m.poster<>'' THEN (` + dbKey + `) END) AS posters,
 count(DISTINCT CASE WHEN t.banner_path<>'' OR a.backdrop<>'' OR m.backdrop<>'' OR m.still<>'' THEN (` + dbKey + `) END) AS banners,
 count(DISTINCT CASE WHEN t.description<>'' OR a.overview<>'' OR m.overview<>'' THEN (` + dbKey + `) END) AS descriptions
 FROM external_titles t LEFT JOIN external_metadata m ON ? <> 'isp_only' AND t.source_id=m.source_id AND m.identity=(` + dbKey + `)
 LEFT JOIN external_metadata a ON t.source_id=a.source_id AND a.identity=t.auto_key AND
 (SELECT preference FROM external_sources WHERE id=t.source_id)<>'isp_only' WHERE t.source_id=?`
}

func (s *service) item(c *gin.Context) (Source, Item, bool) {
	var item Item
	src, ok := s.source(c, true)
	if !ok {
		return src, item, false
	}
	id, err := strconv.ParseUint(c.Param("item"), 10, 64)
	if err != nil || id == 0 || s.db.Where("source_id=? AND id=?", src.ID, id).First(&item).Error != nil {
		c.Status(404)
		return src, item, false
	}
	return src, item, true
}

func (s *service) probe(c *gin.Context) {
	src, item, ok := s.item(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	passed := false
	res, err := s.get(ctx, src.Origin, "GET", item.Path, "bytes=0-1023")
	if err == nil {
		defer res.Body.Close()
		_, video := videoType(res.Header.Get("Content-Type"), item.Path)
		if res.StatusCode == 206 && video && rangeLength("bytes=0-1023", res.Header.Get("Content-Range")) == 1024 {
			n, err := io.CopyN(io.Discard, res.Body, 1024)
			passed = err == nil && n == 1024
		}
	}
	if c.Request.Context().Err() != nil {
		return
	}
	result := s.db.Model(&item).Updates(map[string]any{"checked_at": time.Now().UTC(), "range_ok": passed})
	if result.Error != nil || result.RowsAffected != 1 {
		failed(c)
		return
	}
	c.JSON(200, gin.H{"passed": passed})
}

// artBytes loads a provider's saved artwork through the image cache: same
// origin, bounded, and only JPEG, PNG or WebP.
func (s *service) artBytes(ctx context.Context, src Source, path string) ([]byte, error) {
	key := fmt.Sprintf("%d:%s:%s:%s", src.ID, src.Address, src.IP, path)
	return s.images.load(ctx, key, 30*time.Minute, 48<<20, func() ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		res, err := s.get(ctx, src.Origin, "GET", path, "")
		if err != nil {
			return nil, errors.New("invalid artwork response")
		}
		defer res.Body.Close()
		const limit = 4 << 20
		if res.StatusCode != 200 || res.ContentLength > limit {
			return nil, errors.New("invalid artwork response")
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
		kind := http.DetectContentType(data)
		if err != nil || len(data) > limit || (kind != "image/jpeg" && kind != "image/png" && kind != "image/webp") {
			return nil, errors.New("invalid artwork response")
		}
		return data, nil
	})
}

// Only saved same-origin artwork, with a bounded response and no active formats.
func (s *service) art(c *gin.Context) {
	src, item, ok := s.item(c)
	if !ok {
		return
	}
	path := map[string]string{"poster": item.PosterPath, "banner": item.BannerPath}[c.Param("asset")]
	if path == "" {
		c.Status(404)
		return
	}
	data, err := s.artBytes(c.Request.Context(), src, path)
	if err != nil {
		c.Status(502)
		return
	}
	kind := http.DetectContentType(data)
	etag := fmt.Sprintf(`"%x"`, sha256.Sum256(data))
	c.Header("Cache-Control", "private, no-cache")
	c.Header("ETag", etag)
	if c.GetHeader("If-None-Match") == etag {
		c.Status(304)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(200, kind, data)
}
