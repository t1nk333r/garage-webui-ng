#!/usr/bin/env bash
# Rebuilds the favicons and app icons in public/ from the SVGs here.
# Needs rsvg-convert (librsvg) and ImageMagick 7 (magick).
#
#   logo.svg     the mark, used at 24 px and up (also src/assets/webui-logo.svg
#                and public/favicon.svg)
#   logo-32.svg  the mark redrawn on the 32 px grid, three thin slats
#   logo-16.svg  the mark redrawn on the 16 px grid, two slats
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
public="$here/../../public"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# The mark on a navy tile: $1 mark size as a fraction of the tile, $2 corner
# radius out of 100, $3 output SVG.
tile() {
  local scale offset lift
  scale=$(awk -v f="$1" 'BEGIN { print 100 * f / 32 }')
  offset=$(awk -v f="$1" 'BEGIN { print (100 - 100 * f) / 2 }')
  # The house spans y 5 to 28 of 32, half a unit below center.
  lift=$(awk -v f="$1" 'BEGIN { print (100 - 100 * f) / 2 - 0.5 * 100 * f / 32 }')
  {
    echo '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">'
    echo "<rect width=\"100\" height=\"100\" rx=\"$2\" fill=\"#24273a\"/>"
    echo "<g transform=\"translate($offset $lift) scale($scale)\">"
    sed -n '/<path\|<rect/p' "$here/logo.svg"
    echo '</g></svg>'
  } > "$3"
}

tile 0.70 22 "$tmp/any.svg"      # android-chrome: rounded tile
tile 0.62 0 "$tmp/apple.svg"     # iOS rounds the corners itself
tile 0.56 0 "$tmp/maskable.svg"  # inside the 80% safe circle

rsvg-convert -w 16 -h 16 "$here/logo-16.svg" -o "$public/favicon-16x16.png"
rsvg-convert -w 32 -h 32 "$here/logo-32.svg" -o "$public/favicon-32x32.png"
rsvg-convert -w 48 -h 48 "$here/logo-32.svg" -o "$tmp/48.png"
magick "$public/favicon-16x16.png" "$public/favicon-32x32.png" "$tmp/48.png" "$public/favicon.ico"
rsvg-convert -w 180 -h 180 "$tmp/apple.svg" -o "$public/apple-touch-icon.png"
for s in 192 512; do
  rsvg-convert -w "$s" -h "$s" "$tmp/any.svg" -o "$public/android-chrome-${s}x${s}.png"
  rsvg-convert -w "$s" -h "$s" "$tmp/maskable.svg" -o "$public/maskable-${s}x${s}.png"
done
cp "$here/logo.svg" "$public/favicon.svg"
cp "$here/logo.svg" "$here/../../src/assets/webui-logo.svg"
echo "icons written to $public"
