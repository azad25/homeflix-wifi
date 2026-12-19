# TV screen saver feed

The HomeFlix TV app shows a Netflix-style screen saver when it sits idle (nothing
playing, no remote presses for a while, or a movie left paused). It plays trailers
of upcoming titles and clips of movies just added to the library, with the poster,
title logo and the HomeFlix logo.

## `GET /api/screensaver?limit=24`

`limit` is 1 to 400 (default 24). The Android TV app (`okhttp/…` or `homeflix-tv/…`
User-Agent) reads one answer per screen saver run and loops it, so it always gets the
whole rotation, up to 400 slides (roughly two hours before a slide comes round again),
whatever limit it asks for. Each answer is a new shuffle and is never cached by
clients; it is sent gzipped when the client accepts gzip and it is over 4 KB.

```json
{
  "items": [
    {
      "key": "new:812",              // stable per slide
      "kind": "new",                 // new | coming_soon
      "media_type": "movie",         // movie | tv
      "media_id": 812,               // library id (new only)
      "tmdb_id": 693134,
      "title": "…", "tagline": "…", "overview": "…",
      "year": 2026, "rating": 7.8, "certification": "PG-13",
      "genres": ["Action", "Sci-Fi"],
      "added_at": "2026-12-10T18:22:04Z",          // new only
      "release_date": "2027-02-12",                 // coming_soon only
      "release_label": "Season 3", "days_until": 63, // coming_soon only
      "poster_url": "/api/posters/812",
      "backdrop_url": "/api/backdrops/812",
      "logo_url": "/api/logos/812.png",
      "video_url": "/api/preview-clips/812",
      "video_start": 12, "video_duration": 30,      // trailers: play a 30 s highlight
      "isp": true, "trending": true                 // ISP titles only (see below)
    }
  ]
}
```

- **Library** (each list rebuilt at most every 10 minutes). The TV app shows every
  library slide as NEW ON HOMEFLIX with when it was added ("Added 3 days ago", else
  "Recently added"), so since December 19, 2026 only titles that really arrived in the
  last 30 days are library slides:
  - *New arrivals*: up to 30 films whose file arrived in the last 30 days, newest first.
    `video_url` is the preview clip when the film has one, as for the app's tiles.
  - *New episodes*: up to 20 series that got an episode in the last 30 days (key
    `series:<id>`), by their newest episode.
  `added_at` is when the file really arrived (`services.AddedAt`): the earlier of the
  row's `created_at` and the file's inode change time (when it was copied, moved or
  renamed into place). A rescan, a rebuilt database or a metadata refresh can give an
  old file a new row; the file keeps its own time, so it isn't shown as new. Older
  library titles (best rated, every genre, random picks, trending) are no longer
  screen saver slides: the TV would call them "Recently added". New TMDB titles fill
  the rotation instead.
  Library slides are `kind: "new"`. Each needs a proper poster and backdrop: a local image
  file that passes the artwork rule below, or a TMDB image URL. When a film or series has
  both a TMDB poster and a TMDB backdrop, those are used (one TMDB entry, so they always
  belong together); downloaded files are the fallback, since some come from a search by
  title. Adult titles are left out.
- **Coming soon**: the Coming Soon lineup (docs/COMING_SOON.md). `video_url` is the
  downloaded trailer once its state is `ready`. Trailers start past the studio cards
  (`video_start`) and play about 30 seconds (`video_duration`). Plus films on TMDB's
  upcoming list with a release date still ahead (art only, no trailer). Titles in TMDB's
  Animation genre are left out.
- **Fresh TMDB titles** (handlers/screensaver_fresh.go; lists rebuilt at most every 10
  minutes, TMDB answers cached 3 hours, 3 seconds per rebuild, a list that is late is
  tried again after a minute). Titles the library doesn't have, as Coming Soon slides
  (key `soon:<type>:<tmdb id>`, TMDB poster and backdrop, no video). Their release date
  has passed, so `days_until` is 0 and the TV shows "Out now".
  - *Last month*: films released in the last 35 days (TMDB now playing, pages 1-2, and
    a discover query by popularity), and series that started in the last 35 days
    (`release_label` "New Series").
  - *New and trending*: TMDB's trending and popular films and series released in the
    last 18 months, and series with new episodes this week (TMDB on the air,
    `release_label` "New Episodes", which the TV shows as NEW SEASON).
  - *For you*: films (2 pages) and series of the last 2 years in the household's top 3
    genres, most popular first. Genres are counted from what was watched in the library
    (playback progress and recently watched; a series for its episodes), what was rated
    7 or more (counted twice) and, on the TV, what was played on the ISP. No history,
    no "for you" list.
  - News, reality, soap and talk shows are left out of the discover queries.
  - No animation or anime (December 19, 2026): TMDB's Animation genre (16) is left out of
    the discover queries and dropped from every list, and so are Japanese-language
    series (most anime; some carry only Action & Adventure or Sci-Fi & Fantasy).
- **ISP new and trending** (Android TV app only, when the ISP catalog is set up): titles
  from published sources with "Include in TV feed" on, and with artwork, as the TV lists
  show them (best encode of a movie, one slide per series). The feed is kept 10 minutes
  (1 minute when artwork checks ran out of time).
  - *New*: the newest additions, in the order of the TV "Recently added" row (day added,
    then year, then newest); a series counts from its latest episode. Up to 40 movies and
    40 series, newest first.
  - *Trending*: the titles that compete for the TV Top 10 (`/api/charts/top10`) apart
    from what the household played: the best rated, then the newest. Up to 40 movies and
    40 series, taking turns. These carry `"trending": true`.
  - Both are `kind: "new"`, so apps that only know `new | coming_soon` show them as new
    arrivals. They carry `"isp": true`; `media_id` is the ID the TV app's lists use
    (a virtual ISP ID, or the local movie when the source prefers local copies, whose
    key is then `new:<id>` so it isn't shown twice). Their key is otherwise `isp:<id>`.
    They have no `video_url` yet, so they show their backdrop and logo. A local-copy
    movie gets the local film's own slide (title, poster, backdrop, logo); when that
    film is gone or lacks artwork it is left out.
  - *One title's data*: a slide's name, poster, backdrop and title logo describe the same
    title (external/screensaver_match.go). The automatic TMDB match is found by searching
    TMDB for the ISP's title and is sometimes another film. It is used only when it
    agrees with the ISP row: the same TMDB ID when the ISP gave one, else the same title
    (ignoring case, punctuation, spaces, a leading "the" and a trailing year) and, for
    films, a year within one. Otherwise the slide shows the ISP's own title, poster and
    banner, with no TMDB logo, overview or ID. With a trusted match the TMDB poster is
    used (it loads more reliably than the ISP's copy).
  - *Proper artwork only*: an ISP title needs both a poster and a backdrop or banner.
    TMDB artwork (matched or loaded details) is taken as it is. The provider's own poster
    or banner is rejected when its file name is a stand-in (no-image, noposter,
    placeholder, default, not-found, coming-soon, spacer, transparent, 1x1, 404, as whole
    words) or a GIF/SVG. Otherwise it is loaded through the artwork cache the TV reads
    from and must be a JPEG, PNG or WebP; a poster at least 200x300 with height 1.3 to
    1.7 times its width, a banner at least 960 wide with width 1.5 to 2.5 times its
    height. Verdicts are kept 12 hours (30 minutes after a failed load); checks run 6 at
    a time within 3 seconds per request. Twice as many titles are read as are kept, to
    make up for rejects.
- **Nothing played**: titles the household has played or started are left out of every
  list: library films and series with playback progress (continue watching) or in
  recently watched (a series when any episode is), and ISP titles with a saved position
  or a play (any episode for a series). The same titles' copies from other sources (same
  key, TMDB ID, or title + year + type) are left out too, Coming Soon included.
- **Complete slides only**: a slide without a key, title, poster or backdrop is dropped
  before the rotation is built (the TV would draw an empty card).
- Each title once: a title in an earlier list is left out of the later ones (same key,
  same TMDB ID, or same title, year and type). The order is library (as listed above),
  ISP new, ISP trending, Coming Soon, TMDB upcoming, then the fresh TMDB lists (last
  month, new and trending, for you). So a fresh title the library or an ISP source has
  shows as that slide. A Coming Soon series is only
  compared with other Coming Soon slides, so a library series still gets its new-season
  trailer.
- Rotation: every list is shuffled, then slides are taken from the lists in proportion
  to their sizes, so each list keeps turning up from the first slide to the last. When
  there are more slides than the limit, every list is sampled evenly. Slides with no
  art at all are dropped.
- Artwork rule for local files and ISP provider images: not a stand-in by file name
  (no-image, placeholder, default, not-found, 1x1, 404 and the like, or GIF/SVG), a
  JPEG, PNG or WebP, a poster at least 200x300 with height 1.3 to 1.7 times its width,
  a backdrop at least 960 wide with width 1.5 to 2.5 times its height. TMDB images are
  accepted as they are.
- URLs are server-relative (`/api/...`) or absolute TMDB image URLs.

## Title logos for Coming Soon

The Coming Soon refresh now asks TMDB for each title's logo (English first, then
language-free, PNG before SVG) and returns it as `logo_url` on `/api/comingsoon` too.
Existing entries get their logo at the next refresh.
