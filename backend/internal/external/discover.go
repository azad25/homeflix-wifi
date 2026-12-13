package external

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/gin-gonic/gin"
)

// Page requests may use numeric navigation parameters. Saved media paths
// still reject all queries, including cookies, signed URLs and credentials.
func validPage(p string) bool {
	base, query, hasQuery := strings.Cut(p, "?")
	if len(p) > 2048 || !validPath(base) {
		return false
	}
	if !hasQuery {
		return true
	}
	vals, err := url.ParseQuery(query)
	if err != nil || len(vals) == 0 || strings.ContainsAny(query, "%+;") || len(vals) != strings.Count(query, "&")+1 {
		return false
	}
	for k, v := range vals {
		if (k != "page" && k != "season" && k != "episode") || len(v) != 1 || len(v[0]) > 6 {
			return false
		}
		if _, err := strconv.ParseUint(v[0], 10, 32); err != nil {
			return false
		}
	}
	return true
}

type discovery struct {
	Page    string   `json:"page"`
	Title   string   `json:"title"`
	Entries []Entry  `json:"entries"`
	Pages   []string `json:"pages"`
	Limited bool     `json:"limited"`
}

func (s *service) discover(c *gin.Context) {
	src, ok := s.source(c, true)
	if !ok {
		return
	}
	var req struct {
		Page string `json:"page"`
	}
	if c.ShouldBindJSON(&req) != nil {
		bad(c, "enter a catalog or player page")
		return
	}
	p := strings.TrimSpace(req.Page)
	if strings.HasPrefix(p, src.Address+"/") {
		p = strings.TrimPrefix(p, src.Address)
	}
	if !validPage(p) {
		bad(c, "use a path on this server with only numeric page, season or episode parameters")
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		c.Status(429)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()
	if preview, handled, err := s.providerPreview(ctx, src, p); handled {
		if err != nil {
			c.JSON(502, gin.H{"error": err.Error()})
			return
		}
		c.JSON(200, preview)
		return
	}
	method := http.MethodGet
	if isVideoPath(strings.SplitN(p, "?", 2)[0]) {
		if !validPath(p) {
			bad(c, "direct video links must not contain query parameters")
			return
		}
		method = http.MethodHead
	}
	res, err := s.get(ctx, src.Origin, method, p, "")
	if err != nil {
		c.JSON(502, gin.H{"error": err.Error()})
		return
	}
	defer res.Body.Close()
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if method == http.MethodHead {
		e := fileEntry(p)
		if !strings.HasPrefix(kind, "video/") || e.Title == "" {
			bad(c, "this address did not confirm a video file")
			return
		}
		c.JSON(200, discovery{Page: p, Title: e.Title, Entries: []Entry{e}, Pages: []string{}})
		return
	}
	if kind != "text/html" && kind != "application/xhtml+xml" {
		bad(c, "expected an HTML page. Use the manifest field for JSON or add a video directly.")
		return
	}
	const maxPage = 2 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, maxPage+1))
	if err != nil || len(data) > maxPage {
		bad(c, "could not read this page within the 2 MiB limit")
		return
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(data))
	if err != nil {
		bad(c, "unreadable page")
		return
	}
	base, _ := url.Parse(src.Address + p)
	c.JSON(200, scanHTML(doc, base))
}

var episodeCode = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s([0-9]{1,4})[ ._-]*e([0-9]{1,4})(?:[^0-9]|$)`)
var resolution = regexp.MustCompile(`(?i)(?:2160p|1080p|720p|480p|4k)`)

func isVideoPath(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".mp4", ".webm", ".mkv", ".m4v", ".mov":
		return true
	}
	return false
}

func fileEntry(p string) Entry {
	file, _ := url.PathUnescape(path.Base(p))
	title := strings.TrimSuffix(file, path.Ext(file))
	e := Entry{Path: p, Quality: strings.ToUpper(resolution.FindString(file))}
	if match := episodeCode.FindStringSubmatch(file); match != nil {
		season, _ := strconv.Atoi(match[1])
		episode, _ := strconv.Atoi(match[2])
		if episode > 0 {
			e.Season = &season
			e.Episode = &episode
			if pos := strings.Index(file, match[0]); pos > 0 {
				title = file[:pos]
			}
		}
	}
	e.Title = clean(strings.NewReplacer(".", " ", "_", " ").Replace(title), 512)
	return e
}

func clean(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > max {
		return ""
	}
	return s
}

func scanHTML(doc *goquery.Document, base *url.URL) discovery {
	result := discovery{Page: base.RequestURI(), Entries: []Entry{}, Pages: []string{}}
	// Treat the page as data. Do not execute scripts, resolve other hosts, follow
	// redirects, or fetch linked pages, artwork or media during discovery.
	local := func(raw string, nav bool) string {
		raw = strings.TrimSpace(raw)
		if raw == "" || len(raw) > 2048 || strings.ContainsAny(raw, "#\\") {
			return ""
		}
		u, err := base.Parse(raw)
		if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, base.Host) || u.User != nil {
			return ""
		}
		p := u.RequestURI()
		if !validPage(p) || !nav && !validPath(p) {
			return ""
		}
		return p
	}
	meta := func(name string) string {
		return doc.Find("meta[property='"+name+"'],meta[name='"+name+"']").First().AttrOr("content", "")
	}
	result.Title = clean(meta("og:title"), 512)
	if result.Title == "" {
		result.Title = clean(doc.Find("h1").First().Text(), 512)
	}
	if result.Title == "" {
		result.Title = clean(doc.Find("title").First().Text(), 512)
	}
	overview := clean(meta("og:description"), 8192)
	if overview == "" {
		overview = clean(meta("description"), 8192)
	}
	art := local(meta("og:image"), false)
	seen := map[string]bool{result.Page: true}
	add := func(raw, title, poster, description string, player bool) {
		p := local(raw, false)
		if p == "" || seen[p] {
			return
		}
		if !isVideoPath(p) {
			return
		}
		if len(result.Entries) >= 100 {
			result.Limited = true
			return
		}
		seen[p] = true
		e := fileEntry(p)
		if player || title != "" && !strings.EqualFold(strings.TrimSpace(title), "download") {
			e.Title = clean(title, 512)
		}
		e.PosterPath = local(poster, false)
		e.Description = clean(description, 8192)
		if player {
			if e.Title == "" {
				e.Title = result.Title
			}
			if e.Description == "" {
				e.Description = overview
			}
			if e.PosterPath == "" {
				e.PosterPath = art
			}
		}
		if e.Title == "" {
			e.Title = fileEntry(p).Title
		}
		if e.Title == "" {
			return
		}
		if player && e.Episode == nil {

			season, a := strconv.Atoi(base.Query().Get("season"))
			episode, b := strconv.Atoi(base.Query().Get("episode"))
			if a == nil && b == nil && episode > 0 {
				e.Season = &season
				e.Episode = &episode
			}
		}
		result.Entries = append(result.Entries, e)
	}
	doc.Find("video").Each(func(_ int, v *goquery.Selection) {
		first := len(result.Entries)
		poster := v.AttrOr("poster", "")
		add(v.AttrOr("src", ""), "", poster, "", true)
		v.Find("source").Each(func(_ int, n *goquery.Selection) { add(n.AttrOr("src", ""), "", poster, "", true) })
		var tracks []Caption
		v.Find("track").Each(func(_ int, n *goquery.Selection) {
			kind := n.AttrOr("kind", "subtitles")
			track := Caption{Path: local(n.AttrOr("src", ""), false), Language: n.AttrOr("srclang", "und")}
			if (kind == "subtitles" || kind == "captions") && validCaption(track) && len(tracks) < 12 {
				tracks = append(tracks, track)
			}
		})
		for i := first; i < len(result.Entries); i++ {
			result.Entries[i].Captions = tracks
		}

	})
	add(meta("og:video"), "", "", "", true)
	add(meta("og:video:url"), "", "", "", true)
	doc.Find("script[type='application/ld+json']").Each(func(_ int, n *goquery.Selection) {
		var obj struct {
			Type                          string `json:"@type"`
			Name, Description, ContentURL string
		}
		if json.Unmarshal([]byte(n.Text()), &obj) == nil && obj.Type == "VideoObject" {
			add(obj.ContentURL, obj.Name, "", obj.Description, true)
		}
	})
	doc.Find("a[href]").Each(func(_ int, n *goquery.Selection) {
		raw := n.AttrOr("href", "")
		p := local(raw, true)
		if p == "" || seen[p] {
			return
		}
		add(raw, n.AttrOr("title", n.Text()), n.Find("img").First().AttrOr("src", ""), "", false)
		if seen[p] {
			return
		}
		root := strings.SplitN(strings.TrimPrefix(strings.SplitN(p, "?", 2)[0], "/"), "/", 2)[0]
		if root != "movies" && root != "tv-series" {
			return
		}
		if len(result.Pages) >= 100 {
			result.Limited = true
			return
		}
		seen[p] = true
		result.Pages = append(result.Pages, p)
	})
	return result
}
