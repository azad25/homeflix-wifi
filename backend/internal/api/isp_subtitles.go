package api

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"regexp"
	"strconv"

	"homeflix-backend/internal/external"
	"homeflix-backend/internal/services"
)

var subtitleMarkup = regexp.MustCompile(`<[^>]{0,40}>|\{\\[^}]{0,80}\}`)

// ispSubtitles fills the ISP catalog's subtitle hooks. ffprobe and ffmpeg read
// ISP versions back through this server's stream proxy, like the HLS pipeline.
func ispSubtitles(catalog *external.TVCatalog, openSub *services.OpenSubtitlesService) {
	if openSub != nil && openSub.IsConfigured() {
		catalog.RemoteSubtitle = func(ctx context.Context, q external.RemoteQuery) ([]byte, error) {
			return openSub.RemoteSubtitle(ctx, services.RemoteSubtitleQuery{Hash: q.Hash, TMDB: q.TMDB, Season: q.Season, Episode: q.Episode, Year: q.Year, Release: q.Release, Language: q.Language, Skip: q.Skip})
		}
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		return
	}
	streamURL := func(id uint) string { return loopbackBase() + "/api/stream/" + strconv.FormatUint(uint64(id), 10) }
	catalog.Embedded = func(ctx context.Context, id uint) ([]external.EmbeddedTrack, error) {
		out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", "s",
			"-show_entries", "stream=codec_name:stream_tags=language,title", "-of", "json", streamURL(id)).Output()
		if err != nil {
			return nil, err
		}
		var probe struct {
			Streams []struct {
				Codec string `json:"codec_name"`
				Tags  struct {
					Language string `json:"language"`
					Title    string `json:"title"`
				} `json:"tags"`
			} `json:"streams"`
		}
		if err := json.Unmarshal(out, &probe); err != nil {
			return nil, err
		}
		tracks := []external.EmbeddedTrack{}
		for i, s := range probe.Streams {
			switch s.Codec {
			case "subrip", "srt", "ass", "ssa", "webvtt", "mov_text", "text":
				tracks = append(tracks, external.EmbeddedTrack{Index: i, Language: s.Tags.Language, Title: s.Tags.Title})
			}
		}
		return tracks, nil
	}
	catalog.ExtractEmbedded = func(ctx context.Context, id uint, index int) ([]byte, error) {
		out, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", streamURL(id),
			"-map", "0:s:"+strconv.Itoa(index), "-c:s", "srt", "-f", "srt", "pipe:1").Output()
		if err != nil {
			return nil, err
		}
		if len(out) > 4<<20 {
			out = out[:4<<20]
		}
		return bytes.TrimSpace(subtitleMarkup.ReplaceAll(out, nil)), nil
	}
}
