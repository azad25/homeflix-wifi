package handlers

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"

	"github.com/gin-gonic/gin"
)

// RemoteMedia resolves an ISP version (a virtual ID) for the player pipeline.
// It returns the title and a loopback URL on this server whose bytes come from
// the on-demand ISP proxy. Nil when the ISP feature is off.
var RemoteMedia func(c *gin.Context, id uint64) (title, url string, ok bool)

type remoteProfile struct {
	probe *services.StreamProbe
	err   error
	at    time.Time
	done  chan struct{}
}

var (
	remoteMu       sync.Mutex
	remoteProfiles = map[uint64]*remoteProfile{}
)

// remoteProbe probes once per version and keeps the result in memory only, so
// ISP titles never write stream profiles into the local library database.
func remoteProbe(c *gin.Context, profileService *services.StreamProfileService, id uint64, url string) (*services.StreamProbe, error) {
	remoteMu.Lock()
	p := remoteProfiles[id]
	if p != nil {
		select {
		case <-p.done:
			// Retry failures after a minute; keep good profiles for a day.
			if p.err != nil && time.Since(p.at) > time.Minute || time.Since(p.at) > 24*time.Hour {
				p = nil
			}
		default:
		}
	}
	if p == nil {
		if len(remoteProfiles) >= 4000 {
			remoteProfiles = map[uint64]*remoteProfile{}
		}
		p = &remoteProfile{done: make(chan struct{})}
		remoteProfiles[id] = p
		remoteMu.Unlock()
		// Not tied to this request: a second viewer can wait on the same probe.
		p.probe, p.err = profileService.ProbeRemote(context.Background(), url)
		if p.err != nil {
			log.Printf("isp stream: probe for %d failed: %v", id, p.err)
		}
		p.at = time.Now()
		close(p.done)
	} else {
		remoteMu.Unlock()
	}
	select {
	case <-p.done:
		return p.probe, p.err
	case <-c.Request.Context().Done():
		return nil, c.Request.Context().Err()
	}
}

// playbackMedia loads a media row for the stream decision and HLS handlers.
// ISP versions get a transient row built from the in-memory probe.
func playbackMedia(c *gin.Context, mediaService *services.MediaService, profileService *services.StreamProfileService, id uint64) (*models.Media, bool, error) {
	if id >= 1600000000 && RemoteMedia != nil {
		if title, url, ok := RemoteMedia(c, id); ok {
			media := &models.Media{Title: title, FilePath: url, Type: "movie"}
			media.ID = uint(id)
			probe, err := remoteProbe(c, profileService, id, url)
			if err != nil {
				return media, true, err
			}
			media.VideoCodec, media.AudioCodec, media.AudioChannels = probe.VideoCodec, probe.AudioCodec, probe.AudioChannels
			media.Container, media.VideoWidth, media.VideoHeight = probe.Container, probe.Width, probe.Height
			media.VideoBitDepth, media.AudioStream, media.Duration = probe.BitDepth, probe.AudioStream, int(probe.Duration)
			return media, true, nil
		}
		if c.IsAborted() {
			return nil, true, fmt.Errorf("unavailable")
		}
	}
	media, err := mediaService.GetMediaByID(uint(id))
	return media, false, err
}

func remoteUnavailable(c *gin.Context) {
	if !c.Writer.Written() {
		c.JSON(http.StatusNotFound, gin.H{"error": "Media not found"})
	}
}
