package external

import (
	"github.com/gin-gonic/gin"
)

// Playable is a visible ISP version that the local player pipeline can
// probe and, when the client cannot decode it, remux or transcode to HLS.
// Path is the bridged stream route on this server, so every byte still comes
// through the pinned, on-demand proxy. Nothing is written to the main library.
type Playable struct {
	ID    uint
	Title string
	Path  string
}

// PlayHook lets the main API ask whether a virtual ID is a playable ISP version.
// RegisterTV fills Find when the ISP feature is enabled.
type PlayHook struct {
	Find func(c *gin.Context, id uint64) (Playable, bool)
}

func (b tvBridge) playable(c *gin.Context, id uint64) (Playable, bool) {
	if b.service == nil || id < TVBase || id > 2147483647 || id%2 == 1 {
		return Playable{}, false
	}
	if !b.available(c, uint(id)) {
		return Playable{}, false
	}
	row := (id - TVBase) / 2
	var item Item
	var src Source
	if row == 0 || row > tvMaxItem || b.db.First(&item, row).Error != nil ||
		b.db.Where(visibleTo(tvClient(c))+" AND coalesce(offline,0)=0").First(&src, item.SourceID).Error != nil {
		return Playable{}, false
	}
	return Playable{ID: uint(id), Title: item.Title, Path: "/api/stream/" + decimal(uint(id))}, true
}

// Playback paths the local handlers serve for ISP versions once PlayHook is set.
func localPlayback(path string) bool {
	switch path {
	case "stream/:id/info", "stream/:id/hls", "stream/:id/hls/release":
		return true
	}
	return false
}
