package external

import (
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"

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
		c.Status(502)
		return
	}
	defer res.Body.Close()
	kind, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || !strings.HasPrefix(kind, "video/") || (r == "" && res.StatusCode != 200) {
		c.Status(502)
		return
	}
	var body io.Reader = res.Body
	if r != "" {
		n := rangeLength(r, res.Header.Get("Content-Range"))
		if res.StatusCode != 206 || n < 1 || (res.ContentLength > 0 && res.ContentLength != n) {
			c.Status(502)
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
	_, _ = io.Copy(c.Writer, body)
}
