---
spec: no-built-in-servers
topic: Config
feature: none: enforces the cross-cutting no-built-in-servers invariant across IRR, PeeringDB, RIR country groups, Flowtriq DDoS, containers, DNS, NTP, Cymru ASN lookup, appliance heartbeat, and CLI/web completion rather than adding a single new feature (existing declarations in features/ are updated directly)
pages: docs/features/dns-resolver.md, docs/features/looking-glass.md, docs/features/web-interface.md, docs/guide/appliance.md, docs/guide/command-reference.md, docs/guide/configuration.md, docs/guide/containers.md, docs/guide/ddos-mitigation.md, docs/guide/firewall.md, docs/guide/health-checks.md, docs/guide/irr-filtering.md, docs/guide/looking-glass.md, docs/guide/migrating-from-vyos.md, docs/guide/plugins.md
compare: none: searched docs/comparison.md, website/compare/bgp.md, and website/compare/nos.md for built-in hosts (radb, peeringdb.com, docker.io, pool.ntp.org, cymru); none claims built-in external servers, and website/compare/nos.md stays accurate
checked: website/use-cases/appliance-lifecycle/index.md, website/labs/looking-glass-graph/index.html, website/use-cases/fttp-cpe/index.md
---
## Before

Seven subsystems in Ze carried hard-coded external servers and contacted them silently without an operator writing their addresses: IRR defaulted to `whois.radb.net` (`system irr server` and `ze resolve irr`), PeeringDB defaulted to `https://www.peeringdb.com` (`system peeringdb url`, `ze resolve peeringdb`, and `update bgp peer <selector> prefix`), RIR country address groups fetched from five built-in registry HTTPS URLs (`ftp.ripe.net`, `ftp.arin.net`, `ftp.apnic.net`, `ftp.afrinic.net`, `ftp.lacnic.net`), Flowtriq DDoS defaulted to `https://flowtriq.com/api/v1` (`ddos flowtriq api-base`), container image pulls contacted `docker.io` (or an unlisted registry host) with a default client when no `container registry` entry was configured and `registry`/`mirror` entries had no `source-address`, `ze doctor` clock-skew queried `pool.ntp.org`, and Team Cymru ASN lookups (`| origin`, `resolve cymru asn-name`, `ze resolve cymru`, web and Looking Glass ASN names) queried `asn.cymru.com` unconditionally. In addition, web-only mode still initialized IRR, PeeringDB, and Cymru clients, `docs/guide/appliance.md` stated a built-in heartbeat server, and CLI/web completion did not suggest well-known public servers on list keys or show a single suggested server with its comment before applying it.

## After

Ze has no built-in external servers and contacts no outside host unless the operator writes its address (or a peer gives it dynamically, such as DHCP or RA DNS). Default configuration leaves `system irr server`, `system peeringdb url`, `system rir delegation-source`, `ddos flowtriq api-base`, `container registry`, and `system asn-lookup zone` empty, and every external-server setting (`system irr`, `system peeringdb`, `system rir delegation-source` with `url`, `ddos flowtriq`, and `container registry` / `mirror`) now requires an explicit per-server `source-address` (`<ip | auto>`). `ze config validate`, commit, and reload refuse configurations that use IRR, PeeringDB, country address groups (all five registries `ripencc`, `arin`, `apnic`, `afrinic`, `lacnic` must be configured with `url` + `source-address` or a local `file`), enabled Flowtriq, or an unlisted container registry, and offline `ze resolve irr`, `ze resolve peeringdb`, and `ze resolve cymru` refuse when `--server`, `--url`, or `--zone` is omitted. On `ze start`, previously stored IRR prefix lists and country address groups stay enforced untouched when their server or registry entries are absent, with `doctor-service-not-started` naming the exact `set` commands to restore refreshes; an old IRR record without a stored server displays `(unknown)` rather than inventing `whois.radb.net`. Team Cymru ASN lookups now require `system asn-lookup { zone <domain>; }` (or `--zone` offline; Looking Glass degrades cleanly to bare AS numbers when absent), `ze doctor` clock-skew queries only the configured NTP servers, web-only mode builds no external lookup clients, and the appliance build is guarded by a test confirming no built-in heartbeat server is configured. Well-known public servers (40 public DNS servers on `system name-server`, `service dns-resolver forward server`, and `container instance name-server`; `pool.ntp.org`; three IRRd whois servers; `https://www.peeringdb.com`; five RIR delegation URLs; `asn.cymru.com`; `https://flowtriq.com/api/v1`; and `docker.io`) are offered only as commented tab-completion suggestions in the CLI and web editor, where a single commented suggestion is shown with its comment on the first Tab before being applied on the second Tab or Enter. Existing configurations that relied on built-in IRR, PeeringDB, RIR country, Flowtriq, container registry, or Cymru ASN defaults must explicitly configure those servers and their `source-address`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
