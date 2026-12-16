#!/bin/bash
# Put HomeFlix back on the version it ran before the last update:
# the previous commit (saved in .update-previous by perform-update.sh) and the
# previous web build (frontend/.next-prev). Then restart.
#
# Usage: scripts/rollback-update.sh [--no-restart]
# Turn automatic updates off first (Settings > Updates) or it will update
# again on its next check.
set -u
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_DIR" || exit 1
[[ -f .update-previous ]] || { echo "❌ No previous version recorded (.update-previous)"; exit 1; }
read -r OLD_BRANCH OLD_HEAD < .update-previous
[[ -n "$OLD_BRANCH" && -n "$OLD_HEAD" ]] || { echo "❌ .update-previous is unreadable"; exit 1; }
git cat-file -e "$OLD_HEAD^{commit}" 2>/dev/null || { echo "❌ Commit $OLD_HEAD is not in this clone"; exit 1; }
echo "↩️ Rolling back to $OLD_BRANCH @ ${OLD_HEAD:0:12}"
git checkout -q "$OLD_BRANCH" && git reset -q --hard "$OLD_HEAD" || { echo "❌ git reset failed"; exit 1; }
cd frontend
if [[ -d .next-prev ]]; then
  rm -rf .next-bad && { [[ -d .next ]] && mv .next .next-bad; mv .next-prev .next; } && rm -rf .next-bad
  echo "✅ Previous web build restored"
else
  echo "⚠️ No previous web build kept: rebuilding (a few minutes)"
  npm run build 2>&1 | tail -n 5 || { echo "❌ frontend build failed"; exit 1; }
fi
cd "$REPO_DIR/backend"
[[ -f homeflix-backend.prev ]] && mv -f homeflix-backend.prev homeflix-backend
cd "$REPO_DIR"
rm -f .update-previous
[[ "${1:-}" == "--no-restart" ]] && { echo "✅ Rolled back; restart HomeFlix to use it"; exit 0; }
if systemctl is-active --quiet homeflix 2>/dev/null; then
  echo "🔁 Restarting homeflix.service"
  sudo systemctl restart homeflix || echo "⚠️ Restart it yourself: sudo systemctl restart homeflix"
else
  bash stop.sh >/dev/null 2>&1; bash scripts/stop-service.sh >/dev/null 2>&1; sleep 4
  bash start.sh 2>&1 | tail -n 6
fi
echo "✅ Rolled back to ${OLD_HEAD:0:12}"
