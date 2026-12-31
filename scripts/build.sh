#!/bin/sh
# Cross-compiles radio-api into dist/ for the target platforms (pure Go, no cgo), in two variants:
#   full:    with image processing (logo conversion and the logo cache) and Swagger UI
#   minimal: without it (build tag minimal); the image route answers 501, logos link to the outside,
#            and /api/ links to the OpenAPI specs instead of showing Swagger UI
# OUT_DIR overrides the output directory. For big servers, SERVER_LIMIT_FACTOR and USER_LIMIT_FACTOR (whole numbers
# from 1 to 100, default 1) multiply the limits of the app, see docs/Development.md. Releases are built with 1.
set -eu

cd "$(dirname "$0")/.."

out="${OUT_DIR:-dist}"
rm -rf "$out"
mkdir -p "$out"

# Set in internal/utils/limit/factor.go. The linker ignores wrong names, so they must match the variables there.
limits="kimb-technologies.eu/radio-api/internal/utils/limit"
ldflags="-s -w"
ldflags="$ldflags -X $limits.serverLimitFactor=${SERVER_LIMIT_FACTOR:-1}"
ldflags="$ldflags -X $limits.userLimitFactor=${USER_LIMIT_FACTOR:-1}"

targets="
linux/amd64
linux/arm64
linux/arm/7
linux/arm/6
darwin/arm64
windows/amd64
"

for variant in full minimal; do
	tags=""
	[ "$variant" = "minimal" ] && tags="minimal"

	for target in $targets; do
		goos=$(echo "$target" | cut -d/ -f1)
		goarch=$(echo "$target" | cut -d/ -f2)
		goarm=$(echo "$target" | cut -d/ -f3)

		name="radio-api-${variant}-${goos}-${goarch}"
		[ -n "$goarm" ] && name="${name}v${goarm}"
		[ "$goos" = "windows" ] && name="${name}.exe"

		echo "building $name"
		if [ -n "$tags" ]; then
			CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" GOARM="$goarm" \
				go build -trimpath -tags "$tags" -ldflags="$ldflags" -o "$out/$name" ./cmd/radio-api
		else
			CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" GOARM="$goarm" \
				go build -trimpath -ldflags="$ldflags" -o "$out/$name" ./cmd/radio-api
		fi
	done
done

# The radio emulator (cmd/radio-emulator) for the three desktop platforms, without image processing.
emulator_targets="
linux/amd64
darwin/arm64
windows/amd64
"
for target in $emulator_targets; do
	goos=$(echo "$target" | cut -d/ -f1)
	goarch=$(echo "$target" | cut -d/ -f2)

	name="radio-emulator-${goos}-${goarch}"
	[ "$goos" = "windows" ] && name="${name}.exe"

	echo "building $name"
	CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
		go build -trimpath -ldflags="-s -w" -o "$out/$name" ./cmd/radio-emulator
done
