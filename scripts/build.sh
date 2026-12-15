#!/bin/sh
# Cross-compiles radio-api into dist/ for the target platforms (pure Go, no cgo).
set -eu

cd "$(dirname "$0")/.."

out="dist"
rm -rf "$out"
mkdir -p "$out"

targets="
linux/amd64
linux/arm64
linux/arm/7
darwin/arm64
windows/amd64
"

for target in $targets; do
	goos=$(echo "$target" | cut -d/ -f1)
	goarch=$(echo "$target" | cut -d/ -f2)
	goarm=$(echo "$target" | cut -d/ -f3)

	name="radio-api-${goos}-${goarch}"
	[ -n "$goarm" ] && name="${name}v${goarm}"
	[ "$goos" = "windows" ] && name="${name}.exe"

	echo "building $name"
	CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" GOARM="$goarm" \
		go build -trimpath -ldflags="-s -w" -o "$out/$name" ./cmd/radio-api
done
