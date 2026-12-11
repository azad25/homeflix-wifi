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

- **New arrivals**: the newest movies by date added (`created_at`). `video_url` is the
  preview clip when the movie has one, as for the app's tiles.
- **Coming soon**: the Coming Soon lineup (docs/COMING_SOON.md). `video_url` is the
  downloaded trailer once its state is `ready`. Trailers start past the studio cards
  (`video_start`) and play about 30 seconds (`video_duration`).
- Order: new and coming soon alternate, new first; slides with a video come before
  slides that only have art. Slides with no art at all are left out.
- URLs are server-relative (`/api/...`) or absolute TMDB image URLs.

## Title logos for Coming Soon

The Coming Soon refresh now asks TMDB for each title's logo (English first, then
language-free, PNG before SVG) and returns it as `logo_url` on `/api/comingsoon` too.
Existing entries get their logo at the next refresh.
