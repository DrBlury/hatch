#!/usr/bin/env bash
# Run in a directory that does not contain a settlement service.
set -euo pipefail
example=$(cd "$(dirname "$0")" && pwd)
hatch_bin=${HATCH_BIN:-hatch}
"$hatch_bin" init settlement --target kubernetes --template minimal --with-api \
  --with-workflows --operations replay --module example.org/settlement
cd settlement
"$hatch_bin" api generate-schema Payment --type requests \
  --properties "reference:string:required:nonblank:max=64,cents:uint32:required:min=1:max=1000000,wait_seconds:uint32:required:min=5:max=86400"
"$hatch_bin" api add-endpoint Submit --path /settlements --method post \
  --request Payment --publish payments.start
"$hatch_bin" add Begin --type json --consume payments.start --publish payments.authorized
"$hatch_bin" add Verify --type json --consume payments.authorized --subscription billing \
  --publish billing.confirmed
"$hatch_bin" add Record --type json --consume payments.authorized --subscription audit \
  --publish audit.confirmed,audit.duplicate
"$hatch_bin" add Collect --type json --consume billing.confirmed,audit.confirmed,audit.duplicate
"$hatch_bin" add Decide --type json --consume payments.ready,payments.expired
# These paths belong only to the project just created. init rejects a pre-existing directory.
for name in begin collect decide; do
  cp "$example/$name.go.example" "handlers/$name.go"
done
"$hatch_bin" contracts
go test -mod=readonly ./...
