#!/usr/bin/env bash
# Regenerate the synthetic demo repository and every image in docs/.
# The generator uses real git commits, so a full run takes a few minutes.
# Optional overrides: GS_COMMITS, GS_SEED, GS_DOCS, PLAYWRIGHT_DIR.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
tmp="$(mktemp -d "${TMPDIR:-/tmp}/gitstrata-docs.XXXXXX")"
trap 'find "$tmp" -depth -delete 2>/dev/null || true' EXIT
cd "$root"

commits="${GS_COMMITS:-360}"
seed="${GS_SEED:-20260101}"
docs_dir="${GS_DOCS:-docs}"
mkdir -p "$docs_dir"

go build -o "$tmp/gitstrata" .
go build -o "$tmp/gen-demo" ./internal/demo/gen
go build -o "$tmp/docsgen" ./internal/demo/docsgen

"$tmp/gen-demo" -out "$tmp/demo-repo" -seed "$seed" -commits "$commits"
"$tmp/docsgen" -repo "$tmp/demo-repo" -out "$docs_dir"
"$tmp/gitstrata" "$tmp/demo-repo" --html "$tmp/section.html" --theme field --width 20 >/dev/null

if [ -n "${PLAYWRIGHT_MODULE:-}" ] || [ -f "${PLAYWRIGHT_DIR:-/nonexistent}/playwright/index.mjs" ]; then
  export PLAYWRIGHT_MODULE="${PLAYWRIGHT_MODULE:-$PLAYWRIGHT_DIR/playwright/index.mjs}"
  node scripts/shots.mjs --docs "$docs_dir" --html "$tmp/section.html"
  node scripts/browser-check.mjs "$tmp/section.html"
else
  echo "Playwright not found; wrote SVG images only."
  echo "Install it with: npm install --prefix \"\$TMPDIR/gitstrata-pw\" @playwright/test@1.65.0"
  echo "Then set PLAYWRIGHT_DIR=\"\$TMPDIR/gitstrata-pw/node_modules\" and rerun."
fi
