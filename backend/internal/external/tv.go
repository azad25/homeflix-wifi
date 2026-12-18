package external

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Android stores positive signed Int IDs. Even values address a version,
// odd values the series anchored at its first catalog row.
const TVBase = 1600000000
const tvMaxItem = (2147483647 - TVBase - 1) / 2

func tvID(id uint) uint      { return TVBase + 2*id }
func decimal(id uint) string { return strconv.FormatUint(uint64(id), 10) }

type TVCatalog struct {
	ExactSubtitle func(context.Context, string, string) ([]byte, error)
	// Optional. OpenSubtitles by hash, then TMDB id (plus season/episode).
	RemoteSubtitle func(context.Context, RemoteQuery) ([]byte, error)
	// Optional. List and extract built-in text subtitles of an ISP version,
	// addressed by its virtual ID (read through the local stream proxy).
	Embedded        func(context.Context, uint) ([]EmbeddedTrack, error)
	ExtractEmbedded func(context.Context, uint, int) ([]byte, error)
	Occupied      func() (bool, error)
	Exists        func(uint) (bool, error)
	Movies        func([]Item) map[uint]uint
	// Optional. Looks up TMDB title logos for matched titles.
	Logo LogoLookup
	// Optional. When set, stream decisions and HLS for ISP versions go
	// through the regular player pipeline instead of always direct play.
	Play *PlayHook
}
type tvBridge struct {
	*service
	localCatalog TVCatalog
}

func RegisterTV(api *gin.RouterGroup, catalog TVCatalog, lookup MovieLookup, enrich Enrich, local LocalLookup, auto Enrich) Suggestions {
	s := register(api, lookup, fetch, enrich, local)
	// Keep stale virtual IDs away from local history even if ISP storage is offline.
	b := tvBridge{s, catalog}
	if s != nil {
		s.catalog = &b.localCatalog
		if catalog.Logo != nil {
			go s.runLogos(catalog.Logo)
		}
		_, key, _ := settingsConfig()
		api.GET("/admin/external/:id/discovery", guard(key), func(c *gin.Context) { s.discoveryStatus(c, auto != nil) })
		api.GET("/admin/external-overview", guard(key), func(c *gin.Context) { s.overview(c, auto != nil) })
		go s.runEnrichment(auto)
		LibraryVersion = s.libraryVersion
		MatchTMDB = s.matchTMDB
		MatchTMDBIDs = s.matchTMDBIDs
		go s.monitor()
	}
	if catalog.Play != nil && s != nil {
		catalog.Play.Find = b.playable
	}
	api.Use(b.handle)
	return b.suggestions
}

func tvClient(c *gin.Context) bool {
	ua := strings.ToLower(c.Request.UserAgent())
	return strings.Contains(ua, "okhttp") || strings.Contains(ua, "homeflix-tv") || strings.Contains(ua, "homeflixtv") || strings.Contains(ua, "android tv")
}

func (b tvBridge) available(c *gin.Context, id uint) bool {
	if b.localCatalog.Occupied != nil {
		used, err := b.localCatalog.Occupied()
		if err != nil {
			if id == 0 {
				return false
			}
			c.AbortWithStatus(503)
			return false
		}
		if used {
			// A real high ID takes priority. Unknown cached IDs must never
			// fall through to local history or list mutation handlers.
			if id != 0 {
				exists := false
				if b.localCatalog.Exists != nil {
					exists, err = b.localCatalog.Exists(id)
				}
				if err != nil || !exists {
					c.AbortWithStatus(404)
				}
			}
			return false
		}
	}
	if b.service == nil {
		c.AbortWithStatus(404)
		return false
	}
	return true
}

// Browsers on the HomeFlix network fetch the API from the web app's host
// (same-site) or through its rewrites (same-origin).
func sameSite(c *gin.Context) bool {
	site := c.GetHeader("Sec-Fetch-Site")
	return site == "same-origin" || site == "same-site"
}

func (b tvBridge) handle(c *gin.Context) {
	path := strings.TrimPrefix(c.FullPath(), "/api/")
	tv := tvClient(c)
	if c.Request.Method == "GET" && (path == "notifications" || path == "notifications/count") {
		if b.service != nil && b.available(c, 0) {
			c.Set("ispArrivals", b.arrivals(c, tv))
		}
		return
	}
	if c.Request.Method == "GET" && tv && path == "charts/top10" {
		// ISP titles compete for the TV Top 10; the chart handler ranks them.
		if b.service != nil && b.available(c, 0) {
			c.Set("ispChart", b.chartPool(c, c.Query("kind")))
		}
		return
	}
	if c.Request.Method == "GET" && tv && path == "screensaver" {
		// New and trending ISP titles join the TV screen saver's slides.
		if b.service != nil && b.available(c, 0) {
			c.Set("ispScreensaver", b.screensaver(c))
		}
		return
	}
	if c.Request.Method == "GET" && (tv && tvFeed(path) || !tv && webFeed(path)) {
		if b.service != nil && b.available(c, 0) {
			b.feed(c, path, tv)
		}
		return
	}
	id, _ := strconv.ParseUint(c.Param("id"), 10, 32)
	if path == "playback/progress" && c.Request.Method == "POST" {
		// Preserve the original request for the local handler.
		data, err := io.ReadAll(io.LimitReader(c.Request.Body, 65537))
		if err != nil || len(data) > 65536 {
			c.AbortWithStatus(400)
			return
		}
		c.Request.Body = io.NopCloser(bytes.NewReader(data))
		var req struct {
			ID uint64 `json:"media_id"`
		}
		if json.Unmarshal(data, &req) != nil {
			c.AbortWithStatus(400)
			return
		}
		id = req.ID
	}
	if id < TVBase || id > 2147483647 {
		return
	}
	if b.localCatalog.Play != nil && b.localCatalog.Play.Find != nil && localPlayback(path) {
		return // the local handlers validate the version through PlayHook
	}
	switch path {
	case "media/:id", "series/:id", "series/:id/seasons", "series/:id/seasons/:season/episodes", "series/:id/poster", "series/:id/backdrop", "series/:id/logo", "series/:id/cast-images",
		"stream/:id", "stream/:id/info", "stream/:id/hls", "stream/:id/hls/release", "media/:id/audio", "media/:id/subtitles", "media/:id/subtitles/:trackId/file", "media/:id/next-episode", "media/:id/segments", "media/:id/cast-images",
		"posters/:id", "backdrops/:id", "episode-stills/:id", "thumbnails/:id", "preview-clips/:id", "previews/:id", "track-view/:id", "recommendations/track-click/:id", "recommendations/similar/:id",
		"playback/progress", "playback/progress/:id", "playback/initialize/:id", "mylist/:id", "mylist/check/:id", "ratings/:kind/:id":
	default:
		return
	}
	if !b.available(c, uint(id)) {
		return
	}
	c.Abort()
	c.Header("Cache-Control", "private, no-store")
	if c.GetHeader("Sec-Fetch-Site") == "cross-site" {
		c.Status(403)
		return
	}
	if c.Request.Method != "GET" && !tv && !homeOrigin(c) {
		c.Status(403)
		return
	}
	var item Item
	var src Source
	row := (id - TVBase) / 2
	series := id%2 == 1
	if row == 0 || row > tvMaxItem || b.db.First(&item, row).Error != nil || b.db.Where(visibleTo(tv)).First(&src, item.SourceID).Error != nil || series && item.Season == nil {
		c.Status(404)
		return
	}
	if strings.HasPrefix(path, "series/") && !series {
		c.Status(404)
		return
	}
	// The saved provider path is the only upstream target, including for ExoPlayer.
	c.Params = append(gin.Params{{Key: "id", Value: decimal(src.ID)}, {Key: "item", Value: decimal(item.ID)}}, c.Params...)
	switch path {
	case "stream/:id/info":
		c.JSON(200, gin.H{"strategy": "direct", "url": "/api/stream/" + decimal(tvID(item.ID))})
	case "stream/:id":
		_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Time{})
		b.stream(c)
	case "previews/:id", "preview-clips/:id":
		c.Status(http.StatusNotFound)
	case "posters/:id", "backdrops/:id", "thumbnails/:id", "episode-stills/:id", "series/:id/poster", "series/:id/backdrop":
		if views, err := b.presentItems([]Item{item}); err == nil && len(views) == 1 && (path != "thumbnails/:id" || item.BannerPath == "") {
			dest := views[0].Banner
			if strings.Contains(path, "poster") {
				dest = views[0].Poster
			}
			if path == "episode-stills/:id" && views[0].Still != "" {
				dest = views[0].Still
			}
			if strings.HasPrefix(dest, "https://image.tmdb.org/t/p/") {
				c.Redirect(http.StatusFound, dest)
				return
			}
		}
		asset := "banner"
		if strings.Contains(path, "poster") && item.PosterPath != "" || item.BannerPath == "" {
			asset = "poster"
		}
		c.Params = append(c.Params, gin.Param{Key: "asset", Value: asset})
		b.art(c)
	case "series/:id/logo":
		views, err := b.presentItems([]Item{item})
		if err != nil || len(views) == 0 || views[0].Logo == "" {
			c.Status(404)
			return
		}
		c.Redirect(http.StatusFound, views[0].Logo)
	case "series/:id/cast-images", "media/:id/cast-images":
		// The local shape: {"cast":[...],"crew":[...]} with TMDB profile images.
		if views, err := b.presentItems([]Item{item}); err == nil && len(views) == 1 && json.Valid([]byte(views[0].People)) && views[0].People != "" {
			c.Data(200, "application/json; charset=utf-8", []byte(views[0].People))
			return
		}
		c.JSON(200, gin.H{"cast": []any{}, "crew": []any{}})
	case "media/:id/audio", "recommendations/similar/:id":
		c.JSON(200, []string{})
	case "media/:id/subtitles":
		tracks := []gin.H{}
		for i, t := range item.Captions {
			if validCaption(t) {
				tracks = append(tracks, gin.H{"id": i + 1, "media_id": id, "stream_index": i, "language": t.Language, "title": t.Language, "format": "vtt", "codec_name": "webvtt", "track_type": "external", "is_default": i == 0})
			}
		}
		// Built-in subtitles: the TV plays them from the video itself, so only
		// the web player gets converted copies. Downloaded subtitles are not
		// offered to the TV in a language the file already has, so the TV's
		// single sidecar never covers the built-in track.
		var builtin []EmbeddedTrack
		if !series && b.hasEmbedded() {
			wait := 8 * time.Second
			if tv {
				// The TV waits only 2 s for this list; an unknown built-in
				// track just means the downloaded one is offered too (the
				// check goes on in the background and is saved).
				wait = 500 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(c.Request.Context(), wait)
			builtin, _ = b.embedded(ctx, item)
			cancel()
			if !tv {
				for i, t := range builtin {
					lang := normLang(t.Language)
					title := MediaLanguageName(lang) + " · Built-in"
					if t.Title != "" && len(t.Title) <= 60 {
						title += " (" + t.Title + ")"
					}
					tracks = append(tracks, gin.H{"id": embeddedBase + i, "media_id": id, "stream_index": len(tracks), "language": lang, "title": title, "format": "vtt", "codec_name": "webvtt", "track_type": "external", "is_default": len(tracks) == 0 && lang == "en", "on_demand": true})
				}
			}
		}
		if !series && (b.hasExact() || b.hasRemote()) {
			for i, lang := range exactLanguages {
				if tv && hasLanguage(builtin, lang) {
					continue
				}
				title := exactNames[i] + " · OpenSubtitles"
				if !b.hasRemote() {
					title += " (exact match only)"
				}
				tracks = append(tracks, gin.H{"id": exactBase + i, "media_id": id, "stream_index": len(tracks), "language": lang, "title": title, "format": "vtt", "codec_name": "webvtt", "track_type": "external", "is_default": false, "on_demand": true})
			}
		}
		if tv {
			b.warmPick(src, item, tracks)
		}
		c.JSON(200, tracks)
	case "media/:id/subtitles/:trackId/file":
		n, err := strconv.Atoi(c.Param("trackId"))
		if err == nil && !series && n >= exactBase && n < exactBase+len(exactLanguages) {
			if b.hasRemote() && tv {
				b.serveAutoTV(c, src, item, exactLanguages[n-exactBase])
			} else if b.hasRemote() {
				b.serveAuto(c, src, item, exactLanguages[n-exactBase])
			} else {
				b.serveExact(c, src, item, exactLanguages[n-exactBase])
			}
			return
		}
		if err == nil && !series && n >= embeddedBase && n < embeddedBase+12 {
			b.serveEmbedded(c, item, n-embeddedBase)
			return
		}
		if err != nil || n <= 0 || n > len(item.Captions) {
			c.Status(404)
			return
		}
		c.Request.URL.RawQuery = "track=" + strconv.Itoa(n-1)
		b.subtitles(c)
	case "media/:id", "series/:id", "series/:id/seasons", "series/:id/seasons/:season/episodes", "media/:id/next-episode":
		if c.Request.Method != "GET" {
			c.Status(405)
			return
		}
		b.details(c, path, item, src)
	case "media/:id/segments":
		b.segments(c, item, id)
	case "mylist/:id", "mylist/check/:id", "playback/progress/:id", "playback/progress", "playback/initialize/:id":
		b.activityRequest(c, path, item, uint(id))
	case "track-view/:id", "recommendations/track-click/:id", "stream/:id/hls", "stream/:id/hls/release":
		c.Status(204)
	default:
		c.Status(404)
	}
}

func (b tvBridge) activityRequest(c *gin.Context, path string, item Item, id uint) {
	var a activity
	if strings.HasPrefix(path, "mylist") {
		versions, err := b.versions(item)
		if err != nil || len(versions) == 0 {
			failed(c)
			return
		}
		for _, v := range versions {
			if v.ID < item.ID {
				item = v
			}
		}
		c.Params[1].Value = decimal(item.ID)
	}
	if path == "mylist/:id" || path == "playback/progress" {
		var payload any
		if path == "mylist/:id" {
			payload = gin.H{"saved": c.Request.Method == "POST"}
		} else {
			var req struct{ Position, Duration float64 }
			if c.ShouldBindJSON(&req) != nil || req.Duration < 1 || req.Position < 0 || req.Position > req.Duration+1 || req.Duration > 7*86400 {
				c.Status(400)
				return
			}
			// The web app posts 0/1 to "initialize" progress when it opens a
			// title. Recording it would mark the title as fully watched.
			if req.Position < 1 {
				c.Status(204)
				return
			}
			payload = gin.H{"position": int(min(req.Position, req.Duration)), "duration": int(req.Duration)}
		}
		data, _ := json.Marshal(payload)
		c.Request.Body = io.NopCloser(bytes.NewReader(data))
		c.Request.Header.Set("X-HomeFlix-Viewer", "1")
		c.Set("ispTV", tvClient(c))
		b.updateActivity(c)
		return
	}
	if b.db.Where("source_id=? AND item_id=?", item.SourceID, item.ID).Limit(1).Find(&a).Error != nil {
		failed(c)
		return
	}
	if path == "mylist/check/:id" {
		c.JSON(200, gin.H{"in_list": a.Saved})
		return
	}
	stamp := tvTime(a.Played)
	c.JSON(200, gin.H{"id": id, "media_id": id, "user_id": "1", "duration": a.Duration, "position": a.Position, "progress": 100 * float64(a.Position) / float64(max(a.Duration, 1)), "completed": a.Played > 0 && a.Position == 0, "last_watched": stamp, "created_at": stamp, "updated_at": stamp})
}
// ProgressChanged, when set, hears every place saved in a streamed title
// (the server passes it on so every screen's Continue Watching updates).
var ProgressChanged func(mediaID uint, position, duration float64)

func tvTime(ms int64) string { return time.UnixMilli(ms).UTC().Format(time.RFC3339) }

func tvMedia(v viewerItem, seriesID uint, series bool) gin.H {
	id := tvID(v.ID)
	kind := "movie"
	if series {
		kind = "series"
		id = seriesID
	} else if v.Season != nil {
		kind = "episode"
	}
	m := gin.H{"id": id, "type": kind, "uuid": "isp-" + decimal(id), "title": v.Title, "year": v.Year, "rating": v.Rating, "quality": v.Quality, "description": v.Description, "language": v.Language, "file_path": "", "file_size": 0, "duration": max(v.Duration, v.Runtime*60), "runtime": v.Runtime, "poster_path": v.Poster, "thumbnail_path": v.Banner}
	if v.Date != "" {
		m["release_date"] = v.Date
	}
	if v.Added > 0 {
		m["created_at"] = tvTime(v.Added * 1000)
	}
	if v.Actors != "" {
		m["stars"] = strings.Split(v.Actors, ", ")
	}
	if v.Directors != "" {
		m["director"] = strings.Split(v.Directors, ", ")
	}
	if v.Genres != "" {
		m["genre_names"] = names(v.Genres)
	}
	if strings.HasPrefix(v.Poster, "https://") {
		m["tmdb_poster_url"] = v.Poster
	}
	// Both apps accept an absolute logo_path.
	if v.Logo != "" {
		m["logo_path"] = v.Logo
		m["tmdb_logo_url"] = v.Logo
	}
	// Android treats relative banner paths as local admin asset filenames.
	// Use the thumbnail endpoint for provider backdrops.
	if v.Banner == "" {
		m["thumbnail_path"] = v.Poster
	}
	if strings.HasPrefix(v.Banner, "https://") {
		m["banner_path"] = v.Banner
		m["tmdb_backdrop_url"] = v.Banner
	}
	if v.TrailerMatch > 0 {
		m["trailer_match"] = v.TrailerMatch
	}
	if v.TMDB > 0 {
		m["tmdb_id"] = v.TMDB
	}
	// Both apps play the TMDB trailer from this YouTube address.
	if trailerKey.MatchString(v.Trailer) {
		m["tmdb_trailer_url"] = "https://www.youtube.com/watch?v=" + v.Trailer
	}
	if !series {
		m["file_path"] = "/api/stream/" + decimal(id)
		if v.Episode != nil && v.Season != nil {
			m["series_id"] = seriesID
			m["season_number"] = *v.Season
			m["episode_number"] = *v.Episode
			m["episode_title"] = fmt.Sprintf("Episode %d", *v.Episode)
			if v.EpisodeName != "" {
				m["episode_title"] = v.EpisodeName
			}
			// The apps show /episode-stills/:id when this is set.
			if v.Still != "" {
				m["episode_still_path"] = v.Still
			}
		}
	}
	return m
}

// warmPick starts the OpenSubtitles lookup for the track the TV will load
// (its first English track, else its first track), so a title's first play
// doesn't wait for the whole lookup after the file request.
func (b tvBridge) warmPick(src Source, item Item, tracks []gin.H) {
	if len(tracks) == 0 {
		return
	}
	pick := tracks[0]
	for _, t := range tracks {
		if lang, _ := t["language"].(string); strings.HasPrefix(strings.ToLower(lang), "en") {
			pick = t
			break
		}
	}
	id, _ := pick["id"].(int)
	if id >= exactBase && id < exactBase+len(exactLanguages) {
		b.warmAuto(src, item, exactLanguages[id-exactBase])
	}
}
