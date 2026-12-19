package handlers

import (
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"homeflix-backend/internal/models"
	"homeflix-backend/internal/services"
	"homeflix-backend/internal/services/screensaver"
)

// Fresh TMDB titles for the screen saver (see docs/TV_SCREENSAVER.md): what
// came out in the last month, what is new and trending now, and new titles
// in the genres the household watches most. These are titles to look forward
// to, not titles in the library, so they are Coming Soon slides (the TV shows
// "Out now" for a release date that has passed). A title the library or an
// ISP source has gets that slide instead (the handler dedupes them).
const (
	saverFreshTTL     = 10 * time.Minute
	saverMonthDays    = 35  // "released in the last month"
	saverNewDays      = 540 // trending and popular titles count as new for about 18 months
	saverForYouDays   = 730 // "for you" picks: the last two years
	saverPrefGenres   = 3   // genres asked for in the "for you" lists
	saverFreshBudget  = 3 * time.Second
	saverPrefsHistory = 400 // most recent watched titles read for preferences
)

// TMDB genre ids by lower-case name (and the library's spellings of them).
var tmdbMovieGenre = map[string]int{
	"action": 28, "adventure": 12, "animation": 16, "comedy": 35, "crime": 80, "documentary": 99, "drama": 18,
	"family": 10751, "fantasy": 14, "history": 36, "horror": 27, "music": 10402, "mystery": 9648, "romance": 10749,
	"science fiction": 878, "sci-fi": 878, "scifi": 878, "tv movie": 10770, "thriller": 53, "war": 10752, "western": 37,
	"action & adventure": 28, "sci-fi & fantasy": 878, "war & politics": 10752, "kids": 10751,
}

var tmdbTVGenre = map[string]int{
	"action & adventure": 10759, "action": 10759, "adventure": 10759, "animation": 16, "comedy": 35, "crime": 80,
	"documentary": 99, "drama": 18, "family": 10751, "kids": 10762, "mystery": 9648, "news": 10763, "reality": 10764,
	"sci-fi & fantasy": 10765, "science fiction": 10765, "sci-fi": 10765, "scifi": 10765, "fantasy": 10765,
	"soap": 10766, "talk": 10767, "war & politics": 10768, "war": 10768, "western": 37,
}

// Names shown on a slide for TMDB genre ids.
var tmdbGenreName = map[int]string{
	28: "Action", 12: "Adventure", 16: "Animation", 35: "Comedy", 80: "Crime", 99: "Documentary", 18: "Drama",
	10751: "Family", 14: "Fantasy", 36: "History", 27: "Horror", 10402: "Music", 9648: "Mystery", 10749: "Romance",
	878: "Sci-Fi", 10770: "TV Movie", 53: "Thriller", 10752: "War", 37: "Western", 10759: "Action & Adventure",
	10762: "Kids", 10763: "News", 10764: "Reality", 10765: "Sci-Fi & Fantasy", 10766: "Soap", 10767: "Talk",
	10768: "War & Politics",
}

// saverPrefs are the TMDB genres the household watches most, best first.
type saverPrefs struct{ Movie, TV []int }

func (p saverPrefs) key() string {
	var b strings.Builder
	for _, id := range p.Movie {
		b.WriteString("m" + strconv.Itoa(id))
	}
	for _, id := range p.TV {
		b.WriteString("t" + strconv.Itoa(id))
	}
	return b.String()
}

// prefsFromCounts turns genre name counts into the top TMDB genres.
func prefsFromCounts(counts map[string]int) saverPrefs {
	pick := func(table map[string]int) []int {
		score := map[int]int{}
		for name, n := range counts {
			if id, ok := table[strings.ToLower(strings.TrimSpace(name))]; ok && n > 0 {
				score[id] += n
			}
		}
		ids := make([]int, 0, len(score))
		for id := range score {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(a, b int) bool {
			if score[ids[a]] != score[ids[b]] {
				return score[ids[a]] > score[ids[b]]
			}
			return ids[a] < ids[b]
		})
		if len(ids) > saverPrefGenres {
			ids = ids[:saverPrefGenres]
		}
		return ids
	}
	return saverPrefs{Movie: pick(tmdbMovieGenre), TV: pick(tmdbTVGenre)}
}

var saverGenreCache struct {
	mu     sync.Mutex
	until  time.Time
	counts map[string]int
}

// saverGenreCounts counts the genres of what the household watched in the
// library (films, and the series of episodes) and of what it rated 7 or more
// (counted twice). Built at most every saverFreshTTL. The caller may add to a
// copy (the ISP branch adds what was played on the ISP).
func saverGenreCounts(media *services.MediaService) map[string]int {
	saverGenreCache.mu.Lock()
	defer saverGenreCache.mu.Unlock()
	if time.Now().Before(saverGenreCache.until) {
		return copyCounts(saverGenreCache.counts)
	}
	counts := map[string]int{}
	if media != nil && media.DBManager != nil {
		_ = media.DBManager.WithReadOnly(func(db *gorm.DB) error {
			countWatchedGenres(db, counts)
			return nil
		})
	}
	saverGenreCache.counts, saverGenreCache.until = counts, time.Now().Add(saverFreshTTL)
	return copyCounts(counts)
}

func distinctIDs(ids []uint) []uint {
	seen := map[uint]bool{}
	out := ids[:0:0]
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func copyCounts(m map[string]int) map[string]int {
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func countWatchedGenres(db *gorm.DB, counts map[string]int) {
	var watched []uint
	db.Model(&models.PlaybackProgress{}).Order("last_watched DESC").Limit(saverPrefsHistory).Pluck("media_id", &watched)
	var recent []uint
	db.Model(&models.RecentlyWatched{}).Order("watched_at DESC").Limit(saverPrefsHistory).Pluck("media_id", &recent)
	var rated []uint
	db.Model(&models.UserRating{}).Where("rating >= ?", 7).Pluck("media_id", &rated)
	add := func(ids []uint, weight int) {
		ids = distinctIDs(ids)
		for start := 0; start < len(ids); start += 400 {
			chunk := ids[start:min(start+400, len(ids))]
			type row struct {
				Name string
				N    int
			}
			var rows []row
			db.Raw(`SELECT g.name AS name, COUNT(*) AS n FROM media_genres mg JOIN genres g ON g.id = mg.genre_id
				WHERE mg.media_id IN ? GROUP BY g.name`, chunk).Scan(&rows)
			var seriesIDs []uint
			db.Model(&models.Media{}).Where("id IN ? AND series_id IS NOT NULL AND series_id > 0", chunk).Distinct("series_id").Pluck("series_id", &seriesIDs)
			if len(seriesIDs) > 0 {
				var more []row
				db.Raw(`SELECT g.name AS name, COUNT(*) AS n FROM series_genres sg JOIN genres g ON g.id = sg.genre_id
					WHERE sg.series_id IN ? GROUP BY g.name`, seriesIDs).Scan(&more)
				rows = append(rows, more...)
			}
			for _, r := range rows {
				counts[r.Name] += r.N * weight
			}
		}
	}
	add(append(watched, recent...), 1)
	add(rated, 2)
}

// freshSaver holds the fresh TMDB lists, highest priority first.
type freshSaver struct {
	Month, Fresh, ForYou []screensaver.Item
}

var freshSaverCache struct {
	mu    sync.Mutex
	until time.Time
	key   string
	lists freshSaver
}

// freshSaverLists returns the fresh TMDB lists for these preferences, built
// at most every saverFreshTTL (TMDB answers themselves are cached for hours).
func freshSaverLists(tmdb *services.TMDBService, prefs saverPrefs) freshSaver {
	if tmdb == nil {
		return freshSaver{}
	}
	freshSaverCache.mu.Lock()
	defer freshSaverCache.mu.Unlock()
	if time.Now().Before(freshSaverCache.until) && freshSaverCache.key == prefs.key() {
		return freshSaverCache.lists
	}
	lists, complete := buildFreshSaver(tmdb, prefs, time.Now())
	ttl := saverFreshTTL
	if !complete {
		ttl = time.Minute // try the slow lists again soon
	}
	freshSaverCache.lists, freshSaverCache.key, freshSaverCache.until = lists, prefs.key(), time.Now().Add(ttl)
	return lists
}

type freshQuery struct {
	list   int // 0 month, 1 fresh, 2 for you
	media  string
	label  string // release label for series ("New Series", "New Episodes")
	maxAge int    // days since release; 0 = any
	run    func() ([]services.ShelfItem, error)
}

func buildFreshSaver(tmdb *services.TMDBService, prefs saverPrefs, now time.Time) (freshSaver, bool) {
	day := func(d int) string { return now.AddDate(0, 0, -d).Format("2006-01-02") }
	today := now.Format("2006-01-02")
	shelf := func(name string, page int) func() ([]services.ShelfItem, error) {
		return func() ([]services.ShelfItem, error) {
			items, _, err := tmdb.Shelf(name, page)
			return items, err
		}
	}
	discover := func(media string, q url.Values) func() ([]services.ShelfItem, error) {
		return func() ([]services.ShelfItem, error) { return tmdb.Discover(media, q) }
	}
	dateKey := map[string]string{"movie": "primary_release_date", "tv": "first_air_date"}
	recentQ := func(media string, days, page int, genres []int, minVotes int) url.Values {
		q := url.Values{
			"sort_by":               {"popularity.desc"},
			dateKey[media] + ".gte": {day(days)},
			dateKey[media] + ".lte": {today},
			"include_adult":         {"false"},
			"vote_count.gte":        {strconv.Itoa(minVotes)},
			"page":                  {strconv.Itoa(page)},
			"language":              {"en-US"},
			"without_genres":        {"16,10763,10764,10766,10767"}, // animation, news, reality, soap, talk
		}
		if len(genres) > 0 {
			parts := make([]string, len(genres))
			for i, g := range genres {
				parts[i] = strconv.Itoa(g)
			}
			q.Set("with_genres", strings.Join(parts, "|"))
		}
		return q
	}

	queries := []freshQuery{
		// Released in the last month.
		{0, "movie", "", saverMonthDays, shelf("now-playing", 1)},
		{0, "movie", "", saverMonthDays, shelf("now-playing", 2)},
		{0, "movie", "", saverMonthDays, discover("movie", recentQ("movie", saverMonthDays, 1, nil, 10))},
		{0, "tv", "New Series", saverMonthDays, discover("tv", recentQ("tv", saverMonthDays, 1, nil, 5))},
		// New and trending now.
		{1, "movie", "", saverNewDays, shelf("trending-movies", 1)},
		{1, "movie", "", saverNewDays, shelf("popular-movies", 1)},
		{1, "tv", "New Series", saverNewDays, shelf("trending-tv", 1)},
		{1, "tv", "New Series", saverNewDays, shelf("popular-tv", 1)},
		{1, "tv", "New Episodes", 0, shelf("on-the-air", 1)},
	}
	if len(prefs.Movie) > 0 {
		queries = append(queries,
			freshQuery{2, "movie", "", saverForYouDays, discover("movie", recentQ("movie", saverForYouDays, 1, prefs.Movie, 100))},
			freshQuery{2, "movie", "", saverForYouDays, discover("movie", recentQ("movie", saverForYouDays, 2, prefs.Movie, 100))})
	}
	if len(prefs.TV) > 0 {
		queries = append(queries,
			freshQuery{2, "tv", "New Series", saverForYouDays, discover("tv", recentQ("tv", saverForYouDays, 1, prefs.TV, 50))})
	}

	type answer struct {
		i     int
		items []services.ShelfItem
	}
	done := make(chan answer, len(queries))
	for i, q := range queries {
		go func(i int, run func() ([]services.ShelfItem, error)) {
			items, _ := run()
			done <- answer{i, items}
		}(i, q.run)
	}
	got := make([][]services.ShelfItem, len(queries))
	complete := true
	timeout := time.After(saverFreshBudget)
wait:
	for range queries {
		select {
		case a := <-done:
			got[a.i] = a.items
		case <-timeout:
			complete = false
			break wait
		}
	}

	var out freshSaver
	lists := []*[]screensaver.Item{&out.Month, &out.Fresh, &out.ForYou}
	for i, q := range queries {
		for _, s := range got[i] {
			// No animation or anime among the TMDB titles (Ferdous, December 2026).
			if s.MediaType != q.media || s.IsAnimation() {
				continue
			}
			if q.maxAge > 0 && !releasedWithin(s.Date, q.maxAge, now) {
				continue
			}
			label := q.label
			if label == "New Series" && !releasedWithin(s.Date, saverNewDays, now) {
				label = ""
			}
			if it, ok := tmdbSaverSlide(s, label, now); ok {
				*lists[q.list] = append(*lists[q.list], it)
			}
		}
	}
	return out, complete
}

// releasedWithin: the date (YYYY-MM-DD) has passed and is at most days ago.
func releasedWithin(date string, days int, now time.Time) bool {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return false
	}
	age := now.Sub(t)
	return age >= 0 && age <= time.Duration(days)*24*time.Hour
}

// tmdbSaverSlide is a TMDB title the library doesn't have yet as a Coming
// Soon slide: TMDB poster and backdrop (they belong together), no video.
func tmdbSaverSlide(s services.ShelfItem, label string, now time.Time) (screensaver.Item, bool) {
	poster, backdrop := tmdbImg(s.PosterPath, "w500"), tmdbImg(s.BackdropPath, "w1280")
	title := strings.TrimSpace(s.Title)
	if title == "" || poster == "" || backdrop == "" || len(s.Date) < 10 {
		return screensaver.Item{}, false
	}
	it := screensaver.Item{
		Key: "soon:" + s.MediaType + ":" + strconv.Itoa(s.ID), Kind: screensaver.KindComingSoon, MediaType: s.MediaType,
		TMDBID: s.ID, Title: title, Overview: strings.TrimSpace(s.Overview), Rating: s.Rating,
		ReleaseDate: s.Date, PosterURL: poster, BackdropURL: backdrop, Genres: []string{},
	}
	if s.MediaType == "tv" {
		it.ReleaseLabel = label
	}
	it.Year, _ = strconv.Atoi(s.Date[:4])
	if t, err := time.Parse("2006-01-02", s.Date); err == nil && t.After(now) {
		it.DaysUntil = int(t.Sub(now).Hours()/24) + 1
	}
	for _, g := range s.GenreIDs {
		if name, ok := tmdbGenreName[g]; ok && len(it.Genres) < 3 {
			it.Genres = append(it.Genres, name)
		}
	}
	return it, true
}
