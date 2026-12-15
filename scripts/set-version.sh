#!/usr/bin/env bash
set -euo pipefail

version="${1#v}"
if [[ -z "$version" ]]; then
  echo "usage: scripts/set-version.sh <version>" >&2
  exit 2
fi
if ! [[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+([.-][0-9A-Za-z.-]+)?$ ]]; then
  echo "invalid version: $version" >&2
  exit 2
fi

perl -0pi -e 's/^  version: "[^"]+"/  version: "'"$version"'"/m' build/config.yml
perl -0pi -e 's/const Version = "[^"]+"/const Version = "'"$version"'"/' internal/version/version.go
if command -v npm >/dev/null 2>&1; then
  (cd frontend && npm version "$version" --no-git-tag-version --allow-same-version >/dev/null)
else
  perl -0pi -e 's/"version": "[^"]+"/"version": "'"$version"'"/' frontend/package.json
fi

echo "version set to $version"
