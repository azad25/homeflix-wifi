package external

import (
	"context"
	"io"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

type Caption struct {
	Path     string `json:"path"`
	Language string `json:"language"`
}

var languageTag = regexp.MustCompile(`^[a-zA-Z]{2,3}(-[a-zA-Z0-9]{2,8})*$`)

func validCaption(track Caption) bool {
	ext := strings.ToLower(path.Ext(track.Path))
	return validPath(track.Path) && len(track.Path) <= 2048 && (ext == ".vtt" || ext == ".srt") && len(track.Language) <= 35 && languageTag.MatchString(track.Language)
}

var timeLine = regexp.MustCompile(`^((?:[0-9]{2,}:)?[0-5][0-9]:[0-5][0-9])[.,]([0-9]{3})[ \t]+-->[ \t]+((?:[0-9]{2,}:)?[0-5][0-9]:[0-5][0-9])[.,]([0-9]{3})(?:[ \t].*)?$`)

// Keep timed cue text only. Do not relay provider headers, scripts, or styles.
func webVTT(data []byte) string {
	if !utf8.Valid(data) {
		return ""
	}
	text := strings.ReplaceAll(strings.TrimPrefix(string(data), "\ufeff"), "\r\n", "\n")
	var out strings.Builder
	out.WriteString("WEBVTT\n\n")
	escape := strings.NewReplacer("<", "&lt;", ">", "&gt;")
	active := false
	count := 0
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			if active {
				out.WriteByte('\n')
			}
			active = false
			continue
		}
		if m := timeLine.FindStringSubmatch(line); m != nil {
			if active {
				out.WriteByte('\n')
			}
			out.WriteString(m[1] + "." + m[2] + " --> " + m[3] + "." + m[4] + "\n")
			active = true
			continue
		}
		if active {
			out.WriteString(escape.Replace(line) + "\n")
			count++
		}
	}
	if count == 0 {
		return ""
	}
	return out.String()
}

func (s *service) subtitles(c *gin.Context) {
	src, item, ok := s.item(c)
	if !ok {
		return
	}
	if lang := c.Query("exact"); lang != "" {
		// Same lookup as the TV and the regular player: exact file hash first,
		// then the title's TMDB id (and season/episode). Hash only when
		// OpenSubtitles search is not available.
		if s.hasRemote() {
			if c.Request.Method != http.MethodGet || c.GetHeader("Sec-Fetch-Site") == "cross-site" {
				c.Status(403)
				return
			}
			s.serveAuto(c, src, item, lang)
			return
		}
		s.serveExact(c, src, item, lang)
		return
	}
	idx, err := strconv.Atoi(c.DefaultQuery("track", "0"))
	if err != nil || idx < 0 || idx >= len(item.Captions) || !validCaption(item.Captions[idx]) {
		c.Status(404)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	res, err := s.get(ctx, src.Origin, http.MethodGet, item.Captions[idx].Path, "")
	if err != nil {
		c.Status(502)
		return
	}
	defer res.Body.Close()
	const max = 2 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil || len(data) > max {
		c.Status(502)
		return
	}
	vtt := webVTT(data)
	if vtt == "" {
		c.Status(422)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(200, "text/vtt; charset=utf-8", []byte(vtt))
}
