package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"homeflix-backend/internal/models"
)

// ISP versions are probed and remuxed from an HTTP URL served with Range
// support, the way this server's own proxy serves them.
func TestRemoteProbeAndHLS(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "in.mkv")
	ffmpeg(t, "-f", "lavfi", "-i", "testsrc=duration=12:size=320x240:rate=24",
		"-f", "lavfi", "-i", "sine=duration=12", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "ac3", src)
	var ranged atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			ranged.Add(1)
		}
		w.Header().Set("Content-Type", "video/x-matroska")
		http.ServeFile(w, r, src)
	}))
	defer srv.Close()

	probe, err := NewStreamProfileService(nil).ProbeRemote(context.Background(), srv.URL+"/api/stream/1600000002")
	if err != nil || probe.VideoCodec != "h264" || probe.AudioCodec != "ac3" || probe.Container != "matroska" || probe.Duration < 11 {
		t.Fatalf("probe %+v %v", probe, err)
	}
	media := &models.Media{FilePath: srv.URL + "/api/stream/1600000002", Duration: int(probe.Duration), VideoCodec: probe.VideoCodec, AudioCodec: probe.AudioCodec,
		AudioStream: probe.AudioStream, Container: probe.Container, VideoHeight: probe.Height, VideoBitDepth: probe.BitDepth}
	media.ID = 1600000002
	d := Decide(media, WebClientProfile())
	if d.Strategy != "hls" || d.VideoMode != "copy" || d.AudioMode != "transcode" {
		t.Fatalf("decision %+v", d)
	}
	hls := &HLSService{baseDir: filepath.Join(dir, "hls"), maxSessions: 3, sessions: map[string]*hlsSession{}, gpuFailed: map[string]bool{}}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// A later segment makes ffmpeg seek with a Range request.
	if _, err := hls.Segment(ctx, media, d, "t", 1); err != nil {
		t.Fatal(err)
	}
	if ranged.Load() == 0 {
		t.Fatal("expected range requests, not a whole-file read")
	}
	hls.mu.Lock()
	for _, s := range hls.sessions {
		hls.destroySessionLocked(s)
	}
	hls.mu.Unlock()
}
