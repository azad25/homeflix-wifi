#!/usr/bin/env bash
# Opt-in Ubuntu build for a separate checkout of the ISP branch. No service,
# routing, database or existing environment changes are performed here.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd -P)"
cd "$root"
for tool in go npm openssl; do
  command -v "$tool" >/dev/null || { echo "Missing dependency: $tool" >&2; exit 1; }
done
go version >/dev/null
(
  cd backend
  go test ./internal/external
  go build -buildvcs=false -o homeflix-server .
)
(
  cd frontend
  if [[ ! -x node_modules/.bin/next ]]; then npm ci --no-audit --no-fund; fi
  npm run build
)
config=backend/.env.isp.local
umask 077
if [[ ! -e "$config" && ! -L "$config" && -z "${HOMEFLIX_EXTERNAL_DIR:-}" ]] &&
   ! grep -Eq '^[[:space:]]*(export[[:space:]]+)?HOMEFLIX_EXTERNAL_DIR[[:space:]]*=' backend/.env 2>/dev/null; then
  dir="${XDG_DATA_HOME:-$HOME/.local/share}/homeflix/external"
  [[ "$dir" = /* ]] || { echo "Expected an absolute data directory" >&2; exit 1; }
  ( set -o noclobber
    printf 'HOMEFLIX_EXTERNAL_DIR=%s\n' "$dir" > "$config" )
fi
if [[ -f "$config" && ! -L "$config" && -O "$config" ]]; then
  chmod 600 "$config"
fi
key=backend/.env.isp-session.local
if [[ -z "${HOMEFLIX_SETTINGS_SIGNING_KEY:-}" ]]; then
  if [[ ! -e "$key" && ! -L "$key" ]]; then
    ( set -o noclobber; openssl rand -hex 32 > "$key" )
  fi
  [[ -f "$key" && ! -L "$key" && $(stat -c %a "$key") == 600 ]] && grep -Eq '^[0-9a-f]{64}$' "$key" ||
    { echo "Invalid private settings signing key or permissions"; exit 1; }
fi
echo "ISP settings use the existing HomeFlix PIN. No additional login required."
echo "Build complete. Start the backend from backend/ and the frontend from frontend/. No services were restarted."
