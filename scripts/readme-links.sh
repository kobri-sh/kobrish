#!/usr/bin/env bash
# Points the download links in README.md and README.ar.md at a release:
#   scripts/readme-links.sh v1.0.0-beta-2      (make readme-links passes the current tag)
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
tag="$1"
[[ "$tag" =~ ^v([0-9.]+)-(b|beta-)([0-9]+)$ ]] || { echo "not a release tag: $tag" >&2; exit 1; }
version="${BASH_REMATCH[1]}" build="${BASH_REMATCH[3]}"
if [ "${BASH_REMATCH[2]}" = beta- ]; then
  pkg="$version-beta-$build" label="$version Beta-$build"
else
  pkg="$version-$build" label="$version" # deb and rpm names of final builds
fi
sed -i -E \
  -e "s#v[0-9.]+-(b|beta-)[0-9]+#$tag#g" \
  -e "s#kobrish_[0-9][0-9A-Za-z.-]*_amd64\.deb#kobrish_${pkg}_amd64.deb#g" \
  -e "s#kobrish-[0-9][0-9A-Za-z.-]*\.x86_64\.rpm#kobrish-${pkg}.x86_64.rpm#g" \
  -e "s#(\*\*Version )[0-9.]+( Beta-[0-9]+)?#\1$label#" \
  -e "s#(الإصدار <bdi>)[0-9.]+( Beta-[0-9]+)?#\1$label#" \
  README.md README.ar.md
