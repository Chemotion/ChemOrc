#!/usr/bin/env bash
# The details Windows shows of chemOrc.exe (publisher, product, version; the fixed ones are in winres/winres.json).
#   windows-details.sh make <version>          writes rsrc_windows_amd64.syso, which the next Windows build includes
#   windows-details.sh check <version> <exe>   fails unless the exe has them
set -euo pipefail
cd "$(dirname "$0")/../.."
version="${2:?version}"
winres() { GOOS="" GOARCH="" go run github.com/tc-hib/go-winres@v0.3.3 "$@"; }
case "${1:-}" in
make)
  winres make --arch amd64 --product-version "$version" --file-version "$version"
  ;;
check)
  dir="$(mktemp -d)"
  trap 'rm -rf "$dir"' EXIT
  winres extract --dir "$dir" "${3:?exe}"
  for want in '"ProductName": "chemOrc"' '"CompanyName": "Team Chemotion, KIT"' "\"ProductVersion\": \"$version\"" "\"FileVersion\": \"$version\""; do
    if ! grep -qF -- "$want" "$dir/winres.json"; then
      echo "::error::$3 lacks $want in its Windows details"
      exit 1
    fi
  done
  echo "$3 has its Windows details, version $version"
  ;;
*)
  echo "usage: windows-details.sh make <version> | check <version> <exe>" >&2
  exit 2
  ;;
esac
