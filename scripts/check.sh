#!/bin/sh
# Runs the checks every change must pass: format, vet, staticcheck, tests.
set -eu
cd "$(dirname "$0")/.."
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
	echo "gofmt needed:"; echo "$unformatted"; exit 1
fi
go vet ./...
go tool staticcheck ./...
go test -race ./...
sh scripts/crossos_test.sh
echo "check: ok"
