# Privacy guard

Keeps outside services from learning what HomeFlix users watch, and shows
which sites the server talks to. Settings > Privacy has every switch.

## What it does

### Browser (every device that opens the web app)
| Switch | Default | Effect |
|---|---|---|
| Load posters through HomeFlix (`image_proxy`) | off | `image.tmdb.org/t/p/...` addresses are rewritten to `/api/img/tmdb/...`; the server fetches each picture once, streams it to the browser while saving it, and serves later views from disk (2 GB, least recently used dropped first). TMDB sees the server, never the devices. If TMDB hasn't started answering within 8 s, or the picture is odd, the browser is sent to TMDB so posters never break. Off by default: the first view of each poster now goes through the server and shares the browser's connections to it with the API and video. |
| Privacy-enhanced YouTube (`nocookie_youtube`) | off | Players and embeds use `www.youtube-nocookie.com`. |
| Block Google Fonts (`block_web_fonts`) | off | Genre titles skip `fonts.googleapis.com` and use the next font in the stack (titles then look different). |

Browser switches are read from `GET /api/privacy` on each page load and kept
in `localStorage["homeflix-privacy"]`; a change applies on the next load.
The rewrite runs from a small script in `<head>` (`src/lib/privacy.ts`) that
patches image/style setters, `setAttribute`, `fetch` and watches new nodes.

Page headers (next.config.js): `Referrer-Policy: strict-origin-when-cross-origin`
(not `no-referrer`: YouTube refuses embeds with no referrer, error 153) (the browser default, so nothing changes) and a
`Permissions-Policy` that turns off camera, microphone, location, payment, USB
and the Topics ad API, none of which the app uses. No Content-Security-Policy. Next.js telemetry is off (set at the top of next.config.js).

### Server (outbound requests)
`internal/privacy` wraps `http.DefaultTransport`, so every `http.Get`,
`http.DefaultClient` and client without its own transport goes through it.

| Switch | Default | Effect |
|---|---|---|
| Hide where requests come from (`strip_referrer`) | on | Drops Referer, X-Forwarded-*, X-Real-IP, Forwarded, Via, CF-Connecting-IP, True-Client-IP. |
| Remove tracking tags (`strip_tracking_params`) | on | Drops utm_*, fbclid, gclid, dclid, msclkid, mc_cid/mc_eid, igshid, yclid, _ga, _gl… |
| Don't name HomeFlix (`plain_user_agent`) | off | Removes the HomeFlix name and repo link from User-Agent. OpenSubtitles and GitHub keep theirs (they require it). |
| Outbound proxy (`proxy`) | empty | http, https, socks5 or socks5h proxy for outside sites (also passed to yt-dlp). |
| Encrypted DNS (`doh`, `doh_url`) | off | Resolves outside names over JSON DNS-over-HTTPS (default Cloudflare). Falls back to system DNS if it fails; refuses answers that point into the local network. |
| Connection log (`connection_log`) | on | Keeps the last 300 requests and a per-host count in memory (host names only). |
| Block admin actions from other websites (`admin_guard`) | on | See below. |

Not covered on purpose: devices on the local network and private addresses,
the ISP catalog on 5.5-isp (it has its own pinned transport and stays an ordinary
connection), Live TV's proxy (own transport that refuses private addresses,
so a local proxy would break it), torrent peers and trackers (the torrent
client talks to them directly; use a system VPN if that matters), rclone.

### Admin guard
`/api/admin/*` has no login. Because the API allows any origin, a web page
opened anywhere on the LAN could send it requests (including the command
runner). With the guard on, state-changing admin requests (anything but GET,
plus WebSocket upgrades) are refused with 403 only when they come from a page
on a public website: `Sec-Fetch-Site: cross-site`, or an `Origin` host that
isn't this server. Pages on this machine or the home network (localhost, any
private or Tailscale IP, `.local` and bare machine names, any port) and the
desktop app are always allowed, as are requests with no Origin (the TV app,
the setup page's server, curl). Reads (GET) are never blocked.

This is not authentication. Still open (proposed): move the command-runner
PIN out of the source into a hashed setting, require a session token for
`/api/admin`, and keep the command runner off by default.

## Settings file and API
- Saved in `.privacy.json` at the repo root (git-ignored, mode 0600).
  `HOMEFLIX_PRIVACY_FILE` changes the path; `HOMEFLIX_PRIVACY_PROXY` sets the
  proxy; `HOMEFLIX_PRIVACY=off` turns every switch off.
- Picture cache: `$XDG_CACHE_HOME/homeflix/tmdb-images` (`HOMEFLIX_IMAGE_CACHE_DIR`).
- `GET /api/privacy` (browser switches), `GET|PUT /api/admin/privacy`,
  `DELETE /api/admin/privacy/log`, `GET /api/img/tmdb/<size>/<file>`.

## Limits
- Pictures in HTML the server renders before the script runs may still load
  from TMDB once; nearly all pages render in the browser.
- The guard can't hide traffic from the network itself: the ISP still sees
  which hosts the server connects to unless a proxy or VPN is used.
