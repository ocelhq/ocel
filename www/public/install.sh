#!/bin/sh
set -eu

releases="${OCEL_RELEASES:-https://github.com/ocelhq/ocel/releases}"
destination="$HOME/.local/bin"

fail() {
  echo "install.sh: $1" >&2
  exit 1
}

for program in curl tar; do
  command -v "$program" >/dev/null || fail "ocel needs $program to install"
done

if command -v sha256sum >/dev/null; then
  sum() { sha256sum "$1" | cut -d ' ' -f 1; }
elif command -v shasum >/dev/null; then
  sum() { shasum -a 256 "$1" | cut -d ' ' -f 1; }
else
  fail "ocel needs sha256sum or shasum to check the download"
fi

system="$(uname -s) $(uname -m)"
case "$system" in
  "Darwin arm64") target=darwin_arm64 ;;
  "Darwin x86_64") target=darwin_amd64 ;;
  "Linux arm64" | "Linux aarch64") target=linux_arm64 ;;
  "Linux x86_64") target=linux_amd64 ;;
  *) fail "this script installs ocel on macOS and Linux, not $system. On Windows, run npm install -g @ocel/cli" ;;
esac

version="${OCEL_VERSION:-}"
if [ -z "$version" ]; then
  latest=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "$releases/latest") || fail "can't reach $releases"
  version="${latest##*/}"
fi
version="${version#v}"
case "$version" in
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) fail "can't find the latest version at $releases" ;;
esac

archive="ocel_${version}_$target.tar.gz"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT TERM

for file in "$archive" checksums.txt; do
  curl -fsSL --retry 3 -o "$work/$file" "$releases/download/v$version/$file" ||
    fail "can't download $releases/download/v$version/$file"
done
grep -qx "$(sum "$work/$archive")  $archive" "$work/checksums.txt" ||
  fail "$archive doesn't match checksums.txt, so nothing was installed"

tar -xzf "$work/$archive" -C "$work" ocel
mkdir -p "$destination"
cp "$work/ocel" "$destination/.ocel.$$"
mv -f "$destination/.ocel.$$" "$destination/ocel"
echo "Installed ocel $version in $destination"

found=$(command -v ocel || true)
if [ -z "$found" ]; then
  echo "Add it to your PATH: export PATH=\"$destination:\$PATH\""
elif [ "$found" != "$destination/ocel" ]; then
  echo "Your shell runs another ocel first: $found"
fi
