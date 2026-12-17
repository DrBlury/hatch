#!/usr/bin/env bash
# Run only on a trusted local build from this checkout, on macOS or Linux.
set -euo pipefail

if [[ -f dist/hatch-start.html ]]; then
  cp dist/hatch-start.html dist/packages/
fi
python3 -B tests/release.py

export GOWORK=off
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT
tar -xzf "dist/packages/hatch_$(go env GOOS)_$(go env GOARCH).tar.gz" -C "$scratch"
revision="$(git rev-parse HEAD)"
version="$("$scratch/hatch" --version)"
echo "$version"
if [[ $# == 0 ]]; then
  [[ "$version" == "Hatch v"*"-snapshot (${revision:0:12}, "* ]]
else
  [[ "$version" == "Hatch $1 (${revision:0:12}, "* ]]
fi

cd "$scratch"
./hatch init dispatch --template minimal --with-api --module example.org/dispatch
cd dispatch
../hatch validate
../hatch contracts
go test -mod=readonly ./...
