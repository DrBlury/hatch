#!/usr/bin/env bash
# Run in a new directory. No cluster, database or credentials are required.
set -euo pipefail
example=$(cd "$(dirname "$0")" && pwd)
cli=${HATCH_BIN:-hatch}
"$cli" init returns --module example.org/returns --target shared \
  --openapi "$example/openapi.yaml" --operation admitReturn \
  --accept admitReturn=returns.new --subscription accounting --operations read
cd returns
"$cli" add Journal --type json --consume returns.new --subscription audit
cp "$example/accounting.go.example" handlers/receive1.go
cp "$example/journal.go.example" handlers/journal.go
cp "$example/schema.sql" returns.sql
"$cli" validate
"$cli" events --check
"$cli" contracts
go test -mod=readonly ./...
