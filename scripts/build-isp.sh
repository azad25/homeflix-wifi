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
if [[ -n "${HOMEFLIX_EXTERNAL_ADMIN_TOKEN:-}" || -n "${HOMEFLIX_EXTERNAL_DIR:-}" ]] ||
   grep -Eq '^[[:space:]]*(export[[:space:]]+)?HOMEFLIX_EXTERNAL_(ADMIN_TOKEN|DIR)[[:space:]]*=' backend/.env 2>/dev/null; then
  echo "Existing external server settings detected. No credentials changed."
elif [[ -e "$config" || -L "$config" ]]; then
  echo "Preserving existing $config."
else
  umask 077
  dir="${XDG_DATA_HOME:-$HOME/.local/share}/homeflix/external"
  [[ "$dir" = /* ]] || { echo "Expected an absolute data directory" >&2; exit 1; }
  token="$(openssl rand -hex 32)"
  ( set -o noclobber
    printf 'HOMEFLIX_EXTERNAL_ADMIN_TOKEN=%s\nHOMEFLIX_EXTERNAL_DIR=%s\n' "$token" "$dir" > "$config" )
  unset token
  echo "Private credentials saved in $config. Read the token locally only."
fi
echo "Build complete. Start the backend from backend/ and the frontend from frontend/. No services were restarted."
