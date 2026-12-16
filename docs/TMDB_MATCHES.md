# TMDB titles you already have

A TMDB title can be the same title as a movie or series in the HomeFlix library or in
an ISP catalog. The server looks for both, so the apps can open the copy you can play
and keep the TMDB page as the fallback.

## How a match is found

1. **TMDB id.** Library movies and series by `tmdb_id`. ISP titles by their own TMDB id,
   the automatic TMDB match, or details loaded by hand. Movies and series are matched
   separately (TMDB movie 23 is not TV series 23).
2. **Title + year + type**, only when the id finds nothing. Titles are compared whole
   after folding case and punctuation ("Spider-Man: No Way Home" = "spider man no way
   home"); nothing else is dropped, so "The Office" is not "Office". The year must be
   the same (movie release year, series first-air year). A candidate already matched to
   a different TMDB id is never taken. The TMDB original title is tried too.

ISP titles come from published, online sources with artwork; for the Android TV app
only sources with "Include in TV feed" on. A movie opens its best version, or the local
copy when the source prefers local copies; an episode opens its series.

## Where it shows

- `GET /api/tmdb-movie/:id?type=movie|tv` adds:

  ```json
  "homeflix": {
    "local": {"id": 812, "type": "movie", "href": "/movie/812", "title": "…", "matched_by": "tmdb"},
    "isp":   {"id": 1600000046, "type": "movie", "href": "/movie/1600000046", "title": "…",
              "provider": "BDIX", "source_id": 1, "item_id": 23, "matched_by": "title"}
  }
  ```

  Either is `null` when there is no match. `isp.id` is the ID the apps' lists use; it is
  0 when the ISP catalog can't hand out virtual IDs, and `href` is then the ISP page
  `/isp/<source>/<item>`. The web TMDB page shows a small **In Library** and/or
  **On <provider>** button for these.
- `GET /api/tmdb/shelf/:name` items add `isp_href` and `isp_id` (by TMDB id) next to
  `local_id`. The web shelves open the library copy first, then the ISP one, then the
  TMDB page.
