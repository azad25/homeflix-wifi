package services

import (
	"context"
	"sort"
	"strconv"
	"strings"
)

// RemoteSubtitleQuery describes an ISP file that the server cannot hash
// locally. Skip selects the next-best candidate ("try another").
type RemoteSubtitleQuery struct {
	Hash     string
	TMDB     int
	Season   int
	Episode  int
	Year     int
	Release  string
	Language string
	Skip     int
}

func releaseTokens(s string) map[string]bool {
	out := map[string]bool{}
	for _, t := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}) {
		if len(t) > 1 {
			out[t] = true
		}
	}
	return out
}

// RemoteSubtitle returns the best subtitle for an ISP file: exact hash
// matches first, then the TMDB id (plus season and episode) ranked by how
// closely the release name matches the file name. It never writes files.
// An empty result means nothing suitable was found.
func (s *OpenSubtitlesService) RemoteSubtitle(ctx context.Context, q RemoteSubtitleQuery) ([]byte, error) {
	if q.Skip < 0 || q.Skip > 4 || q.Language == "" {
		return nil, nil
	}
	req := SubtitleSearchRequest{Language: q.Language, MovieHash: q.Hash}
	if q.TMDB > 0 {
		if q.Season > 0 && q.Episode > 0 {
			req.ParentTmdbID, req.SeasonNumber, req.EpisodeNumber, req.Type = strconv.Itoa(q.TMDB), q.Season, q.Episode, "episode"
		} else {
			req.TmdbID, req.Type = strconv.Itoa(q.TMDB), "movie"
		}
	} else if q.Hash == "" {
		return nil, nil
	}
	results, err := s.searchSubtitles(ctx, req, 0)
	if err != nil {
		return nil, err
	}
	want := releaseTokens(q.Release)
	type cand struct {
		item  OpenSubtitleItem
		score int
	}
	var list []cand
	for _, r := range results.Data {
		a := r.Attributes
		if a.Language != q.Language || a.AutoTranslation || a.MachineTranslated || a.ForeignPartsOnly || len(a.Files) != 1 || a.Files[0].FileID <= 0 {
			continue
		}
		if q.TMDB > 0 && q.Season > 0 && a.FeatureDetails.FeatureType != "" && !strings.EqualFold(a.FeatureDetails.FeatureType, "episode") {
			continue
		}
		score := 0
		if a.MovieHashMatch {
			score += 1000
		}
		for t := range releaseTokens(a.Release) {
			if want[t] {
				score += 10
			}
		}
		if a.FromTrusted {
			score += 5
		}
		if a.HearingImpaired {
			score -= 3
		}
		list = append(list, cand{r, score})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].item.Attributes.DownloadCount > list[j].item.Attributes.DownloadCount
	})
	if q.Skip >= len(list) {
		return nil, nil
	}
	// A retry of the quota-consuming POST can charge the account twice.
	_, data, err := s.downloadSubtitle(ctx, list[q.Skip].item.Attributes.Files[0].FileID, 0)
	if err != nil {
		return nil, err
	}
	if err = validateSubtitleContent(data, "srt"); err != nil {
		return nil, err
	}
	return data, nil
}
