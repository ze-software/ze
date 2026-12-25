# Looking Glass

## Meta

| Field | Value |
|-------|-------|
| Name | Looking Glass |
| Page | docs/features/looking-glass.md |
| Kind | daemon |
| Subsystem | api-web |
| Scope | complete |
| Level | experimental |
| Components | internal/component/lg |
| Real-path tests | test/ui/lg-birdwatcher-counts-unavailable.ci, test/ui/lg-peer-table-flat-payload.ci, test/reload/lg-pki-reference-reload.ci, test/plugin/lg-covering-lookup.ci, test/plugin/lg-aspath-search.ci, test/plugin/lg-token-gate.ci, test/plugin/lg-tls-default-on.ci |
| Docs | docs/features/looking-glass.md |
| Doc review | 2026-12-03: `authMiddleware` enforces explicit `auth-mode` (`open`, `secret`, `user`; no default) with `ze-lg-session` cookies, HTTP Basic Auth, per-command RBAC (HTTP 403 + `resolve cymru asn-name` degradation), `/lg/events` SSE revocation, per-IP refused-login rate limiting (HTTP 429 with `Retry-After` and `Cache-Control: no-store`, `ze_lg_login_refused_total`), `audit.LookingGlass` `auth-fail` logging, non-loopback TLS enforcement in `secret`/`user` modes, and pre-apply reload refusal on running `auth-mode`/`secret` changes. |
| Defect review | 2026-12-03: `spec-login-identity-for-looking-glass-and-gnmi` implemented explicit `auth-mode`, AAA login, RBAC, rate limiting, and RFC 8522/6585/7235/7617 fixes; no open defect remains. |

## Description

Read-only BGP looking glass with HTMX web UI, birdwatcher REST API, RFC 8522 Command Set API, AS path/next-hop/trace graphs, and BMP-monitored route display. Runs on its own configurable port, separate from the web UI. Requires an explicit `auth-mode` whenever enabled (`open` for public read-only access, `secret` for constant-time `Authorization: Bearer <secret>` against `secret`, or `user` for AAA login via `/lg/login` + `ze-lg-session` cookie or HTTP Basic Auth with per-command RBAC returning HTTP 403, `resolve cymru asn-name` bare-ASN degradation, and `/lg/events` SSE revocation on local-user removal or `login-service` exclusion). Refused logins in `secret` and `user` modes are audited under `audit.LookingGlass`, rate-limited for each client, one IPv4 address or one IPv6 `/64` (HTTP 429 with `Retry-After` and `Cache-Control: no-store`), and counted in `ze_lg_login_refused_total{reason}` alongside `ze_aaa_login_service_refused_total{service="looking-glass"}`. Each `server` entry carries its own `tls` leaf, which defaults to **true**; non-loopback endpoints in `secret` or `user` mode require TLS (no plaintext fallback), while `open` mode and loopback endpoints allow plain HTTP. The `certificate` leaf names a `pki { certificate <name> }` entry, and the listener serves that leaf with every intermediate the store holds (or a self-signed certificate when unset). Changing `auth-mode` or `secret` on a running looking glass is refused pre-apply and requires restart. Pages render through templ with typed view models, not `html/template`. <!-- source: internal/component/lg/yang/ze-lg-conf.yang -- leaf auth-mode, leaf secret, leaf tls default true, leaf certificate --> <!-- source: internal/component/lg/auth.go -- authMiddleware, serveSecretAuth, serveUserAuth, handleUILoginPage, handleUILoginPost, callerSessionStillValid --> <!-- source: internal/component/lg/metrics.go -- ze_lg_login_refused_total -->

The route search, the graph and the birdwatcher prefix endpoints read a prefix with its length as a lookup of exactly that prefix, its host bits cleared, and a bare address as a lookup of every route whose prefix contains it, the most specific first for each peer. <!-- source: internal/component/lg/prefix_lookup.go -- parsePrefixLookup -->

A third graph mode, the trace (`/lg/graph?prefix=X&mode=trace`), follows a prefix from each router of the AS, through the routers its BGP next hops name, to the exit router, and then along the AS path to the origin AS. It is built from the one RIB query for the prefix and the peer summary, states the end of every walk under the graph, matches a router by its session address, and does not draw the IGP's hops between two next hops. <!-- source: internal/component/lg/handler_graph.go -- handleTraceGraph --> <!-- source: internal/component/lg/graph_trace.go -- buildTraceGraph, traceNote -->

The route search reads an AS path as AS numbers separated by spaces, matched as a run anywhere in the path, with an optional leading `^` that anchors the run at the start and an optional `$` directly after the last AS number that anchors it at the end, so `65001$` lists the routes AS 65001 originates; any other pattern character is refused. <!-- source: internal/component/lg/aspath_pattern.go -- parseASPathPattern -->

The peers page shows, for each session, the time of its last state change and how often it dropped, and the header of a peer's page shows why it last closed. The three values are read from `show bgp peer`, follow the live stream, and render empty, never as a zero, when the engine sent none. <!-- source: internal/component/lg/handler_ui.go -- extractPeers, peerInfoFrom, connectionsDroppedFrom -->

Every route table has an Age column: how long ago `bgp-rib` last stored a change to the route, with the exact seconds in the cell. A route with no reading renders an empty cell, never a zero, and the birdwatcher API answers `age` with `age_available` beside it. Ages start again when the daemon restarts. <!-- source: internal/component/lg/handler_ui.go -- routeAgeFrom, routeRows --> <!-- source: internal/component/lg/handler_api.go -- transformRoutes -->

AS names appear on looking glass pages and graphs only when `system asn-lookup zone` is configured (tab completion offers `asn.cymru.com` with a comment). Without `system asn-lookup zone`, bare AS numbers are shown with no warning and no DNS queries are sent. <!-- source: internal/component/lg/as_names.go -- ASNameNotConfigured, isASNameNotConfigured --> <!-- source: internal/component/config/system/register_known_servers.go -- knownASNLookupZoneValues -->
