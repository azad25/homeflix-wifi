# Automatic updates (server and web app)

The HomeFlix server can keep itself up to date. Every so often it checks its
own git branch on GitHub (for example `release/v5.5.1-isp`). When there are new
commits it pulls them, builds the Go server and the Next.js web app, switches to
the new build and restarts. Nothing is needed from you once it is on.

It is **on by default**, checking every **30 minutes**. The TV app is not part
of this: it keeps its own updater (`docs/TV_APP_UPDATES.md`).

## Turning it on

1. Get this version onto the server once, in any of these ways:
   - **Settings > Software Update > Update Now** in the web app, or
   - on the server: `cd ~/homeflix-local/homeflix-wifi && git pull --ff-only && sudo systemctl restart homeflix`.
2. That's it. About 3 minutes after the server starts it makes its first check,
   then checks again every 30 minutes. **Settings > Software Update > Automatic
   Updates** shows the switch, the interval and what the last check found.

What the server needs (the usual setup already has all of it):

| Need | Why |
| --- | --- |
| The repo cloned with `origin` pointing at GitHub, on the branch you want to follow | It fetches `origin/<current branch>` |
| `git fetch` works without a password prompt (the repo is public, so plain HTTPS is fine; a private fork needs a deploy key or stored credentials) | The check runs unattended, with `GIT_TERMINAL_PROMPT=0` |
| The service user (`azad` in `homeflix.service`) owns the repo folder | It pulls and writes the new builds there |
| `go`, `node`/`npm` on that user's PATH (as in `homeflix.service`) | It builds the server and the web app |
| About 1.5 GB free in `frontend/` during an update | The new web build is made beside the live one, and the previous one is kept |
| `homeflix.service` with `Restart=always` (as shipped), or `start.sh` | The restart is done by systemd, or by `stop.sh` + `start.sh` without it. No `sudo` is needed. |

## What one update does

The job is `scripts/perform-update.sh --auto`, the same script as the **Update
Now** button. Its output goes to `update-log.txt` in the repo folder, and its
progress to `.update-status.json` (shown in Settings while it runs).

1. **Preflight.** It stops if tracked files were changed by hand on the server
   (files that `go`/`npm` rewrite by themselves, like `go.sum`, are put back
   first and don't count), or if the server has commits that are not on GitHub.
2. **Pull.** `git fetch` and a fast-forward merge only. It never merges, rebases
   or touches your database, media, posters, thumbnails or settings (all
   ignored by git).
3. **Dependencies.** `npm install` only when `package.json` or the lockfile
   changed.
4. **Build the server** into `backend/homeflix-backend.new`.
5. **Build the web app** into `frontend/.next-build`, **beside** the live
   `frontend/.next`. The site keeps running normally the whole time.
6. **If any step fails:** the checkout goes back to the previous commit, the
   side build is deleted, and nothing is restarted. The site never noticed.
   The automatic updater does not try that same commit again; it waits for a
   newer one.
7. **Swap.** `.next` becomes `.next-prev`, `.next-build` becomes `.next`; the
   old server binary becomes `homeflix-backend.prev`. The previous branch and
   commit are written to `.update-previous`.
8. **Restart.** Under systemd the app is stopped and systemd starts it again on
   the new code (the new server then marks the update done and posts a "HomeFlix
   was updated" notification). Without systemd it runs `stop.sh` and `start.sh`.

## When it waits or skips

Each check writes one line to the server log (`🔄 Auto-update: ...`) and to
**Settings > Automatic Updates**:

| You see | Meaning |
| --- | --- |
| `up to date` | Nothing new on GitHub |
| `updating to abc1234 (3 new commit(s))` | An update job started |
| `... is waiting until nobody is watching` | Someone streamed in the last 10 minutes. It looks again every 5 minutes, and after 3 hours of waiting it updates anyway |
| `skipped: files on the server were changed by hand (...)` | Commit, stash or undo those changes (`git status` lists them) |
| `skipped: this server has commits that are not on GitHub` | Push them or reset the branch |
| `waiting for a newer commit: the update to abc1234 failed ...` | That build failed and was rolled back; see `update-log.txt`. The next pushed commit is tried normally |
| `cannot reach GitHub: ...` | No network, or `git fetch` needs credentials |
| `an update is already running` | A job (manual or automatic) is still going |
| `off in Settings` / `off (HOMEFLIX_AUTO_UPDATE=off on the server)` | Turned off |

It never switches to another release branch by itself. A newer release branch
still shows up as a notice with an **Upgrade** button.

## Settings

- **Settings > Software Update > Automatic Updates**: on/off, how often to
  check (15 min, 30 min, 1 hour, 6 hours) and **Check Now**. Saved in
  `.auto-update.json` in the repo folder (ignored by git):

  ```json
  { "enabled": true, "interval_minutes": 30 }
  ```

- Environment, for `homeflix.service` or `start.sh`:
  - `HOMEFLIX_AUTO_UPDATE=off` turns it off whatever Settings says.
  - `HOMEFLIX_AUTO_UPDATE_INTERVAL=1h` sets the default interval (used until
    you pick one in Settings). Anything from 5 minutes to 24 hours.

## API

| Method | Path | Body / result |
| --- | --- | --- |
| `GET` | `/api/admin/update/auto` | `{enabled, setting, env_off, interval_minutes, state: {last_check, last_result, last_started, started_for, next_check}}` |
| `PUT` | `/api/admin/update/auto` | `{"enabled": true}`, `{"interval_minutes": 60}`, `{"check_now": true}`; returns the same as `GET` |
| `GET` | `/api/admin/update/check` | What an update would do (unchanged) |
| `POST` | `/api/admin/update/apply` | Start an update now (unchanged; `?dry_run=1` builds both and changes nothing) |
| `GET` | `/api/admin/update/status` | Progress of the current or last job; `auto: true` for automatic ones |

## Rolling back by hand

If an update built fine but the new version misbehaves:

```bash
cd ~/homeflix-local/homeflix-wifi
# turn automatic updates off first, or it updates again on the next check:
#   Settings > Software Update > Automatic Updates, or HOMEFLIX_AUTO_UPDATE=off
scripts/rollback-update.sh
```

It checks out the commit in `.update-previous`, puts `frontend/.next-prev` back
as `.next` (rebuilding only if that is missing) and restarts the service. Only
the last update can be rolled back this way.

## Files

| File | Role |
| --- | --- |
| `backend/internal/api/handlers/auto_update.go` | The checker, its settings and API, and the "someone is watching" tracker |
| `backend/internal/api/handlers/update_handlers.go` | Update check, starting a job (shared by the button and the checker), status |
| `scripts/perform-update.sh` | The update job |
| `scripts/rollback-update.sh` | Manual rollback of the last update |
| `frontend/next.config.js` | `distDir` follows `HOMEFLIX_NEXT_DIST`, so the job can build into `.next-build` |
| `frontend/src/components/settings/sections/UpdatesSection.tsx` | Settings > Software Update, with the Automatic Updates group |
