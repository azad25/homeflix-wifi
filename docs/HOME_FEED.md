# Home feed

The web Home page's hero and rows come from one scored list:
`GET /api/home/feed?limit=20&isp=1`.

## Score

Every title gets a score from 0 to 1:

| Part    | Weight | What it measures |
|---------|--------|------------------|
| fresh   | 0.30   | How new the release is. Half the points go every year. |
| added   | 0.20   | How recently it arrived here. Half the points go every 2 weeks. For a series, its newest episode counts. |
| taste   | 0.25   | How close it is to what the household watches and rates (the same profile as /api/recommendations/for-you), plus a bonus for the next part of a franchise being watched. |
| quality | 0.15   | Its rating (unrated counts as 5.5). |
| trend   | 0.10   | 1 when TMDB lists it as trending this week, else its TMDB popularity. |

With nothing watched yet, the taste points go to the others
(fresh 0.40, added 0.25, quality 0.20, trend 0.15).

Titles released more than 10 years ago keep 60% of their score, more than
25 years ago 40%. Titles with no artwork are left out.

## Hero and rows

- **Hero**: titles with a YouTube trailer and a backdrop, released in the last
  3 years (6 when fewer than 6 qualify), best score first, two films then one
  series, 9 slides. The page then adds up to 3 Coming Soon slides.
- **Recommended for you**: best scores, at most about 40% series, without the
  hero's titles.
- **New releases**: films released in about the last 18 months, newest first.
- **Recently added**: everything that arrived in the last 45 days, newest first.
- **Series for you**: series only, by score.
- **Top rated**: rated 7 or more and released in the last 10 years, top 10.

Finished, started (they are in Continue Watching) and "not for me" titles are
left out of the hero, Recommended for you and Series for you. New releases,
Recently added and Top rated list them too, because that is what their names say.

## Staying current

- When the library fingerprint (`/api/library/version`) changes, after a scan
  or an import, the title index is built again and Home is scored again.
- Any play (any device) scores Home again on the next visit.
- Scores are never older than 10 minutes, and a timer every 15 minutes drops
  old scores, so release and arrival ages stay current.

## ISP titles (release/v5.5.1-isp)

With `isp=1` the ISP titles shown on Home sources join the same list (a title
the library also has stays the library's). An automatic TMDB match that
describes another title (different TMDB id, or a different name or year) is
not used, so a card never shows another film's backdrop, logo, name or
trailer. The ISP `latest`, `home`, `episodes` and `recommended` rows apply the
same rule and drop titles left without both a poster and a backdrop.

Code: backend/internal/services/home_feed.go, handlers/home_feed.go,
frontend/src/lib/homeFeed.ts, components/home/HomeRows.tsx.
