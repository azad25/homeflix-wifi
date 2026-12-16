# External media servers (experimental)

Settings → Storage → ISP & External Media Servers provides a separate catalog. HomeFlix leaves it private until you publish each source. The feature never edits network routes, imports videos into local storage or runs the local preview generator on ISP titles.

## Publish an existing scan

Open **Manage → ISP overview** for an enabled server. Select **Show in HomeFlix**, review the options and choose **Save visibility**. Existing indexed titles become available immediately at `/isp`. Later scan results appear automatically when you refresh the page. There is no need to repeat a completed scan.

**Anyone who can reach HomeFlix can browse and stream a published source and change shared ISP activity.** This includes visitors through a public tunnel unless you restrict access there. The Settings PIN still protects administration. Only publish content you have permission to share. Clear **Show in HomeFlix** and save to block new viewer requests and retain the catalog.

- Movies, TV Shows and Browse include separate shelves with provider badges. Home, global search and top-rated suggestions are optional. Top rated uses provider ratings.
- Open a title to choose an episode or version, play a 12-second ISP preview or save to My List. A matching local copy can take priority. Otherwise the player selects the highest recognized resolution and prefers MP4 on a tie. Codec support depends on the browser.
- My List and Continue Watching use shared household activity. Progress is tracked per ISP version. Previews do not record progress.
- **Include in TV feed** is off by default. Enable it along with **Show in HomeFlix** to include this source in the existing Android TV app. See the details below.
- **Refresh the catalog daily** schedules DhakaMovie discovery after 24 hours, checked every 15 minutes. A manually stopped scan stays paused until resumed.

## Discovery and recommendations

Open **Settings → Storage → ISP & External Media Servers → Manage → ISP overview**. A completed scan remains usable. Each of these settings can be changed separately.

- **Refresh the catalog daily** checks DhakaMovie for new paths. Existing entries are preserved, including titles the provider later removes. The web app separates recently indexed movies and episodes from latest movie releases. Release order uses TMDB dates when available and provider years otherwise. Exact import times are unavailable for scans made before this upgrade.
- **Automatically match titles with TMDB** requires a configured server TMDB credential. When enabled, the server looks up provider IDs or searches for the title and checks the release year. It accepts a single exact title and year match from the returned search page. Series share show metadata across episodes. Matching stores artwork URLs, plot, language, dates, genres, cast and directors when available. The queue processes one title at a time with a two-second pause. Large catalogs can take a day or longer. Errors are retried later. The overview counts checked and matched video versions. Switch to **ISP only** to disable lookups and hide previously stored matches.
- **Personalized and top-rated recommendations** enables shared household ISP viewing signals on the web Home page and compatible TV feeds. Enable **Home screen** for the web and **Include in TV feed** for Android TV. The recommendation engine combines the signals with local viewing for the default household on each request. It prefers local matches by TMDB identity or exact title and year when an ID is missing. No ISP titles or ISP activity are added to local media or history tables.
- Ranking uses a bounded selection of up to 1,200 ISP films and 1,200 shows on the web, up to 220 films or 1,200 shows on the TV, and up to 200 recent activity records. The TV app assembles its own rows. Recommendations and themed rows depend on history and available metadata. The full indexed library remains searchable separately.
- Click a genre, actor, director or language on a web ISP title to browse related titles. New matches appear on refresh.

HomeFlix checks the published DhakaMovie homepage every five minutes. Two consecutive failed checks hide that source from discovery feeds. A successful check restores it. This tests provider connectivity only. An individual file may still be unavailable. An existing player or cached card may outlive a feed refresh.

## Existing Android TV app

After saving both switches, refresh the TV app or close and reopen it. The server recognizes native requests by their user agent, including OkHttp. This is a presentation choice, not an authentication check. A proxy that replaces this header may prevent discovery. The app builds its own rows from movies and series. It can show ISP titles alongside local ones without a provider badge. Movies use a bounded feed with search for older films. The app downloads a series index (up to 10,000 ISP shows) and filters it on the device. Enabling TV therefore allows the app to include shows in its own search and Home rows independently of web display settings.

Where a title appears depends on its artwork. The web library grid, web search, the TV app's search and notifications need one image, a poster or a banner (from the provider or a TMDB match): provider movie listings only carry posters, so unmatched ISP movies still show up there. Notifications leave out an image that fails the artwork check and drop a title only when neither image passes. The art-led rows (home and TV rows, the TV movie lists, the screen saver) still need both a poster and a backdrop or banner. Search also needs the source's **Search** switch, and the home rows and notifications its **Home** switch.

Search matches word by word across the title, its TMDB name, cast and directors, so "avengers endgame" finds "Avengers: Endgame", and spaces and punctuation are ignored when comparing with the title ("spiderman" finds "Spider-Man").

Genre filters accept the library's genre names and match the providers' spellings too ("Science Fiction" finds "Sci-Fi" and "Sci-Fi & Fantasy"). `GET /api/isp/genres` lists the ISP genres with title counts and the catalog's size, which the web library adds to its own genre list. `GET /api/isp/related/:item` (catalog row or virtual id) gives the "More Like This" grid on ISP title pages: up to 18 titles of the same kind, ranked by shared genres, cast and director, language, year and rating, topped up with the best rated of that kind.

Only saved catalog entries can be played. The server relays original bytes and seeking requests. Codec support depends on the device. ISP titles use still artwork with no preview video. Some TV versions probe the latest episode for a preview. Those requests return 404 without fetching a video. Provider subtitles can be served when listed. No ISP rating is written to the local recommendation system.

The server uses positive virtual IDs starting above 1,600,000,000. If existing local media or series IDs occupy that range, the server skips the TV integration. With local preference enabled, selecting a matching local version uses ordinary local playback and history. ISP progress and saved titles are shared across devices in the external catalog. Turning off **Include in TV feed** blocks new native ISP requests. Previously cached cards may remain until the TV refreshes. Existing streams may continue. Clear **Show in HomeFlix** as well to remove web access.

## SQLite isolation

Source settings, entries, activity and TMDB details live in a separate `external.sqlite` inside `HOMEFLIX_EXTERNAL_DIR`. The feature never runs migrations against the library. Local matches use read-only lookups by TMDB ID or exact title and year when an ID is missing. TV playback also checks season and episode. The external service receives read-only lookup functions. Unknown SQLite files, symlinks at the catalog filename and missing directory configuration fail closed. Back up this separate catalog independently if needed. Disabling the feature never deletes either database.

## Build the ISP branch on Ubuntu

In a separate checkout of `release/v5.5.1-isp`, run `bash scripts/build-isp.sh` as the HomeFlix service user. This tests the external package and builds the backend and web app. It leaves running services and network routes alone. With no external settings already supplied, it creates a private `backend/.env.isp.local` (mode 600) with a separate catalog directory under `${XDG_DATA_HOME:-$HOME/.local/share}/homeflix/external`. Rebuilds preserve the file.

Start `./homeflix-server` from `backend/` and `npm start` from `frontend/` when their ports are available. For a test installation, keep the main HomeFlix data and configuration separate from production. Open HomeFlix on any device, enter the usual Settings PIN, then choose **Storage → ISP & External Media Servers → Manage**. Select **Test & enable** beside DhakaMovie and open **ISP overview**.

On first configured startup the external catalog gets a disabled preset for `https://dhakamovie.com` at `172.17.50.240`. It makes no connection until requested. Removing it persists across restarts. Set `HOMEFLIX_EXTERNAL_PRESET=off` before first startup to skip it. The backend needs a working ISP route even after reboots.

## Access from other devices

Use the same HomeFlix address you use for Settings. No additional administrator token or SSH tunnel is required. Reload Settings once after upgrading and enter your normal PIN. The web server issues a six-hour HttpOnly, SameSite Strict session cookie scoped to the ISP API. It forwards ISP requests, including playback, to the Go service on loopback port 8252. The browser uses the web app origin. Use HTTPS outside a trusted network and keep PIN and ISP responses out of shared caches. Devices with access to Settings can change sources and remove ISP titles.

The ISP build creates a private signing key in `backend/.env.isp-session.local` for the two processes. Keep this file private and run both processes under the same user from their respective directories. No key needs to be entered in the browser. Existing `HOMEFLIX_EXTERNAL_ADMIN_TOKEN` values are ignored. For a custom deployment you can supply the same server-only `HOMEFLIX_SETTINGS_SIGNING_KEY` (64 random lowercase hex characters) to both processes and set `HOMEFLIX_EXTERNAL_DIR` on the backend. Keep this directory separate from local media. The web server must be able to reach the Go API on loopback.

If Manage reports a missing route, check the running backend version and its working directory. If the session expires, reopen Settings. If catalog startup fails, check `backend.log` before changing any data. Preserve existing SQLite files.

## Add a source

1. Enter a trusted HTTPS origin and the exact IPv4 destination you approve for that name. Port 443 only. The backend pins connections to this IP, checks the TLS certificate for the supplied name, and never follows redirects. Test sends HEAD to the root and requires a 2xx response. If the route overlaps Docker, check connectivity from the backend's own network namespace.
2. Select **Test & add server**, then **ISP overview**. Try **Discover videos on this server**, choose **Add one movie or episode** for a form, paste a JSON array or enter a same-server path such as `/catalog.json` for a provider offering this format. Only use feeds and videos you are allowed to access. A homepage URL alone does not supply a compatible feed.

```json
[
  {"title":"Example film","year":2024,"quality":"1080p","path":"/movies/example.mp4",
   "description":"The provider synopsis","poster_path":"/images/poster.jpg",
   "banner_path":"/images/banner.jpg","genres":"Drama","language":"bn","rating":8.1,"runtime":96},
  {"title":"Example series","season":1,"episode":2,"path":"/series/Season%2001/02.mp4"}
]
```

Use root-relative paths without query strings, credentials or fragments. Optional numeric `tmdb_id` identifies a movie or the parent TV series. Episodes require both `season` (0 for specials) and `episode` (1 or higher). Each batch accepts 1–500 entries, up to 1 MiB. Review before adding. Remote feeds are fetched again at approval. A changed review requires fresh approval. Repeated paths within one source are skipped. Each video path remains independently available. Imports are append-only.

## Automatic DhakaMovie discovery

**Test & enable** starts indexing. An already enabled DhakaMovie source starts its first scan on backend startup after upgrading. The configured IP remains unchanged. The browser can be closed during indexing. View progress under **ISP overview → ISP scan status**.

HomeFlix requests the provider's paginated movie and series listings and expands individual series into episodes. It waits at least one second between requests. Expect a large catalog to take an hour or more. Video paths, titles and available metadata go directly into the separate ISP scanned library. No review step is required for this provider index. The scan never fetches video bodies. Playability and codec support still need a stream check. The movie list supplies basic metadata and posters. Series details may include TMDB identifiers, descriptions, banners and episode runtimes.

The server commits progress with each batch. Existing paths are skipped, and missing titles are never deleted. **Stop scan** preserves progress. **Resume scan** continues a stopped or failed scan. An interrupted running scan resumes on restart. **Rescan catalog** starts another pass after completion. There is no recurring schedule. Partial results indicate unsupported records or failed requests. A provider outage or unexpected feed format can pause the scan after retries. Disabling the source stops the worker.

## Manual discovery

Under **ISP overview → Scan and import** (or **Manual discovery and import** for DhakaMovie), enter a catalog, detail or player page on the approved origin. You can also paste a direct video URL. The movies and TV series shortcuts simply select common paths. Scans run from the backend, and only when you request one.

- An HTML scan inspects a single response (up to 2 MiB). It looks for video sources, direct video links, Open Graph video tags and top-level VideoObject JSON-LD. The panel lists up to 100 candidate paths and 100 links under /movies or /tv-series. Choose a linked page to inspect it. The generic HTML scanner only follows links on request.
- Direct MP4, WebM, MKV, M4V and MOV addresses get a HEAD check for a video response. No video body is requested for these checks. Filename quality and episode labels such as S05E06 are suggestions. Check the title, season, episode and quality before approval.
- HTML navigation accepts numeric page, season and episode parameters. Saved media and artwork use query-free same-server paths. The scanner does not execute JavaScript, follow redirects or use browser cookies. A page with no direct links may need a provider manifest or manual entry.
- Select the candidates to review. The editable JSON field receives a snapshot of those candidates. Correct it if necessary, then scan and review again. Only **Add reviewed entries to external catalog** writes the approved batch. This is distinct from importing a JSON manifest path, which is re-fetched on approval.

## ISP overview

For manual scans, **ISP scan status** shows the current page, elapsed time, pages checked, videos found, failures and remaining links. Start with **Scan page**. For a batch, choose **Scan linked pages** and then **Scan up to 10 linked pages**. A batch stops at three failures or 100 unique videos. **Stop scan** cancels the active request and retains earlier results for review. Completed refers to the requested batch only. Partial indicates incomplete checks. Review and approval have their own status. Keep the overview open during discovery. Only approved imports and their summary persist across sessions.

Expand a server to see **Content status**, **Scanned library** and **Scan and import** together. Each overview counts automatically indexed entries and approved imports for that source, including when the current search is filtered. Movies and episodes count grouped titles. Versions count individual video paths. The setup timestamp reflects the initial HTTPS test only. The last approved scan reflects one manual batch, not a provider-wide crawl. Overview totals for artwork count references, not verified images.

Choose a metadata preference per source.

- **TMDB first** uses loaded TMDB fields with ISP data as fallback.
- **ISP first** uses supplied fields with loaded TMDB data as fallback.
- **ISP only** hides stored TMDB details and rejects new metadata requests. It preserves existing details for later reuse. TMDB IDs still group versions and identify local matches without contacting TMDB.

Optional ISP fields include description, genres (text), language, rating out of 10, runtime in minutes, poster_path and banner_path. Paths must be relative to the approved HTTPS server root. Only JPEG, PNG and WebP responses up to 4 MiB are relayed for artwork. The browser loads posters as they enter view and banners when expanded. Bad images fall back to the other available source where permitted. The title initial is the last resort. Source badges identify the artwork and text in use.

## Browse and enrich

Search the full source by imported title or loaded TMDB name. The panel returns 24 cards at a time, newest first. Movie matches with local TMDB IDs show an **Also in local library** badge. Local records remain independent. Versions share a card within one server only when the same movie ID or series ID, season and episode match. Unmatched paths remain separate even if the titles are identical.

Expand **Details** and choose **Load TMDB details** to fetch metadata for a title using the configured server integration. This sends the ID (and episode numbers where relevant) to TMDB. The separate catalog keeps the synopsis, language, genre, rating, runtime, release date and artwork references. The browser loads selected TMDB artwork directly from image.tmdb.org. Failed refreshes preserve the last successful response. Automatic TMDB requests require separate opt-in.

**Test stream** asks the server to verify the first 1,024 bytes and records pass or failure and time for that version. Versions without a check remain untested. The relay accepts a single byte range and video responses only. It does not store full videos. This checks transport, not codecs or sustained playback.

Use **Play** on the desired version to stream the original video with browser-native decoding and seeking. **Preview** plays a short muted segment from the stream. Neither action generates a video file. Playback from Settings uses a time-limited HttpOnly cookie. Browser codec support determines which versions play.

Static HTML tracks or a manifest field such as `"captions":[{"language":"bn","path":"/film.bn.srt"}]` can supply up to 12 same-server UTF-8 SRT or WebVTT tracks. Each is limited to 2 MiB.

Disable a source to stop new imports and streams. Already open streams can finish. Removing it deletes its external rows in a transaction. No local files or media records are removed. Set HOMEFLIX_EXTERNAL_DIR to an explicitly empty value in the backend service environment and restart to disable the feature without deleting external data.

## Verification

Run `go test ./internal/external ./internal/api/...` from backend. The tests use temporary on-disk SQLite databases and a fake provider. From frontend run `npx tsc --noEmit` and `npx eslint src/components/settings/sections/External{Storage,Catalog}.tsx`.

Run `node --test frontend/tests/ispScan.test.mjs` from the repository root for scan progress and cancellation tests. With FFmpeg installed, run `go test -tags integration ./internal/external` from the backend for synthetic streaming and seeking.
