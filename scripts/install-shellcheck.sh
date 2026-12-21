#!/usr/bin/env bash
set -euo pipefail

version=$1
destination=$2
case "$(uname -s)/$(uname -m)" in
  Darwin/arm64) platform=darwin.aarch64 ;;
  Darwin/x86_64) platform=darwin.x86_64 ;;
  Linux/arm64|Linux/aarch64) platform=linux.aarch64 ;;
  Linux/x86_64) platform=linux.x86_64 ;;
  *) printf 'ShellCheck has no release for this platform.\n' >&2; exit 1 ;;
esac

mkdir -p "$(dirname "$destination")"
tmp=$(mktemp -d "$destination.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
asset="shellcheck-$version.$platform.tar.gz"
sha=$(awk -v asset="$asset" '$2 == asset {print $1}' scripts/shellcheck-sha256.txt)
if [[ -z $sha ]]; then
  printf 'Missing checksum for %s\n' "$asset" >&2
  exit 1
fi
curl --fail --silent --show-error --location --retry 3 "https://github.com/koalaman/shellcheck/releases/download/$version/$asset" -o "$tmp/archive"
if command -v sha256sum >/dev/null 2>&1; then
  printf '%s  %s\n' "$sha" "$tmp/archive" | sha256sum -c -
else
  printf '%s  %s\n' "$sha" "$tmp/archive" | shasum -a 256 -c -
fi
tar -xzOf "$tmp/archive" "shellcheck-$version/shellcheck" >"$tmp/shellcheck"
chmod 755 "$tmp/shellcheck"
mv -f "$tmp/shellcheck" "$destination"
