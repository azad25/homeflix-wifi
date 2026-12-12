package api

import (
	"errors"
	"strings"

	"homeflix-backend/internal/external"
	"homeflix-backend/internal/services"
)

func externalMetadata(tmdb *services.TMDBService) external.Enrich {
	if tmdb == nil {
		return nil
	}
	return func(e external.Entry) (external.Metadata, error) {
		var m external.Metadata
		var genres []services.TMDBGenre
		if e.Season == nil {
			film, err := tmdb.GetMovieDetails(e.TMDB)
			if err != nil || film == nil || film.ID != e.TMDB {
				return m, errors.New("movie details unavailable")
			}
			m.Name, m.Overview, m.Date = film.Title, film.Overview, film.ReleaseDate
			m.Poster, m.Backdrop = film.PosterPath, film.BackdropPath
			m.Language, m.Runtime, m.Rating = film.OriginalLanguage, film.Runtime, film.VoteAverage
			genres = film.Genres
		} else {
			show, err := tmdb.GetTVDetails(e.TMDB)
			if err != nil || show == nil || show.ID != e.TMDB {
				return m, errors.New("series details unavailable")
			}
			ep, err := tmdb.GetEpisodeDetails(e.TMDB, *e.Season, *e.Episode)
			if err != nil || ep == nil || ep.SeasonNumber != *e.Season || ep.EpisodeNumber != *e.Episode || (ep.ShowID != 0 && ep.ShowID != e.TMDB) {
				return m, errors.New("episode details unavailable")
			}
			m.Name, m.Overview, m.Date = ep.Name, ep.Overview, ep.AirDate
			m.Poster, m.Backdrop, m.Still = show.PosterPath, show.BackdropPath, ep.StillPath
			m.Language, m.Runtime, m.Rating = show.OriginalLanguage, ep.Runtime, ep.VoteAverage
			genres = show.Genres
		}
		names := make([]string, 0, len(genres))
		for _, g := range genres {
			names = append(names, g.Name)
		}
		m.Genres = strings.Join(names, " · ")
		return m, nil
	}
}
