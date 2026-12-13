package api

import (
	"errors"
	"os"
	"strconv"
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

// Requests from the background queue resolve one film or one entire show.
// Never guess between remakes or ambiguous search results.
func automaticMetadata(tmdb *services.TMDBService) external.Enrich {
	if tmdb == nil || strings.TrimSpace(os.Getenv("TMDB_API_KEY")) == "" {
		return nil
	}
	return func(e external.Entry) (external.Metadata, error) {
		var m external.Metadata
		id := e.TMDB
		if id <= 0 {
			if e.Year <= 0 {
				return m, external.ErrNoMatch
			}
			ids := map[int]bool{}
			match := func(candidate int, name, original, date string, adult bool) {
				if !adult && candidate > 0 && strings.HasPrefix(date, strconv.Itoa(e.Year)+"-") && (sameTitle(e.Title, name) || sameTitle(e.Title, original)) {
					ids[candidate] = true
				}
			}
			if e.Season == nil {
				list, err := tmdb.SearchMoviesOnly(e.Title, 1)
				if err != nil {
					return m, err
				}
				for _, r := range list.Results {
					match(r.ID, r.Title, r.OriginalTitle, r.ReleaseDate, r.Adult)
				}
			} else {
				list, err := tmdb.SearchTVOnly(e.Title, 1)
				if err != nil {
					return m, err
				}
				for _, r := range list.Results {
					match(r.ID, r.Name, r.OriginalName, r.FirstAirDate, r.Adult)
				}
			}
			if len(ids) != 1 {
				return m, external.ErrNoMatch
			}
			for k := range ids {
				id = k
			}
		}
		var credits services.TMDBCredits
		var genres []services.TMDBGenre
		if e.Season == nil {
			f, err := tmdb.GetMovieDetails(id)
			if err != nil {
				return m, err
			}
			if f.ID != id || f.Adult {
				return m, external.ErrNoMatch
			}
			m.Name, m.Overview, m.Date, m.Language, m.Runtime, m.Rating = f.Title, f.Overview, f.ReleaseDate, f.OriginalLanguage, f.Runtime, f.VoteAverage
			m.Poster, m.Backdrop, credits, genres = f.PosterPath, f.BackdropPath, f.Credits, f.Genres
		} else {
			f, err := tmdb.GetTVDetails(id)
			if err != nil {
				return m, err
			}
			if f.ID != id || f.Adult {
				return m, external.ErrNoMatch
			}
			m.Name, m.Overview, m.Date, m.Language, m.Rating = f.Name, f.Overview, f.FirstAirDate, f.OriginalLanguage, f.VoteAverage
			m.Poster, m.Backdrop, credits, genres = f.PosterPath, f.BackdropPath, f.Credits, f.Genres
		}
		var actors, directors, names []string
		for _, p := range credits.Cast {
			if len(actors) >= 6 {
				break
			}
			actors = append(actors, p.Name)
		}
		for _, p := range credits.Crew {
			if p.Job == "Director" && len(directors) < 4 {
				directors = append(directors, p.Name)
			}
		}
		for _, g := range genres {
			names = append(names, g.Name)
		}
		m.MatchID = id
		m.Genres = strings.Join(names, ", ")
		m.Actors = strings.Join(actors, ", ")
		m.Directors = strings.Join(directors, ", ")
		return m, nil
	}
}

func sameTitle(a, b string) bool {
	norm := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	return b != "" && strings.EqualFold(norm(a), norm(b))
}

// tmdbLogo picks a title logo: English first, then language-neutral, then any,
// PNG before other formats, then the highest TMDB vote.
func tmdbLogo(tmdb *services.TMDBService) external.LogoLookup {
	if tmdb == nil || strings.TrimSpace(os.Getenv("TMDB_API_KEY")) == "" {
		return nil
	}
	return func(id int, series bool) (string, error) {
		var images *services.TMDBImagesResponse
		var err error
		if series {
			images, err = tmdb.GetTVImages(id)
		} else {
			images, err = tmdb.GetMovieImages(id)
		}
		if err != nil || images == nil {
			return "", err
		}
		return bestLogo(images.Logos), nil
	}
}

func bestLogo(logos []services.TMDBImage) string {
	rank := func(l services.TMDBImage) int {
		r := 0
		switch l.ISO6391 {
		case "en":
			r = 2
		case "":
			r = 1
		}
		r *= 2
		if strings.HasSuffix(strings.ToLower(l.FilePath), ".png") {
			r++
		}
		return r
	}
	best := -1
	for i, l := range logos {
		if l.FilePath == "" {
			continue
		}
		if best < 0 || rank(l) > rank(logos[best]) || rank(l) == rank(logos[best]) && l.VoteAverage > logos[best].VoteAverage {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return logos[best].FilePath
}

// loopbackBase is this server's own address for ffmpeg reading ISP streams.
func loopbackBase() string {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8252"
	}
	return "http://127.0.0.1:" + port
}
