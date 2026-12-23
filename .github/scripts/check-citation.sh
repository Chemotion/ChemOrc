#!/usr/bin/env bash
# Checks CITATION.cff against a release tag: check-citation.sh <tag> [file]
# - every tag: `version` is the release the tag belongs to (3.0.0 for 3.0.0-rc.1)
# - a full release: `date-released` is set, within 7 days of the tagged commit,
#   so the date of an earlier release can't stay behind
set -euo pipefail

tag="${1:?usage: check-citation.sh <tag> [file]}"
file="${2:-CITATION.cff}"
fail() { echo "::error file=CITATION.cff::$*"; exit 1; }

# a top-level key's value, without quotes and trailing comment
value() { sed -nE "s/^$1:[[:space:]]*[\"']?([^\"'#[:space:]]+).*/\1/p" "$file" | head -n 1; }

version="$(value version)"
want="${tag%%-*}"
[ "$version" = "$want" ] || fail "version is '${version}', expected '${want}' for the tag ${tag}"

if [ "$tag" = "$want" ]; then
  released="$(value date-released)"
  [[ "$released" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]] || fail "date-released is '${released}', a full release needs it as YYYY-MM-DD"
  day="$(date -u -d "$released" +%s 2>/dev/null)" || fail "date-released '${released}' is not a date"
  commit="$(git show -s --format=%ct HEAD)"
  days=$(((day - commit) / 86400))
  [ "${days#-}" -le 7 ] || fail "date-released ${released} is more than 7 days from the tagged commit"
fi
echo "CITATION.cff fits ${tag}"
