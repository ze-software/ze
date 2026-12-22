---
spec: login-identity-for-looking-glass-and-gnmi
topic: Security
feature: gnmi
found-by: review
---

## Before

Neither gNMI nor the looking glass authenticated named operator accounts. Both
accepted at most a single shared bearer token, gNMI recorded every committed
`Set` under the hardcoded actor `"gnmi"` without checking per-user read or write
authorization profiles, and an active gNMI `Subscribe` stream stayed open after
a local user was removed or changed on reload. Enabling the looking glass with
no authentication setting silently served it open to the network, non-loopback
looking-glass listeners carrying a shared token could still run over plain HTTP
or downgrade to HTTP without a database store, and every looking-glass query
ran with an empty caller identity.

Reloading authentication or TLS settings on a running gNMI or looking-glass
server was silently accepted and ignored until restart. The web UI and REST API
returned HTTP 401 responses with no `WWW-Authenticate` challenge, the web UI
monitor control queue returned HTTP 429 without `Cache-Control: no-store` under
`--insecure-web`, and the RFC 8522 looking-glass API returned HTTP 429 on
request-rate limits, 307 HTML redirects on non-canonical well-known paths, and
refused plain-HTTP listeners even when the operator chose an open HTTP listener.

## After

Both `environment gnmi` and `environment looking-glass` carry an explicit
`auth-mode` setting (`user`, `secret`, or `none` on gNMI with default `user`;
`open`, `secret`, or `user` on looking glass with no default), and the shared
secret leaf across gNMI, looking glass, and MCP is named `secret` (renaming MCP
`bearer`/`bearer-list` to `secret`/`secret-list`, environment variables to
`ze.gnmi.secret`, `ze.looking-glass.secret`, and `ze.mcp.secret`, and
`show gnmi`'s `token-set` field to `secret-set`).

In `auth-mode user`, gNMI authenticates `username`/`password` gRPC metadata
(matching `gnmic --username --password`) against the live AAA chain (local,
TACACS+, RADIUS) and `system authorization login-service` sets for `"gnmi"`,
authorizes `Get` and `Subscribe` against `show config running` and `Set`
against `config edit`/`set`/`delete`/`commit` before opening a config session,
audits commits under the real authenticated actor, and terminates open STREAM
subscriptions promptly when a local user is removed, rotated, or excluded.
Loopback-only unauthenticated read-only gNMI requires explicit `auth-mode none`.

In `auth-mode user`, the looking glass provides browser sign-in (`/lg/login`,
`/lg/logout`, `ze-lg-session` cookie) and HTTP Basic authentication across HTML
pages, `/api/looking-glass/*`, and `/.well-known/looking-glass/*`, enforces
per-command authorization profiles with HTTP 403 responses (degrading denied
Team Cymru AS-name lookups to bare AS numbers), audits failures under
`looking-glass`, and closes `/lg/events` SSE streams on user removal or
exclusion. Enabling the looking glass without `auth-mode` is refused by
validation, commit, and reload and leaves only the looking glass down at start.
Non-loopback looking-glass listeners in `secret` or `user` mode require TLS
(no plain HTTP or no-store downgrade), while `open` mode serves HTTP or HTTPS
including the RFC 8522 API. Both gNMI and looking glass limit refused
logins for each client, one IPv4 address or one IPv6 `/64` (`ResourceExhausted` / HTTP 429 with `Retry-After`
and `Cache-Control: no-store`) with Prometheus counters
(`ze_gnmi_login_refused_total`, `ze_lg_login_refused_total`), and reloads that
change running auth or gNMI TLS settings are refused before apply with the
platform restart command.

Every HTTP 401 from the web UI, REST API, and looking glass now carries a
`WWW-Authenticate` challenge; unauthenticated browser visits to the web UI or a
`user`-mode looking glass redirect (`303` / `HX-Redirect`) to `GET /login` or
`GET /lg/login` with a checked `return_to`; every HTTP 429 Ze emits carries
`Cache-Control: no-store`; and the RFC 8522 API answers request-rate limits and
non-canonical well-known paths with JSend HTTP 400.

## Corrects

none

## Exposure

Before this change, configurations enabling `environment looking-glass` without
a token silently exposed BGP routing state publicly, and non-loopback
looking-glass listeners configured with a shared token could serve credentials
over plain HTTP (either with `tls false` or via no-store HTTP downgrade).
Configurations enabling `environment gnmi` with a shared token allowed any
holder of that token to read secrets and commit config without per-user RBAC or
per-user audit attribution, and left open gNMI STREAM subscriptions active
after local user removal. Configurations binding gNMI with TLS and a shared
secret or keeping the looking glass on loopback with TLS were not exposed to
cleartext credential interception, and installations with gNMI and the looking
glass disabled were unaffected.

## Upstream

none

## Asked by

none
