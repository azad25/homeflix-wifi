package external

import (
	"io"
	"log"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

var singleRange = regexp.MustCompile(`^bytes=([0-9]{1,19}-[0-9]{0,19}|-[0-9]{1,19})$`)

var returnedRange = regexp.MustCompile(`^bytes ([0-9]+)-([0-9]+)/([0-9]+)$`)

// Check both ends before relaying data. A provider ignoring Range must never
// turn the settings panel's small connectivity check into a full-file transfer.
func rangeLength(request, response string) int64 {
	parts := returnedRange.FindStringSubmatch(response)
	if parts == nil || !singleRange.MatchString(request) {
		return -1
	}
	start, err1 := strconv.ParseInt(parts[1], 10, 64)
	end, err2 := strconv.ParseInt(parts[2], 10, 64)
	size, err3 := strconv.ParseInt(parts[3], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || start > end || end >= size {
		return -1
	}
	left, right, _ := strings.Cut(strings.TrimPrefix(request, "bytes="), "-")
	if left == "" {
		n, err := strconv.ParseInt(right, 10, 64)
		if err != nil || start != max(0, size-n) || end != size-1 {
			return -1
		}
	} else {
		first, err := strconv.ParseInt(left, 10, 64)
		if err != nil || first != start {
			return -1
		}
		last := size - 1
		if right != "" {
			n, err := strconv.ParseInt(right, 10, 64)
			if err != nil {
				return -1
			}
			last = min(last, n)
		}
		if last != end {
			return -1
		}
	}
	return end - start + 1
}

// Only saved entries can be streamed. Never pass through upstream cookies,
// HTML, redirects or arbitrary request headers.
func (s *service) stream(c *gin.Context) {
	src, ok := s.source(c, true)
	if !ok {
		return
	}
	var item Item
	id, err := strconv.ParseUint(c.Param("item"), 10, 64)
	if err != nil || id == 0 || s.db.Where("source_id = ? AND id = ?", src.ID, id).First(&item).Error != nil {
		c.Status(404)
		return
	}
	r := c.GetHeader("Range")
	if r != "" && !singleRange.MatchString(r) {
		c.Status(416)
		return
	}
	res, err := s.get(c.Request.Context(), src.Origin, http.MethodGet, item.Path, r)
	if err != nil {
		if c.Request.Context().Err() == nil {
			streamFail(c, item, err.Error())
		}
		return
	}
	defer res.Body.Close()
	kind, ok := videoType(res.Header.Get("Content-Type"), item.Path)
	if !ok {
		streamFail(c, item, "not a video response ("+res.Header.Get("Content-Type")+")")
		return
	}
	if r == "bytes=0-" && res.StatusCode == 200 {
		// The provider ignored Range for a whole-file request: relay it as a
		// plain 200, which players accept. Never for a later offset, since that
		// would mean pulling the skipped part of the file through the server.
		r = ""
	}
	if r == "" && res.StatusCode != 200 {
		streamFail(c, item, "unexpected status "+strconv.Itoa(res.StatusCode))
		return
	}
	var body io.Reader = res.Body
	if r != "" {
		n := rangeLength(r, res.Header.Get("Content-Range"))
		if res.StatusCode != 206 || n < 1 || (res.ContentLength > 0 && res.ContentLength != n) {
			streamFail(c, item, "provider ignored or changed the byte range ("+strconv.Itoa(res.StatusCode)+")")
			return
		}
		body = io.LimitReader(res.Body, n)
		c.Header("Content-Length", strconv.FormatInt(n, 10))
		c.Header("Content-Range", res.Header.Get("Content-Range"))
	} else if res.ContentLength >= 0 {
		c.Header("Content-Length", strconv.FormatInt(res.ContentLength, 10))
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Type", kind)
	if res.Header.Get("Accept-Ranges") == "bytes" {
		c.Header("Accept-Ranges", "bytes")
	}
	c.Status(res.StatusCode)
	buf := copyBuffers.Get().(*[]byte)
	defer copyBuffers.Put(buf)
	_, _ = io.CopyBuffer(c.Writer, body, *buf)
}

// Larger copy chunks cut per-write overhead on long video streams. Memory only.
var copyBuffers = sync.Pool{New: func() any { b := make([]byte, 256<<10); return &b }}

// Some file servers label video as a download. Accept that only for a known
// video file extension, and never relay HTML or other active content.
func videoType(header, filePath string) (string, bool) {
	kind, _, err := mime.ParseMediaType(header)
	if err == nil && strings.HasPrefix(kind, "video/") {
		return kind, true
	}
	if header != "" && err != nil {
		return "", false
	}
	switch kind {
	case "", "application/octet-stream", "binary/octet-stream", "application/x-matroska", "application/mp4", "application/force-download", "application/download":
	default:
		return "", false
	}
	switch strings.ToLower(path.Ext(filePath)) {
	case ".mp4", ".m4v":
		return "video/mp4", true
	case ".mkv":
		return "video/x-matroska", true
	case ".webm":
		return "video/webm", true
	case ".mov":
		return "video/quicktime", true
	}
	return "", false
}

var lastStreamLog sync.Map

// Say why a provider file could not be relayed, at most once a minute per item,
// so the server log explains titles that list but do not play.
func streamFail(c *gin.Context, item Item, reason string) {
	now := time.Now()
	if t, ok := lastStreamLog.Load(item.ID); !ok || now.Sub(t.(time.Time)) > time.Minute {
		lastStreamLog.Store(item.ID, now)
		log.Printf("isp stream: item %d (%s): %s", item.ID, path.Base(item.Path), reason)
	}
	c.Status(502)
}
