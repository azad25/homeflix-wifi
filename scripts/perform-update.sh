#!/bin/bash
# HomeFlix safe self-update: pull (or switch release branch) -> build backend
# -> build frontend -> restart.
# Launched detached by POST /api/admin/update/apply (see update_handlers.go).
# Progress: .update-status.json (polled by Settings UI), details: update-log.txt
# (not *.log: start.sh wipes *.log in the repo root during the restart step).
# The web build's full output goes to update-build-output.txt; when the build
# fails, its last lines are also put in the status (shown in Settings).
#
# Also launched by the automatic updater (handlers/auto_update.go) with --auto.
#
# The site keeps running from the old build until the very end: the frontend
# is built into frontend/.next-build and only swapped in for .next once both
# builds pass (the old build is kept as .next-prev, the old commit in
# .update-previous; scripts/rollback-update.sh puts both back).
#
# Usage: scripts/perform-update.sh [--dry-run] [--auto] [--branch release/vX.Y]
#   --dry-run          build but skip the swap and the restart
#   --auto             started by the automatic updater (logged as such)
#   --branch <name>    switch to another release branch (e.g. release/v5.5)
set -u
# Without pipefail, `cmd | tail || fail` only sees tail's exit status, so a
# failed fetch/pull/build would silently continue on to the restart.
set -o pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"

# Run from a private copy: `git pull` / `git checkout` rewrite this file, and
# bash reads scripts incrementally, so editing it mid-run corrupts execution.
if [[ -z "${HOMEFLIX_UPDATE_COPY:-}" ]]; then
  COPY="$(mktemp "${TMPDIR:-/tmp}/homeflix-update.XXXXXX")" || exit 1
  cp "$0" "$COPY"
  export HOMEFLIX_UPDATE_COPY="$COPY" HOMEFLIX_REPO_DIR="$REPO_DIR"
  exec bash "$COPY" "$@"
fi
REPO_DIR="${HOMEFLIX_REPO_DIR:-$REPO_DIR}"
trap 'rm -f "$HOMEFLIX_UPDATE_COPY"' EXIT
cd "$REPO_DIR" || exit 1

STATUS_FILE="$REPO_DIR/.update-status.json"
DRY_RUN=0
AUTO=0
TARGET_BRANCH=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --dry-run) DRY_RUN=1 ;;
    --auto) AUTO=1 ;;
    --branch) TARGET_BRANCH="${2:-}"; shift ;;
    *) echo "unknown argument: $1" ;;
  esac
  shift
done

# Last lines of a failed build, shown under "Update failed" in Settings.
DETAIL=""
set_phase() { # $1=phase $2=message [$3=state]
  local state="${3:-running}"
  # Values go through argv (never interpolated into code) so quotes or
  # backslashes in commit subjects can't break or inject into the JSON.
  # pid lets the server tell a live job from one that died mid-run.
  python3 -c 'import json, sys
state, phase, msg, dry, path, pid, branch, auto, target, detail = sys.argv[1:11]
st = {"state": state, "phase": phase, "message": msg, "dry_run": dry == "1", "pid": int(pid), "branch": branch, "auto": auto == "1", "target": target}
if detail:
    st["detail"] = detail
with open(path, "w") as f:
    json.dump(st, f)' \
    "$state" "$1" "$2" "$DRY_RUN" "$STATUS_FILE" "$$" "$TARGET_BRANCH" "$AUTO" "${TARGET_HEAD:-}" "$DETAIL" 2>/dev/null || {
    local esc=${2//\\/\\\\}; esc=${esc//\"/\\\"}
    printf '{"state":"%s","phase":"%s","message":"%s","dry_run":%s,"pid":%d}\n' \
      "$state" "$1" "$esc" "$([[ $DRY_RUN -eq 1 ]] && echo true || echo false)" "$$" > "$STATUS_FILE"
  }
}

# Set once the checkout has moved; failures after that roll back.
OLD_BRANCH=""
OLD_HEAD=""
TARGET_HEAD=""
CODE_CHANGED=0
NEXT_BUILD="$REPO_DIR/frontend/.next-build"

rollback() {
  [[ "$CODE_CHANGED" -eq 1 ]] || return 0
  echo "↩️ Rolling back to $OLD_BRANCH @ ${OLD_HEAD:0:12}"
  set_phase "rollback" "Update failed - restoring $OLD_BRANCH"
  git checkout -q "$OLD_BRANCH" 2>/dev/null && git reset -q --hard "$OLD_HEAD" 2>/dev/null || {
    echo "⚠️ Automatic rollback failed - run: git checkout $OLD_BRANCH && git reset --hard $OLD_HEAD"
    return 1
  }
  # The new frontend was built beside the live one (.next-build), so the
  # running site and .next were never touched: just drop the side build.
  rm -rf "$NEXT_BUILD"
  rm -f "$REPO_DIR/backend/homeflix-backend.new"
  CODE_CHANGED=0
}

fail() {
  echo "❌ $1"
  if [[ "$CODE_CHANGED" -eq 1 ]]; then
    rollback && set_phase "failed" "$1 - rolled back to $OLD_BRANCH, nothing was restarted" "error" && exit 1
  fi
  set_phase "failed" "$1" "error"
  exit 1
}

echo "=============================================="
echo "🚀 HomeFlix system update started $(date '+%Y-%m-%d %H:%M:%S') (dry_run=$DRY_RUN, auto=$AUTO${TARGET_BRANCH:+, switch to $TARGET_BRANCH})"
set_phase "preflight" "Checking repository state"

export GIT_TERMINAL_PROMPT=0
command -v git >/dev/null || fail "git is not installed"
BRANCH=$(git rev-parse --abbrev-ref HEAD 2>/dev/null) || fail "not a git repository"
[[ "$BRANCH" == "HEAD" ]] && fail "detached HEAD - checkout a branch first"
OLD_BRANCH="$BRANCH"
OLD_HEAD=$(git rev-parse HEAD)
echo "📌 Branch: $BRANCH"
echo "📌 Current: $(git log -1 --format='%h %ci %s')"

if [[ -n "$TARGET_BRANCH" ]]; then
  [[ "$TARGET_BRANCH" =~ ^release/v[0-9]+(\.[0-9]+)*$ ]] || fail "invalid release branch: $TARGET_BRANCH"
fi

# 1. Preflight: refuse on local modifications (tracked files only;
#    ignored DBs/binaries/logs can never block an update).
#    Files the toolchains rewrite on their own (`go build`/`go mod tidy`,
#    `npm install`, `next build`) are not user edits: put them back to the
#    committed version so the pull below can update them.
BUILD_MANAGED=(backend/go.mod backend/go.sum frontend/package-lock.json frontend/next-env.d.ts)
for f in "${BUILD_MANAGED[@]}"; do
  if [[ -n "$(git status --porcelain -- "$f" 2>/dev/null)" ]] && git ls-files --error-unmatch -- "$f" >/dev/null 2>&1; then
    echo "📌 Resetting toolchain-modified $f"
    git checkout -q -- "$f" 2>/dev/null || true
  fi
done
DIRTY=$(git status --porcelain | grep -v '^??' || true)
if [[ -n "$DIRTY" ]]; then
  echo "⚠️ Local modifications detected:"
  echo "$DIRTY"
  fail "local changes present - commit or stash them, then retry"
fi

if [[ -n "$TARGET_BRANCH" && "$TARGET_BRANCH" != "$BRANCH" ]]; then
  # 2a. Switch to another release branch
  set_phase "switch" "Switching from $BRANCH to $TARGET_BRANCH"
  # Single-branch / shallow clones (`git clone --depth 1 -b release/v5`) only
  # know about their own branch: register the target in the fetch config so
  # it can be tracked and pulled by later updates, then fetch it explicitly.
  FETCH_SPEC="+refs/heads/$TARGET_BRANCH:refs/remotes/origin/$TARGET_BRANCH"
  if ! git config --get-all remote.origin.fetch | grep -qxF -e "$FETCH_SPEC" -e "+refs/heads/*:refs/remotes/origin/*"; then
    git config --add remote.origin.fetch "$FETCH_SPEC"
    echo "📌 Added $TARGET_BRANCH to this clone's fetch config (single-branch clone)"
  fi
  git fetch origin "+refs/heads/$TARGET_BRANCH:refs/remotes/origin/$TARGET_BRANCH" 2>&1 | tail -n 3 || fail "cannot fetch $TARGET_BRANCH from origin"
  git rev-parse --verify -q "origin/$TARGET_BRANCH" >/dev/null || fail "origin/$TARGET_BRANCH not found after fetch"
  if git show-ref --verify --quiet "refs/heads/$TARGET_BRANCH"; then
    AHEAD=$(git rev-list --count "origin/$TARGET_BRANCH..$TARGET_BRANCH")
    [[ "$AHEAD" -gt 0 ]] && fail "local $TARGET_BRANCH has $AHEAD unpushed commit(s) - resolve manually"
    CODE_CHANGED=1
    git checkout -q "$TARGET_BRANCH" 2>&1 | tail -n 3 || fail "checkout $TARGET_BRANCH failed"
    git merge -q --ff-only "origin/$TARGET_BRANCH" 2>&1 | tail -n 3 || fail "could not fast-forward $TARGET_BRANCH"
  else
    CODE_CHANGED=1
    git checkout -q -b "$TARGET_BRANCH" --track "origin/$TARGET_BRANCH" 2>&1 | tail -n 3 || fail "checkout $TARGET_BRANCH failed"
  fi
  BRANCH="$TARGET_BRANCH"
  SUMMARY="switched to $TARGET_BRANCH"
else
  # 2b. Fetch + compare (auto-discover remote state)
  git fetch origin "+refs/heads/$BRANCH:refs/remotes/origin/$BRANCH" 2>&1 | tail -n 3 || fail "cannot reach origin - check network"
  BEHIND=$(git rev-list --count "HEAD..origin/$BRANCH")
  AHEAD=$(git rev-list --count "origin/$BRANCH..HEAD")
  echo "📌 Behind: $BEHIND, Ahead: $AHEAD"
  [[ "$AHEAD" -gt 0 ]] && fail "local branch is $AHEAD commit(s) ahead - push or reset first"
  [[ "$BEHIND" -eq 0 ]] && { echo "✅ Already up to date"; set_phase "done" "Already up to date" "done"; exit 0; }
  TARGET_HEAD=$(git rev-parse "origin/$BRANCH")

  # 3. Pull (fast-forward only - never merges, never touches ignored DBs)
  set_phase "pull" "Pulling $BEHIND commit(s) from origin/$BRANCH"
  CODE_CHANGED=1
  git merge -q --ff-only "origin/$BRANCH" 2>&1 | tail -n 5 || fail "pull failed (non fast-forward?)"
  SUMMARY="$BEHIND commit(s) pulled"
fi
echo "📌 Now at: $BRANCH $(git log -1 --format='%h %s')"

# 4. Dependencies: reinstall frontend packages only when they changed
if ! git diff --quiet "$OLD_HEAD" HEAD -- frontend/package.json frontend/package-lock.json; then
  set_phase "dependencies" "Installing frontend dependencies"
  # --include=dev: the build tools (Tailwind, TypeScript) are dev dependencies,
  # and npm leaves them out when NODE_ENV=production (homeflix.service sets it).
  (cd "$REPO_DIR/frontend" && npm install --include=dev --no-audit --no-fund 2>&1 | tail -n 5) || fail "npm install failed"
  echo "✅ Dependencies installed"
fi

# 5. Backend build (into a new file; the previous binary is kept as .prev)
set_phase "build-backend" "Building Go backend"
cd "$REPO_DIR/backend"
rm -f homeflix-backend.new
go build -tags sqlite_fts5 -o homeflix-backend.new . 2>&1 | tail -n 5 || fail "backend build failed"
[[ -s homeflix-backend.new ]] || fail "backend build produced no binary"
echo "✅ Backend built"
cd "$REPO_DIR"

# 6. Frontend build, beside the live one: the site keeps serving .next.
#    The full output goes to update-build-output.txt. If the build fails, the
#    web packages are reinstalled (they may differ from the lockfile, e.g. after
#    an interrupted install) and the build is tried once more.
BUILD_OUT="$REPO_DIR/update-build-output.txt"
build_frontend() {
  rm -rf "$NEXT_BUILD"
  HOMEFLIX_NEXT_DIST=.next-build npm run build >"$BUILD_OUT" 2>&1 && [[ -s "$NEXT_BUILD/BUILD_ID" ]]
}
set_phase "build-frontend" "Building Next.js frontend (takes a few minutes)"
cd "$REPO_DIR/frontend"
# The build needs its dev dependencies. An earlier update could have run
# `npm install` under NODE_ENV=production, which removes them: put them back.
if ! node -e "require.resolve('@tailwindcss/postcss'); require.resolve('tailwindcss'); require.resolve('typescript')" >/dev/null 2>&1; then
  echo "📌 Build tools missing from node_modules - installing them"
  set_phase "dependencies" "Installing the web build tools"
  npm install --include=dev --no-audit --no-fund 2>&1 | tail -n 5 || echo "⚠️ npm install failed"
  git -C "$REPO_DIR" checkout -q -- frontend/package-lock.json 2>/dev/null || true
fi
if ! build_frontend; then
  echo "⚠️ Frontend build failed - last lines:"
  tail -n 60 "$BUILD_OUT"
  set_phase "build-frontend" "Web build failed - reinstalling web packages and trying once more"
  npm install --include=dev --no-audit --no-fund 2>&1 | tail -n 5 || echo "⚠️ npm install failed"
  # Put back the lockfile if npm rewrote it, so the tree stays clean.
  git -C "$REPO_DIR" checkout -q -- frontend/package-lock.json 2>/dev/null || true
  # A build that ran out of memory gets a larger heap on the second try.
  if grep -q "heap out of memory" "$BUILD_OUT"; then
    export NODE_OPTIONS="${NODE_OPTIONS:+$NODE_OPTIONS }--max-old-space-size=4096"
    echo "📌 Retrying with NODE_OPTIONS=$NODE_OPTIONS"
  fi
  if ! build_frontend; then
    echo "❌ Frontend build failed again - last lines (full output: $BUILD_OUT):"
    tail -n 60 "$BUILD_OUT"
    # Without the terminal colour codes, so it reads cleanly in Settings.
    DETAIL="$(tail -n 60 "$BUILD_OUT" | sed 's/\x1b\[[0-9;]*[A-Za-z]//g')"
    fail "frontend build failed (see the build output below, or update-build-output.txt)"
  fi
fi
tail -n 8 "$BUILD_OUT"
echo "✅ Frontend built"
cd "$REPO_DIR"

if [[ "$DRY_RUN" -eq 1 ]]; then
  # Leave the live build alone; put the code back where it was.
  rm -f "$REPO_DIR/backend/homeflix-backend.new"
  rollback >/dev/null 2>&1
  echo "✅ Dry run complete - builds passed, nothing swapped or restarted"
  set_phase "done" "Dry run complete ($SUMMARY: both builds passed, nothing was changed)" "done"
  exit 0
fi

# 7. Swap the new builds in, keeping the previous ones for a rollback.
set_phase "swap" "Switching to the new build"
printf '%s %s\n' "$OLD_BRANCH" "$OLD_HEAD" > "$REPO_DIR/.update-previous"
cd "$REPO_DIR/frontend"
rm -rf .next-prev
if [[ -d .next ]]; then mv .next .next-prev || fail "could not set the old frontend build aside"; fi
if ! mv "$NEXT_BUILD" .next; then
  [[ -d .next-prev ]] && mv .next-prev .next
  fail "could not switch to the new frontend build"
fi
cd "$REPO_DIR/backend"
[[ -f homeflix-backend ]] && mv -f homeflix-backend homeflix-backend.prev
mv -f homeflix-backend.new homeflix-backend
cd "$REPO_DIR"
CODE_CHANGED=0 # builds succeeded and are in place: keep the new code from here on

# 8. Restart
# Running inside the systemd service (homeflix.service)? systemd exports
# INVOCATION_ID to every process it starts, and this job inherits it from the
# backend. Stopping the app ends the service, systemd kills this job too and
# restarts HomeFlix on the new code; the new server marks the update done
# (FinalizeUpdateAfterRestart). So: write the final message first, never
# start a second copy via start.sh, and let systemd do the restart.
FINAL_MSG="$SUMMARY on $BRANCH $(git log -1 --format='%h %s')"
set_phase "restart" "Restarting services - $FINAL_MSG"
if [[ -n "${INVOCATION_ID:-}" ]] && command -v systemctl >/dev/null 2>&1; then
  echo "🔁 Managed by systemd - stopping the app; systemd restarts it on the new code"
  bash "$REPO_DIR/stop.sh" >/dev/null 2>&1
  bash "$REPO_DIR/scripts/stop-service.sh" >/dev/null 2>&1
  # Normally killed by systemd right here. If not (KillMode=process), the
  # service still restarts via Restart=always; nothing else to do.
  sleep 30
  exit 0
fi
bash "$REPO_DIR/stop.sh" >/dev/null 2>&1
bash "$REPO_DIR/scripts/stop-service.sh" >/dev/null 2>&1
sleep 6
pkill -f "next-server" 2>/dev/null || true
sleep 2
bash "$REPO_DIR/start.sh" 2>&1 | tail -n 6
set_phase "done" "Update complete ($FINAL_MSG) - services restarted" "done"
echo "🎉 Update complete"
