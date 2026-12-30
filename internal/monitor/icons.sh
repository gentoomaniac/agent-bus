#!/bin/sh
# Renders the web app's icons (web/icons/) from docs/assets/logo.svg. Needs rsvg-convert.
# The PNGs are committed; run this only when the logo changes.
set -e
cd "$(dirname "$0")/../.."
logo=docs/assets/logo.svg
out=internal/monitor/web/icons
work=$(mktemp -d "${TMPDIR:-$HOME/.cache}/agent-bus-icons.XXXXXX")
trap 'rm -rf "$work"' EXIT

# The logo's own rounded tile, for browsers and the install dialog.
rsvg-convert -w 192 -o "$out/icon-192.png" "$logo"
rsvg-convert -w 512 -o "$out/icon-512.png" "$logo"

# The same artwork on a square, full-bleed background, shrunk so that it stays inside the safe zone
# (the inner 80% circle) that a maskable icon may be cropped to. iOS rounds the touch icon itself
# and paints transparent corners black, so it gets the full-bleed square too.
full_bleed() {
	sed -e '/<rect width="128"/{s/ rx="28"//;a <g transform="translate(64 64) scale('"$1"') translate(-64 -64)">' -e '}' \
		-e 's#</svg>#</g></svg>#' "$logo" >"$work/$2.svg"
}
full_bleed 0.72 maskable
full_bleed 0.86 touch
rsvg-convert -w 512 -o "$out/icon-maskable-512.png" "$work/maskable.svg"
rsvg-convert -w 180 -o "$out/apple-touch-icon.png" "$work/touch.svg"
