# Web player pause screen

When a film or episode is paused in the web player (`components/VideoPlayer.tsx`), or
has finished, the pause screen (`components/player/PauseScreen.tsx`) fills the player.
On release/v5.5.1-isp the ISP page's own player (`settings/sections/ExternalPlayer.tsx`)
shows it too, in fullscreen or when its box is at least 420 px tall.

## What it shows

- **Behind everything: a slider.** Up to 8 of the newest titles, one full-screen
  backdrop (banner) each. Each slide stays 7 seconds (11 with reduced motion), fades into
  the next over 1.4 seconds and drifts slowly while it shows. The next backdrop is
  decoded before its turn. Swipe to change slides, or use the progress bars at the
  bottom right. The slider waits while a mouse is over the cards or the slide's title,
  or the keyboard is in them. With no titles, the paused title's own backdrop shows.
- **In front, left: the paused title.** Its poster, its logo (title text on phones, or
  when there is no logo; never both, and nothing while the logo loads), year, episode, rating, genre, the episode's name, how much is
  left, and Resume (Replay when finished) and Next episode.
  A click anywhere that isn't a button or a card resumes, as before. Subtitles stay
  hidden while paused (VideoPlayer and ExternalPlayer hide the overlay). It fades in over 0.4 s when you pause and out over 0.35 s when you resume (playback starts at once); after the first pause it stays mounted, hidden, so it reopens without loading again. Seeking or buffering while paused leaves it as it is.
- **Right (below on phones): the current slide.** Its badge, where it plays, a line on
  when (Added yesterday, Out Dec 5, This week), its logo or else its title text, year
  and genres, two lines of its story on big screens, and Watch next (More info for TMDB
  titles). It opens the title's page; the place in what was playing is saved first.
- **Bottom: cards.** Posters, each with its badge, in tabs: Latest (everything, newest of
  each source in turn), New on ISP (5.5-isp), New on HomeFlix and In theaters & new.
  The card of the current slide is outlined. The title that is playing is never offered.

Badges (colour in brackets): JUST ADDED (red, the last 2 days), NEW RELEASE (red, out
recently), RECENTLY ADDED (white), NEW EPISODES and NEW SERIES (blue), IN THEATERS and
JUST RELEASED (amber, TMDB titles out in the last 35 / 120 days), TRENDING (green).

## Sizes

One layout that rearranges itself: phones (360 to 430 px wide) stack the paused title,
the slide and the cards; phone landscape (500 px tall or less) puts the paused title and
the slide side by side and hides the tabs; tablets stack; desktops (1024 px and up) put
the paused title left and the slide right. Below 360 px of height the cards are hidden.
Safe-area insets are respected. TMDB backdrops are fetched at w1280, or at full size
when the screen is wider than 1600 device pixels.

## `GET /api/pause/feed?isp=1`

`backend/internal/api/handlers/pause_feed.go`, cached 5 minutes (the page also reuses an
answer for 3 minutes).

```json
{
  "slides": [PauseItem],
  "rows": [{ "id": "latest", "title": "Latest", "items": [PauseItem] }]
}
```

A `PauseItem` has `key`, `type` (movie | series), `id`, `tmdb_id`, `title`, `year`,
`rating`, `genres`, `overview`, `poster`, `backdrop`, `logo`, `href` (the page it
opens), `source` (library | isp | tmdb), `source_label`, `badge`, `badge_tone` (red,
amber, blue, green, neutral), `note`, `added_at` and `released`.

- **ISP** (5.5-isp, `isp=1`, when the ISP catalog is set up): the same web titles as the
  Home page (trusted art only). Films added in the last 45 days, newest first; the 20
  series with the newest episodes. They open through their virtual IDs.
- **HomeFlix**: films whose file really arrived in the last 45 days and series with an
  episode that arrived in the last 21 days, by `services.AddedAt` (see
  docs/TV_SCREENSAVER.md), with the screen saver's artwork rule.
- **TMDB**: the screen saver's fresh lists (films in theaters, new series, series with
  new episodes this week, new titles trending), no animation or anime.

A title is listed once: ISP first, then the library, then TMDB. Slides need a backdrop
and get a TMDB logo looked up when they have none (2.5 seconds at most, cached a day);
the page shows the title text when there is no logo or it doesn't load.
