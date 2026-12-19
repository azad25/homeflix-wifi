# Skip Intro and Next Episode

The web player and the TV app show a **Skip Intro** button while an episode's
intro plays, and a **Next Episode** badge at the credits that counts down 10
seconds and then starts the next episode. Both sit bottom left.

The times come from public, crowd-sourced databases. HomeFlix does not look at
the video itself (see "Later" below).

## Where the times come from

1. **TheIntroDB** (`https://api.theintrodb.org/v4/media`): intro, recap and
   credits, keyed by TMDB id plus season and episode (TMDB numbering; v4 reads numbers in the order of the id sent, so we never send tvdb_id with TMDB numbers). Works
   without a key; a personal key (free account) gives higher limits and your
   own submissions.
2. **IntroDB** (`https://api.introdb.app/segments`): fallback by IMDb id, no key.
   Fills only what TheIntroDB did not have.

The show's TVDB and IMDb ids come from TMDB `external_ids` (uses the server's
`TMDB_API_KEY`, cached 24 hours).

### Checks before a time is used

- **Same cut.** TheIntroDB groups times by running time. If its group is more
  than 90 seconds (or 5%) away from the file's real duration, the times are
  dropped, so an extended or broadcast cut never skips the wrong part.
- **Confidence.** TheIntroDB times below 0.5 confidence and IntroDB times
  below 0.6 are dropped.
- **Sane shape.** Intro and recap 5 s to 5 min, ending in the first half of
  the episode; a recap that overlaps the intro is dropped. Credits start in
  the last quarter and last at least 3 s.
- **Automatic ISP matches** (5.5-isp only): when an ISP series was matched to
  TMDB by title rather than by id, times are only used when TheIntroDB's
  running time confirms the episode.

### Scenes after the credits

When the credits end more than 20 seconds before the end of the file, the
episode has something after them. Then the player shows **Skip Credits**
during the credits and the Next Episode badge only in the last 10 seconds.
Otherwise the badge appears when the credits start.

Episodes with no times still get the badge in the last 10 seconds.

## API

`GET /api/media/:id/segments?duration=<seconds>`

```json
{
  "intro":   { "start": 62.0,   "end": 121.5 },
  "recap":   null,
  "credits": { "start": 2580.0, "end": 2640.0 },
  "after_credits": false,
  "source": "theintrodb"
}
```

- Episodes only; movies and unknown items answer with all fields `null`.
- `duration` is the player's real running time; without it the library's
  value is used.
- On 5.5-isp the same path works for ISP episodes through the TV bridge.
- `Cache-Control: private, max-age=300`.

Results are cached in the `media_segments` table: found for 30 days, not found
for 3 days, ignored if the file's duration changed by more than 60 seconds.
Provider errors are not cached; a failing provider is left alone for 2
minutes (5 minutes after a 429).

## Settings

**Settings > Playback**

- **Skip Intro buttons** (per browser): turns the web player's Skip buttons
  off. The Next Episode badge still follows **Autoplay next episode**.
- **Intro and credits times**: turns the server lookups on or off, and holds
  the optional TheIntroDB API key.

`GET /api/admin/segments` returns `{enabled, key_set, key_hint, env_off,
key_note}`; the key itself is never returned. `PUT /api/admin/segments` takes
`{enabled, api_key, remove_key}`.

### The key

- Stored only on the server, in `.intro-segments.json` at the repo root
  (file mode 0600, gitignored). Override the path with
  `HOMEFLIX_SKIP_INTRO_FILE`.
- Never logged, never returned by the API (only the last 4 characters as a
  hint), never sent to the TV app or the browser.
- If TheIntroDB refuses the key (401/403), the server retries without it and
  Settings shows a note so you can replace it.

### Turning it off

- The switch in Settings, or
- `HOMEFLIX_SKIP_INTRO=off` in the environment (Settings then says so).

## TV app

The TV app (5.20.0 and later) calls the same endpoint once per episode, shows
the focused Skip button bottom left, and the Next Episode badge with a 10
second countdown while the video plays. Back cancels the badge for that
episode; arrow keys open the normal controls.

## Later

Local detection would work for episodes the databases do not know: compare
audio fingerprints (chromaprint) across a season's episodes to find the shared
intro, and use FFmpeg black-frame and silence detection for the credits.
Not built yet.
