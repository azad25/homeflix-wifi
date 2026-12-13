package services

import "context"

// ExactSubtitle never falls through to the local matcher's title search or
// writes to media tables. An empty result means there was no verified file.
func (s *OpenSubtitlesService) ExactSubtitle(ctx context.Context, hash, language string) ([]byte, error) {
	results, err := s.searchSubtitles(ctx, SubtitleSearchRequest{MovieHash: hash, Language: language}, 0)
	if err != nil {
		return nil, err
	}
	candidates := OpenSubtitlesSearchResult{}
	for _, r := range results.Data {
		a := r.Attributes
		if a.Language == language && !a.AutoTranslation && !a.ForeignPartsOnly && len(a.Files) == 1 && a.Files[0].FileID > 0 {
			candidates.Data = append(candidates.Data, r)
		}
	}
	best := pickBestHashMatch(&candidates)
	if best == nil {
		return nil, nil
	}
	// A retry of the quota-consuming POST can charge the account twice.
	_, data, err := s.downloadSubtitle(ctx, best.Attributes.Files[0].FileID, 0)
	if err != nil {
		return nil, err
	}
	if err = validateSubtitleContent(data, "srt"); err != nil {
		return nil, err
	}
	return data, nil
}
