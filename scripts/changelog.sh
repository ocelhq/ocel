#!/bin/sh
set -eu

case $1 in
auto | patch | minor | major) version=$(changie next "$1") ;;
*) version="v${1#v}" ;;
esac

if ! printf '%s\n' "$version" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'; then
  echo "$version isn't a version like 0.0.6" >&2
  exit 1
fi
if git rev-parse --quiet --verify "refs/tags/$version" >/dev/null || npm view "@ocel/cli@${version#v}" version 2>/dev/null | grep -q .; then
  echo "$version is already released" >&2
  exit 1
fi

if [ "$2" = true ]; then
  candidate="rc.$(($(git tag --list "$version-rc.*" | wc -l) + 1))"
  changie batch "$version" --prerelease "$candidate" --keep >&2
  version="$version-$candidate"
else
  changie batch "$version" --remove-prereleases >&2
fi
changie merge >&2

echo "version=$version"
