package external

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/sync/singleflight"
)

// Subtitle tracks found inside an ISP file. Only text codecs are listed:
// picture subtitles (PGS, VobSub) cannot be converted for browsers.
type EmbeddedTrack struct {
	Index    int    `json:"index"` // position among the file's subtitle streams
	Language string `json:"language"`
	Title    string `json:"title"`
}

// RemoteQuery mirrors services.RemoteSubtitleQuery without importing it.
type RemoteQuery struct {
	Hash, Release, Language string
	TMDB, Season, Episode   int
	Year, Skip              int
}

const embeddedBase = 1100000

// Saved subtitle results in external.sqlite. A row with Miss set records that
// nothing was found and is retried after a day. Hits are kept until the
// provider path changes (the key includes it).
type subtitleRow struct {
	Key       string `gorm:"primaryKey"`
	Data      []byte
	Miss      bool
	CreatedAt time.Time
}

func (subtitleRow) TableName() string { return "external_subtitles" }

func subKey(kind string, item Item, extra string) string {
	return fmt.Sprintf("%s:%d:%08x:%s", kind, item.ID, crc32.ChecksumIEEE([]byte(item.Path)), extra)
}

func (s *service) savedSub(key string) (data []byte, found bool) {
	var row subtitleRow
	if s.db == nil || s.db.Where("key = ?", key).Limit(1).Find(&row).Error != nil || row.Key == "" {
		return nil, false
	}
	if row.Miss {
		if time.Since(row.CreatedAt) > 24*time.Hour {
			return nil, false
		}
		return nil, true
	}
	return row.Data, true
}

func (s *service) saveSub(key string, data []byte) {
	if s.db != nil {
		s.db.Save(&subtitleRow{Key: key, Data: data, Miss: len(data) == 0, CreatedAt: time.Now().UTC()})
	}
}

func (s *service) hasRemote() bool { return s.catalog != nil && s.catalog.RemoteSubtitle != nil }
func (s *service) hasEmbedded() bool {
	return s.catalog != nil && s.catalog.Embedded != nil && s.catalog.ExtractEmbedded != nil
}

// embedded lists text subtitle streams of the file, probing once (only the
// container header is read) and saving the result.
func (s *service) embedded(ctx context.Context, item Item) ([]EmbeddedTrack, bool) {
	if !s.hasEmbedded() {
		return nil, false
	}
	key := subKey("probe", item, "")
	if data, ok := s.savedSub(key); ok {
		var tracks []EmbeddedTrack
		if len(data) > 0 && json.Unmarshal(data, &tracks) != nil {
			return nil, false
		}
		return tracks, true
	}
	ch := s.hashes.DoChan(key, func() (any, error) {
		work, done := context.WithTimeout(context.Background(), 20*time.Second)
		defer done()
		tracks, err := s.catalog.Embedded(work, tvID(item.ID))
		if err != nil {
			return nil, err
		}
		if len(tracks) > 12 {
			tracks = tracks[:12]
		}
		data, _ := json.Marshal(tracks)
		if len(tracks) == 0 {
			data = nil
		}
		s.saveSub(key, data)
		return tracks, nil
	})
	select {
	case <-ctx.Done():
		return nil, false
	case r := <-ch:
		if r.Err != nil {
			return nil, false
		}
		return r.Val.([]EmbeddedTrack), true
	}
}

func hasLanguage(tracks []EmbeddedTrack, lang string) bool {
	for _, t := range tracks {
		if strings.HasPrefix(strings.ToLower(t.Language), lang) || lang == "en" && strings.ToLower(t.Language) == "eng" || lang == "bn" && (t.Language == "ben" || t.Language == "bng") {
			return true
		}
	}
	return false
}

func normLang(l string) string {
	switch strings.ToLower(l) {
	case "eng", "en":
		return "en"
	case "ben", "bng", "bn":
		return "bn"
	case "", "und":
		return "und"
	}
	if languageTag.MatchString(l) {
		return strings.ToLower(l)
	}
	return "und"
}

var cueTime = regexp.MustCompile(`^((?:[0-9]+:)?[0-9]{2}:[0-9]{2}\.[0-9]{3}) --> ((?:[0-9]+:)?[0-9]{2}:[0-9]{2}\.[0-9]{3})$`)

func parseCue(t string) int64 {
	parts := strings.Split(strings.Replace(t, ".", ":", 1), ":")
	var ms int64
	if len(parts) == 3 {
		parts = append([]string{"0"}, parts...)
	}
	for i, mul := range []int64{3600000, 60000, 1000, 1} {
		n, _ := strconv.ParseInt(parts[i], 10, 64)
		ms += n * mul
	}
	return ms
}

func formatCue(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

// shiftVTT moves every cue by offset milliseconds (positive = later).
func shiftVTT(vtt []byte, offset int64) []byte {
	if offset == 0 {
		return vtt
	}
	lines := strings.Split(string(vtt), "\n")
	for i, l := range lines {
		if m := cueTime.FindStringSubmatch(l); m != nil {
			lines[i] = formatCue(parseCue(m[1])+offset) + " --> " + formatCue(parseCue(m[2])+offset)
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

func serveVTT(c *gin.Context, vtt []byte) {
	off, _ := strconv.ParseInt(c.Query("offset"), 10, 64)
	if off < -600000 || off > 600000 {
		off = 0
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(200, "text/vtt; charset=utf-8", shiftVTT(vtt, off))
}

// fileHash returns the remote file's OpenSubtitles hash, or "" when the ISP
// server cannot provide it.
func (s *service) fileHash(ctx context.Context, src Source, item Item) string {
	key := fmt.Sprintf("%d:%d:%s:%s", src.ID, item.ID, src.Origin.Address, item.Path)
	ch := s.hashes.DoChan(key, func() (any, error) {
		work, done := context.WithTimeout(context.Background(), 12*time.Second)
		defer done()
		return s.remoteHash(work, src, item)
	})
	select {
	case <-ctx.Done():
		return ""
	case r := <-ch:
		if r.Err != nil {
			return ""
		}
		return r.Val.(string)
	}
}

// autoLookup runs (or joins) the OpenSubtitles lookup for one ISP title and
// language. The work has its own 40 s limit and saves its result, so a caller
// that stops waiting still leaves the file ready for the next request.
func (s *service) autoLookup(src Source, item Item, lang string, skip int) <-chan singleflight.Result {
	key := subKey("os", item, lang+"/"+strconv.Itoa(skip))
	return s.hashes.DoChan(key, func() (any, error) {
		select {
		case s.captionSlots <- struct{}{}:
			defer func() { <-s.captionSlots }()
		default:
			return nil, errCaptionBusy
		}
		work, done := context.WithTimeout(context.Background(), 40*time.Second)
		defer done()
		q := RemoteQuery{Hash: s.fileHash(work, src, item), Release: item.Path, Language: lang, TMDB: item.TMDB, Year: item.Year, Skip: skip}
		if item.Season != nil && item.Episode != nil {
			q.Season, q.Episode = *item.Season, *item.Episode
		}
		raw, err := s.catalog.RemoteSubtitle(work, q)
		if err != nil {
			return nil, err
		}
		vtt := []byte(nil)
		if len(raw) > 0 && len(raw) <= 2<<20 {
			vtt = []byte(webVTT(raw))
		}
		s.saveSub(key, vtt)
		if len(vtt) == 0 {
			return nil, errNoMatch
		}
		return vtt, nil
	})
}

// warmAuto starts the lookup without waiting, unless its result is saved.
// The TV asks for the file right after the list; starting here gives the
// first play of a title a head start.
func (s *service) warmAuto(src Source, item Item, lang string) {
	if !s.hasRemote() || !src.Enabled || !src.Visibility.Published || src.Offline {
		return
	}
	if _, ok := s.savedSub(subKey("os", item, lang+"/0")); ok {
		return
	}
	s.autoLookup(src, item, lang, 0)
}

// serveAuto finds an OpenSubtitles file for an ISP title: exact hash first,
// then TMDB id with season and episode. "next" picks the next-best match.
func (s *service) serveAuto(c *gin.Context, src Source, item Item, lang string) {
	if !src.Enabled || !src.Visibility.Published || src.Offline || (lang != "en" && lang != "bn") {
		c.Status(404)
		return
	}
	skip, _ := strconv.Atoi(c.DefaultQuery("next", "0"))
	if skip < 0 || skip > 4 {
		c.Status(404)
		return
	}
	key := subKey("os", item, lang+"/"+strconv.Itoa(skip))
	if data, ok := s.savedSub(key); ok {
		if len(data) == 0 {
			c.Status(404)
			return
		}
		serveVTT(c, data)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
	defer cancel()
	ch := s.autoLookup(src, item, lang, skip)
	select {
	case <-ctx.Done():
		c.Status(504)
	case r := <-ch:
		switch {
		case errors.Is(r.Err, errNoMatch):
			c.Status(404)
		case errors.Is(r.Err, errCaptionBusy):
			c.Status(429)
		case r.Err != nil:
			c.Status(502)
		default:
			serveVTT(c, r.Val.([]byte))
		}
	}
}

// serveAutoTV is serveAuto for the TV player, which waits at most 8 s
// between bytes and stops the video to drop a subtitle that fails. A saved
// result, or one ready within a few seconds, is served as usual. Otherwise
// the WebVTT header goes out at once (so the player can start the video), a
// NOTE line keeps the connection alive every few seconds, and the cues follow
// when the lookup ends. No match, busy or an error ends with the header
// alone: no subtitle on this play, but no error on the TV either.
func (s *service) serveAutoTV(c *gin.Context, src Source, item Item, lang string) {
	skip, _ := strconv.Atoi(c.DefaultQuery("next", "0"))
	if data, ok := s.savedSub(subKey("os", item, lang+"/"+strconv.Itoa(skip))); ok && len(data) == 0 && skip == 0 {
		serveVTT(c, []byte(vttHeader)) // known miss: no subtitle, but no error on the TV
		return
	} else if ok || skip != 0 ||
		!src.Enabled || !src.Visibility.Published || src.Offline || (lang != "en" && lang != "bn") {
		s.serveAuto(c, src, item, lang)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
	defer cancel()
	ch := s.autoLookup(src, item, lang, 0)
	var vtt []byte
	done := false
	select {
	case r := <-ch:
		done = true
		if r.Err == nil {
			vtt, _ = r.Val.([]byte)
		}
	case <-time.After(tvSubtitleFirstWait):
	case <-ctx.Done():
		return
	}
	if done {
		if len(vtt) == 0 {
			vtt = []byte(vttHeader)
		}
		serveVTT(c, vtt)
		return
	}
	off, _ := strconv.ParseInt(c.Query("offset"), 10, 64)
	if off < -600000 || off > 600000 {
		off = 0
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Type", "text/vtt; charset=utf-8")
	c.Status(200)
	flush := func(b string) bool {
		if _, err := c.Writer.WriteString(b); err != nil {
			return false
		}
		c.Writer.Flush()
		return true
	}
	if !flush(vttHeader) {
		return
	}
	tick := time.NewTicker(tvSubtitleKeepAlive)
	defer tick.Stop()
	for {
		select {
		case r := <-ch:
			if r.Err == nil {
				if b, _ := r.Val.([]byte); len(b) > 0 {
					flush(strings.TrimPrefix(string(shiftVTT(b, off)), vttHeader))
				}
			}
			return
		case <-tick.C:
			if !flush("NOTE\n\n") {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

const vttHeader = "WEBVTT\n\n"

var (
	tvSubtitleFirstWait = 4 * time.Second
	tvSubtitleKeepAlive = 3 * time.Second
)

// serveEmbedded converts a built-in text subtitle for browsers. The whole file
// is read once (subtitle packets are spread through it); the result is saved.
func (s *service) serveEmbedded(c *gin.Context, item Item, index int) {
	tracks, ok := s.embedded(c.Request.Context(), item)
	if !ok || index < 0 || index >= len(tracks) {
		c.Status(404)
		return
	}
	key := subKey("emb", item, strconv.Itoa(tracks[index].Index))
	if data, ok := s.savedSub(key); ok {
		if len(data) == 0 {
			c.Status(404)
			return
		}
		serveVTT(c, data)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Minute)
	defer cancel()
	ch := s.hashes.DoChan(key, func() (any, error) {
		work, done := context.WithTimeout(context.Background(), 10*time.Minute)
		defer done()
		raw, err := s.catalog.ExtractEmbedded(work, tvID(item.ID), tracks[index].Index)
		if err != nil {
			return nil, err
		}
		vtt := []byte(webVTT(raw))
		s.saveSub(key, vtt)
		if len(vtt) == 0 {
			return nil, errNoMatch
		}
		return vtt, nil
	})
	select {
	case <-ctx.Done():
		c.Status(504)
	case r := <-ch:
		if r.Err != nil {
			c.Status(404)
			return
		}
		serveVTT(c, r.Val.([]byte))
	}
}

// MediaLanguageName gives a readable name for a subtitle language code.
func MediaLanguageName(code string) string {
	names := map[string]string{"en": "English", "bn": "Bangla", "hi": "Hindi", "ar": "Arabic", "es": "Spanish", "fr": "French", "de": "German", "it": "Italian", "pt": "Portuguese", "ru": "Russian", "ja": "Japanese", "ko": "Korean", "zh": "Chinese", "ur": "Urdu", "ta": "Tamil", "te": "Telugu", "id": "Indonesian", "ms": "Malay", "tr": "Turkish", "fa": "Persian", "nl": "Dutch", "pl": "Polish", "th": "Thai", "vi": "Vietnamese", "spa": "Spanish", "fre": "French", "fra": "French", "ger": "German", "deu": "German", "hin": "Hindi", "ara": "Arabic", "chi": "Chinese", "zho": "Chinese", "jpn": "Japanese", "kor": "Korean", "rus": "Russian", "por": "Portuguese", "ita": "Italian", "urd": "Urdu", "tam": "Tamil", "tel": "Telugu", "ind": "Indonesian", "may": "Malay", "msa": "Malay", "tur": "Turkish", "per": "Persian", "fas": "Persian", "dut": "Dutch", "nld": "Dutch", "pol": "Polish", "tha": "Thai", "vie": "Vietnamese"}
	if n, ok := names[strings.ToLower(code)]; ok {
		return n
	}
	if code == "" || code == "und" {
		return "Unknown"
	}
	return strings.ToUpper(code)
}
