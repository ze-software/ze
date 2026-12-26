#!/usr/bin/env bash
# Serve the generated site with a fresh, self-signed preview certificate, and,
# on the next port with the same certificate, the review nightly site under
# ../gh-pages/tmp/nightly/. That second origin answers as the nightly site's
# Pages host does: access-control-allow-origin *, no COOP or COEP header, so a
# lab build under review loads cross-origin as visitors load the published one
# (docs/contributing/gh-pages.md, "Review a lab build before it is published").
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
if [[ ! -f ../gh-pages/index.html ]]; then
    printf 'The preview site is missing. Build it with ./le site build first.\n' >&2
    exit 1
fi

export ZE_PREVIEW_PORT="${ZE_PREVIEW_PORT:-8444}"
if [[ ! $ZE_PREVIEW_PORT =~ ^[0-9]+$ ]] || (( ZE_PREVIEW_PORT < 1 || ZE_PREVIEW_PORT > 65534 )); then
    printf 'ZE_PREVIEW_PORT must be a TCP port from 1 to 65534, so the review nightly can listen on the next port (got %q).\n' "$ZE_PREVIEW_PORT" >&2
    exit 1
fi
export ZE_PREVIEW_NIGHTLY_PORT=$((ZE_PREVIEW_PORT + 1))

# No "scope global": the ip command on macOS (iproute2mac) refuses it.
addresses=$(ip -o -4 address show up | awk '$4 !~ /^127\./ {sub(/\/.*/, "", $4); print $4}' | sort -u)
names=DNS:localhost,IP:127.0.0.1
urls=("https://localhost:${ZE_PREVIEW_PORT}/")
nightly_urls=("https://localhost:${ZE_PREVIEW_NIGHTLY_PORT}/")
while IFS= read -r address; do
    [[ -n $address ]] || continue
    names+=",IP:$address"
    urls+=("https://$address:${ZE_PREVIEW_PORT}/")
    nightly_urls+=("https://$address:${ZE_PREVIEW_NIGHTLY_PORT}/")
done <<< "$addresses"

umask 077
tls_dir=$(mktemp -d)
export ZE_PREVIEW_TLS_CERT="$tls_dir/site.crt"
export ZE_PREVIEW_TLS_KEY="$tls_dir/site.key"
cleanup() {
    if [[ -e $ZE_PREVIEW_TLS_CERT ]]; then rm -- "$ZE_PREVIEW_TLS_CERT"; fi
    if [[ -e $ZE_PREVIEW_TLS_KEY ]]; then rm -- "$ZE_PREVIEW_TLS_KEY"; fi
    rmdir -- "$tls_dir"
}
trap cleanup EXIT

openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -sha256 -days 1 \
    -subj '/CN=Ze HTTPS preview' -addext "subjectAltName=$names" \
    -keyout "$ZE_PREVIEW_TLS_KEY" -out "$ZE_PREVIEW_TLS_CERT"

printf 'HTTPS preview on %s\n' "${urls[@]}"
printf 'Review nightly (../gh-pages/tmp/nightly/) on %s\n' "${nightly_urls[@]}"
if [[ ! -d ../gh-pages/tmp/nightly ]]; then
    printf 'No review nightly is published yet, so that address answers 404 until one is: see docs/contributing/gh-pages.md, "Review a lab build before it is published".\n'
fi
printf 'Self-signed certificate: %s\n' "$ZE_PREVIEW_TLS_CERT"
caddy run --config - --adapter caddyfile <<'CADDYFILE' &
{
	admin off
	auto_https disable_redirects
}

https://:{$ZE_PREVIEW_PORT:8444} {
	bind 0.0.0.0
	tls "{$ZE_PREVIEW_TLS_CERT}" "{$ZE_PREVIEW_TLS_KEY}"
	root * ../gh-pages
	header {
		Cross-Origin-Opener-Policy same-origin
		Cross-Origin-Embedder-Policy require-corp
	}
	file_server {
		hide .git
	}
}

https://:{$ZE_PREVIEW_NIGHTLY_PORT:8445} {
	bind 0.0.0.0
	tls "{$ZE_PREVIEW_TLS_CERT}" "{$ZE_PREVIEW_TLS_KEY}"
	root * ../gh-pages/tmp/nightly
	header Access-Control-Allow-Origin *
	@module path *.mjs
	header @module Content-Type "text/javascript; charset=utf-8"
	@wasm path *.wasm
	header @wasm Content-Type application/wasm
	file_server
}
CADDYFILE
caddy_pid=$!

stop_caddy() {
    kill -TERM "$caddy_pid" 2>/dev/null || true
    wait "$caddy_pid" || true
}
trap 'stop_caddy; exit 130' INT
trap 'stop_caddy; exit 143' TERM
wait "$caddy_pid"
