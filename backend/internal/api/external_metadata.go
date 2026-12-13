package api

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"homeflix-backend/internal/external"
	"homeflix-backend/internal/interfaces"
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
			id = e.Known
		}
		if id <= 0 {
			found, err := findMatch(tmdb, e)
			if err != nil {
				return m, err
			}
			id = found
		}
		var credits services.TMDBCredits
		var genres []services.TMDBGenre
		var videos []services.TMDBVideo
		if e.Season == nil {
			f, err := tmdb.GetMovieDetailsWithExtras(id)
			if err != nil {
				return m, err
			}
			if f.ID != id || f.Adult {
				return m, external.ErrNoMatch
			}
			m.Name, m.Overview, m.Date, m.Language, m.Runtime, m.Rating = f.Title, f.Overview, f.ReleaseDate, f.OriginalLanguage, f.Runtime, f.VoteAverage
			m.Poster, m.Backdrop, credits, genres, videos = f.PosterPath, f.BackdropPath, f.Credits, f.Genres, f.Videos.Results
		} else {
			f, err := tmdb.GetTVDetails(id)
			if err != nil {
				return m, err
			}
			if f.ID != id || f.Adult {
				return m, external.ErrNoMatch
			}
			m.Name, m.Overview, m.Date, m.Language, m.Rating = f.Name, f.Overview, f.FirstAirDate, f.OriginalLanguage, f.VoteAverage
			m.Poster, m.Backdrop, credits, genres, videos = f.PosterPath, f.BackdropPath, f.Credits, f.Genres, f.Videos.Results
			m.Episodes = seriesEpisodes(tmdb, id, e.Seasons, f.Seasons)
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
		m.Trailer = bestTrailer(videos)
		m.People = castJSON(credits)
		return m, nil
	}
}

// findMatch searches TMDB for one title. Titles compare without case,
// accents, punctuation, "&"/"and" or a leading "The". The release year must
// match, or be one year off when no candidate has the exact year. Several
// candidates are accepted only when one is far better known than the rest.
func findMatch(tmdb *services.TMDBService, e external.Entry) (int, error) {
	if e.Year <= 0 {
		return 0, external.ErrNoMatch
	}
	queries := []string{e.Title}
	if q := searchTitle(e.Title); q != "" && q != e.Title {
		queries = append(queries, q)
	}
	for _, query := range queries {
		var found []candidate
		if e.Season == nil {
			list, err := tmdb.SearchMoviesOnly(query, 1)
			if err != nil {
				return 0, err
			}
			for _, r := range list.Results {
				if !r.Adult {
					found = append(found, candidate{r.ID, []string{r.Title, r.OriginalTitle}, r.ReleaseDate, r.VoteCount})
				}
			}
		} else {
			list, err := tmdb.SearchTVOnly(query, 1)
			if err != nil {
				return 0, err
			}
			for _, r := range list.Results {
				found = append(found, candidate{r.ID, []string{r.Name, r.OriginalName}, r.FirstAirDate, r.VoteCount})
			}
		}
		if id := pickMatch(e.Title, e.Year, found); id > 0 {
			return id, nil
		}
	}
	return 0, external.ErrNoMatch
}

type candidate struct {
	id    int
	names []string
	date  string
	votes int
}

func pickMatch(title string, year int, found []candidate) int {
	want := map[string]bool{}
	for _, t := range []string{title, searchTitle(title)} {
		if n := normTitle(t); n != "" {
			want[n] = true
		}
	}
	if len(want) == 0 {
		return 0
	}
	byGap := map[int][]candidate{}
	seen := map[int]bool{}
	for _, c := range found {
		if c.id <= 0 || seen[c.id] || len(c.date) < 4 {
			continue
		}
		y, err := strconv.Atoi(c.date[:4])
		if err != nil {
			continue
		}
		gap := y - year
		if gap < 0 {
			gap = -gap
		}
		if gap > 1 {
			continue
		}
		for _, n := range c.names {
			if n != "" && want[normTitle(n)] {
				seen[c.id] = true
				byGap[gap] = append(byGap[gap], c)
				break
			}
		}
	}
	for gap := 0; gap <= 1; gap++ {
		list := byGap[gap]
		switch {
		case len(list) == 1:
			return list[0].id
		case len(list) > 1:
			sort.Slice(list, func(i, j int) bool { return list[i].votes > list[j].votes })
			if list[0].votes >= 50 && list[0].votes >= 5*list[1].votes {
				return list[0].id
			}
			return 0
		}
	}
	return 0
}

var (
	yearSuffix   = regexp.MustCompile(`[\s._-]*[\(\[]?(19|20)\d{2}[\)\]]?\s*$`)
	releaseNoise = regexp.MustCompile(`(?i)[\s._-]+(2160p|1080p|720p|480p|4k|uhd|hdrip|web-?dl|webrip|bluray|brrip|dvdrip|hdtc|hdcam|camrip|x264|x265|hevc|dual audio|hindi dubbed|bangla dubbed|dubbed|uncut|extended)\b.*$`)
)

// searchTitle drops a trailing year and release tags that providers append.
func searchTitle(title string) string {
	t := strings.TrimSpace(releaseNoise.ReplaceAllString(title, ""))
	t = strings.TrimSpace(yearSuffix.ReplaceAllString(t, ""))
	if t == "" {
		return strings.TrimSpace(title)
	}
	return t
}

func normTitle(s string) string {
	decomposed := norm.NFKD.String(strings.ToLower(s))
	var b strings.Builder
	space := true
	for _, r := range decomposed {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case r == '&':
			if !space {
				b.WriteByte(' ')
			}
			b.WriteString("and ")
			space = true
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			space = false
		case r == '\'' || r == '’':
			// "Ocean's" and "Oceans" are the same title.
		default:
			if !space {
				b.WriteByte(' ')
				space = true
			}
		}
	}
	out := strings.TrimSpace(b.String())
	return strings.TrimPrefix(out, "the ")
}

// bestTrailer picks an official YouTube trailer, then any trailer, then a teaser.
func bestTrailer(videos []services.TMDBVideo) string {
	rank := func(v services.TMDBVideo) int {
		if v.Site != "YouTube" || v.Key == "" {
			return 0
		}
		r := 0
		switch v.Type {
		case "Trailer":
			r = 4
		case "Teaser":
			r = 2
		default:
			return 0
		}
		if v.Official {
			r++
		}
		return r
	}
	best := ""
	top := 0
	for _, v := range videos {
		if r := rank(v); r > top {
			best, top = v.Key, r
		}
	}
	return best
}

// castJSON stores cast and directors in the shape the apps read from
// /media/:id/cast-images for local titles.
func castJSON(credits services.TMDBCredits) string {
	image := func(path string) string {
		if path == "" {
			return ""
		}
		return "https://image.tmdb.org/t/p/w185" + path
	}
	cast := []services.CastMember{}
	for _, p := range credits.Cast {
		if len(cast) >= 15 {
			break
		}
		cast = append(cast, services.CastMember{ID: p.ID, Name: p.Name, Character: p.Character, ImageURL: image(p.ProfilePath), Order: p.Order})
	}
	crew := []services.CrewMember{}
	for _, p := range credits.Crew {
		if (p.Job == "Director" || p.Job == "Executive Producer") && len(crew) < 6 {
			crew = append(crew, services.CrewMember{ID: p.ID, Name: p.Name, Job: p.Job, ImageURL: image(p.ProfilePath)})
		}
	}
	if len(cast) == 0 && len(crew) == 0 {
		return ""
	}
	out, err := json.Marshal(map[string]any{"cast": cast, "crew": crew})
	if err != nil {
		return ""
	}
	return string(out)
}

// seriesEpisodes loads TMDB episode names and stills for the seasons the
// provider carries, twenty seasons per request.
func seriesEpisodes(tmdb *services.TMDBService, id int, carried []int, listed []interfaces.TMDBSeason) []external.EpisodeInfo {
	known := map[int]bool{}
	for _, s := range listed {
		known[s.SeasonNumber] = true
	}
	var want []int
	for _, n := range carried {
		if n >= 0 && (len(known) == 0 || known[n]) {
			want = append(want, n)
		}
	}
	var out []external.EpisodeInfo
	for len(want) > 0 {
		batch := want[:min(len(want), 20)]
		want = want[len(batch):]
		seasons, err := tmdb.GetMultipleSeasonsOptimized(id, batch)
		if err != nil {
			continue
		}
		for _, n := range batch {
			season := seasons[n]
			if season == nil {
				continue
			}
			for _, ep := range season.Episodes {
				out = append(out, external.EpisodeInfo{Season: n, Episode: ep.EpisodeNumber, Name: ep.Name, Overview: ep.Overview, Still: ep.StillPath, Date: ep.AirDate, Runtime: ep.Runtime, Rating: ep.VoteAverage})
			}
		}
	}
	return out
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
