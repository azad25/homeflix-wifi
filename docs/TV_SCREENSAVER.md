# TV screen saver feed

The HomeFlix TV app shows a Netflix-style screen saver when it sits idle (nothing
playing, no remote presses for a while, or a movie left paused). It plays trailers
of upcoming titles and clips of movies just added to the library, with the poster,
title logo and the HomeFlix logo.

## `GET /api/screensaver?limit=24`

`limit` is 1 to 60 (default 24). The answer is never cached.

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
      "video_start": 12, "video_duration": 30       // trailers: play a 30 s highlight
    }
  ]
}
```

- **New arrivals** (up to a third of the slides): films that really arrived in the last
  30 days, newest first. `video_url` is the preview clip when the movie has one, as for
  the app's tiles. The TV shows every library slide as NEW ON HOMEFLIX with when it was
  added ("Added 3 days ago", else "Recently added"), so since December 19, 2026 older
  films are not slides at all. `added_at` is when the file really arrived
  (`services.AddedAt`): the earlier of the row's `created_at` and the file's inode change
  time (when it was copied, moved or renamed into place), so a rescan, a rebuilt
  database or a metadata refresh doesn't make an old film new.
- **Coming soon** (about a third, more when TMDB has too few titles): the Coming Soon
  lineup (docs/COMING_SOON.md), trailers first, without titles in TMDB's Animation
  genre. `video_url` is the downloaded trailer
  once its state is `ready`. Trailers start past the studio cards (`video_start`) and
  play about 30 seconds (`video_duration`).
- **Fresh TMDB titles** (the rest; handlers/screensaver_fresh.go, lists rebuilt at most
  every 10 minutes, TMDB answers cached 3 hours): titles the library doesn't have (by
  TMDB ID), as Coming Soon slides (key `soon:<type>:<tmdb id>`, TMDB poster and
  backdrop, no video, `days_until` 0 so the TV shows "Out now"), taking turns from:
  - *Last month*: films released in the last 35 days (TMDB now playing, pages 1-2, and
    a discover query by popularity) and series that started in the last 35 days
    (`release_label` "New Series").
  - *New and trending*: TMDB's trending and popular films and series released in the
    last 18 months, and series with new episodes this week (`release_label` "New
    Episodes", which the TV shows as NEW SEASON).
  - *For you*: films and series of the last 2 years in the household's top 3 genres,
    counted from what was watched (playback progress, recently watched; a series for
    its episodes) and rated 7 or more (counted twice). No history, no "for you" list.
  - News, reality, soap and talk shows are left out of the discover queries.
  - No animation or anime (December 19, 2026): TMDB's Animation genre (16) is left out of
    the discover queries and dropped from every list, and so are Japanese-language
    series (most anime; some carry only Action & Adventure or Sci-Fi & Fantasy).
- Order: new and coming soon alternate, new first; slides with a video come before
  slides that only have art. Slides with no art at all are left out.
- URLs are server-relative (`/api/...`) or absolute TMDB image URLs.

## Title logos for Coming Soon

The Coming Soon refresh now asks TMDB for each title's logo (English first, then
language-free, PNG before SVG) and returns it as `logo_url` on `/api/comingsoon` too.
Existing entries get their logo at the next refresh.
