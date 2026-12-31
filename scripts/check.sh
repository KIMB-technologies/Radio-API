#!/bin/sh
# Runs the checks of the CI on the working tree, to use before a push:
#   sh scripts/check.sh
# It runs all of them, shows the output of those that fail, and exits with 1 then.
# The steps are those of the job "test" in .github/workflows/test.yml; change them in both places. The other job of
# the CI builds for all platforms (scripts/build.sh) and tests the Docker images.
set -u

cd "$(dirname "$0")/.."

log=$(mktemp "${TMPDIR:-/tmp}/radio-api-check.XXXXXX") || exit 1
trap 'rm -f "$log"' EXIT
failed=0

# check <name> <command...> runs one check
check() {
	name="$1"
	shift
	printf '%-32s' "$name"
	if "$@" >"$log" 2>&1; then
		echo "ok"
	else
		echo "FAILED"
		cat "$log"
		failed=$((failed + 1))
	fi
}

format() {
	files=$(gofmt -l .) || return 1
	[ -z "$files" ] && return 0
	echo "Run gofmt -w on:"
	echo "$files"
	return 1
}

# The CI compares with the commit. Here the files may have changes that are not committed yet, so they are compared
# with themselves before go generate.
generated() {
	before=$(find . -name '*.gen.go' -exec cksum {} +)
	go generate ./... || return 1
	[ "$before" = "$(find . -name '*.gen.go' -exec cksum {} +)" ] && return 0
	echo "The generated code was out of date. It is up to date now: commit the api.gen.go files."
	return 1
}

check "format" format
check "go.mod and go.sum" go mod tidy -diff
check "generated code" generated
check "vet, full build" go vet ./...
check "test, full build" go test -count=1 ./...
check "vet, minimal build" go vet -tags minimal ./...
check "test, minimal build" go test -count=1 -tags minimal ./...
check "test with the race detector" go test -race -count=1 ./internal/api ./internal/radioserver ./internal/dnsserver ./internal/media/...

echo
if [ -n "$(git status --porcelain)" ]; then
	echo "Note: there are changes that are not committed. The checks include them, a push does not."
fi
if [ "$failed" -gt 0 ]; then
	echo "$failed checks failed"
	exit 1
fi
echo "All checks passed"
