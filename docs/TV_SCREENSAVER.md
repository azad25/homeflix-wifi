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
      "video_start": 12, "video_duration": 30,      // trailers: play a 30 s highlight
      "isp": true, "trending": true                 // ISP titles only (see below)
    }
  ]
}
```

- **New arrivals**: the newest movies by date added (`created_at`). `video_url` is the
  preview clip when the movie has one, as for the app's tiles.
- **Coming soon**: the Coming Soon lineup (docs/COMING_SOON.md). `video_url` is the
  downloaded trailer once its state is `ready`. Trailers start past the studio cards
  (`video_start`) and play about 30 seconds (`video_duration`).
- **ISP new and trending** (Android TV app only, when the ISP catalog is set up): titles
  from published sources with "Include in TV feed" on, and with artwork, as the TV lists
  show them (best encode of a movie, one slide per series).
  - *New*: the newest additions, in the order of the TV "Recently added" row (day added,
    then year, then newest); a series counts from its latest episode. Up to 12 movies and
    12 series, newest first.
  - *Trending*: the titles that compete for the TV Top 10 (`/api/charts/top10`): what the
    household played most recently, then the best rated. Up to 12 movies and 12 series,
    taking turns. These carry `"trending": true`.
  - Both are `kind: "new"`, so apps that only know `new | coming_soon` show them as new
    arrivals. They carry `"isp": true`; `media_id` is the ID the TV app's lists use
    (a virtual ISP ID, or the local movie when the source prefers local copies, whose
    key is then `new:<id>` so it isn't shown twice). Their key is otherwise `isp:<id>`.
    They have no `video_url` yet, so they show their backdrop and logo.
  - *Proper artwork only*: an ISP title needs both a poster and a backdrop or banner.
    TMDB artwork (matched or loaded details) is taken as it is. The provider's own poster
    or banner is rejected when its file name is a stand-in (no-image, noposter,
    placeholder, default, not-found, coming-soon, spacer, transparent, 1x1, 404, as whole
    words) or a GIF/SVG. Otherwise it is loaded through the artwork cache the TV reads
    from and must be a JPEG, PNG or WebP; a poster at least 200x300 with height 1.3 to
    1.7 times its width, a banner at least 960 wide with width 1.5 to 2.5 times its
    height. Verdicts are kept 12 hours (30 minutes after a failed load); checks run 6 at
    a time within 6 seconds per request. Twice as many titles are read as are kept, to
    make up for rejects.
- Order: the lists take turns, one slide each: ISP new, ISP trending, library new,
  coming soon. Within each list, slides with a video come before slides that only have
  art. A title already shown is skipped. Slides with no art at all are left out.
  Without ISP titles, new and coming soon alternate, new first, as before.
- URLs are server-relative (`/api/...`) or absolute TMDB image URLs.

## Title logos for Coming Soon

The Coming Soon refresh now asks TMDB for each title's logo (English first, then
language-free, PNG before SVG) and returns it as `logo_url` on `/api/comingsoon` too.
Existing entries get their logo at the next refresh.
