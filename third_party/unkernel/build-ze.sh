#!/usr/bin/env bash
# Cross-compile the current checkout's daemon for the browser guest.
set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 || -d $1 ]]; then
    echo "Usage: $0 OUTPUT_FILE [PATCHED_GOROOT]" >&2
    exit 2
fi
output=$(realpath -m -- "$1")
root=$(cd "$(dirname "$0")/../.." && pwd)
tree=${2:+$(realpath -- "$2")}
cd "$root"

# Match the regular Linux launcher and take every feature gate from the manifest.
. ./feature-tags
tags=ze_core,ze_distro,$(feature_tags "$root/feature-gates.txt" ",")
pin=$(awk '$1 == "go" {v="go" $2} $1 == "toolchain" {v=$2; exit} END {print v}' go.mod)
export GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOVCS='*:off'
export GOENV=off GOWORK=off GOFLAGS= GOEXPERIMENT= CGO_ENABLED=0
unset GOOS GOARCH GOARM GOARM64 GOAMD64 GO386 GOMIPS GOMIPS64 GOPPC64 GORISCV64 GOWASM
if [[ -n $tree ]]; then
    # A prepared tree references the real host toolchain by absolute paths.
    # Both it and those targets must be mounted at usable paths in a container.
    export GOROOT="$tree" PATH="$tree/bin:$PATH"
    go_bin=$tree/bin/go
else
    go_bin=go
fi
actual=$("$go_bin" env GOVERSION)
if [[ $actual != "$pin" ]]; then
    printf 'The checkout requires %s and the selected toolchain is %s. Put the pinned Go bin directory first on PATH.\n' "$pin" "$actual" >&2
    exit 1
fi
# Compile the current YANG sources on the host before targeting the guest.
"$go_bin" run -mod=vendor ./internal/le/yang/glue/gen ensure

if [[ -z $tree ]]; then
    tree=$(go run -mod=vendor ./internal/le/go/stdpatch/goroot)
    export GOROOT="$tree" PATH="$tree/bin:$PATH"
fi

# Keep the normal date-based version and the Go VCS record. The latter
# includes the checkout revision and whether local files changed.
read -r version build_date <<< "$(date -u '+%y.%m.%d %Y-%m-%dT%H:%M:%SZ')"
mkdir -p -- "$(dirname "$output")"
GOOS=linux GOARCH=arm64 GOARM64=v8.0 "$tree/bin/go" build \
    -mod=vendor -trimpath -buildvcs=true -p "${JOBS:-2}" -tags "$tags" \
    -ldflags "-s -w -X main.version=$version -X main.buildDate=$build_date" \
    -o "$output" ./cmd/ze
