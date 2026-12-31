# DNS Resolver

## Meta

| Field | Value |
|-------|-------|
| Name | DNS Resolver |
| Page | docs/features/dns-resolver.md |
| Kind | protocol |
| Subsystem | services |
| Scope | complete |
| Level | experimental |
| Components | internal/component/resolve/dns |
| Real-path tests | test/plugin/dns-cache-show.ci, test/plugin/dns-lookup-show.ci, test/plugin/clear-dns-cache.ci, test/plugin/dns-stub-lookup.ci, test/plugin/dns-stub-answer-change.ci |
| RFCs | rfc1035 |
| Docs | docs/features/dns-resolver.md |
| Doc review | 2026-12-31: the 40 known servers, the import command, the name-server precedence and the network instance of a server entry in the guide match `knownDNSServerValues`, `cmdImportHostDNS` and `Resolver.queryServer`. |
| Defect review | 2026-10-07: audit found no open immediate spec and no journal row against the resolver |
| Stub evidence | test/plugin/dns-stub-lookup.ci, test/plugin/dns-stub-answer-change.ci |
| Extra criteria | supported: resolution against a real recursive server = test/plugin/dns-recursive-lookup.ci |

## Description

Built-in cached DNS resolver for all components. Every Ze name lookup routes strictly through Ze's own DNS client (never `/etc/resolv.conf` at runtime) via `internal/core/network`, answering literals and `/etc/hosts` first and asking the router's servers in order for all other names, passing a query to the next server when one gives no answer or returns a response code other than NOERROR or NXDOMAIN. No built-in DNS server is contacted by default: with no `system dns-source` written, those servers are the configured `system name-server` entries (each with an explicit `source-address`) when present, else the servers learned from DHCPv4, DHCPv6, and PPPoE leases and router advertisement RDNSS; `system dns-source` sets the classes, their mode, and the interfaces `received` reads, and `show system dns` prints the learned records and the selection. Offline CLI commands read `system name-server` from standard local `ze.conf` (located via `--config-file` / `ze.config.file`, `--config-dir` / `ze.config.dir`, or defaults) under `CLI > env > config` precedence (`--system-name-server` > `ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER` > `ze.conf`), and `ze config import-host-dns [--dry-run]` provides explicit one-shot bootstrap from host `/etc/resolv.conf`. Tab completion on `system name-server`, `service dns-resolver forward server`, and `container instance name-server` offers 40 known public DNS servers (Google, Cloudflare, Quad9, Cisco OpenDNS, AdGuard, DNS4EU) with comments describing who runs each and whether it filters, without refusing unlisted addresses. It follows every lease change and reload, fails closed with `no DNS server is configured or learned` (and raises `doctor-dns-no-server` in the daemon) when no source supplies a usable server. Cache management: `show dns cache list/record`, `clear dns cache all/record/stats` (flush/selective delete/stats reset). <!-- source: internal/component/config/system/register_known_servers.go -- knownDNSServerValues --> <!-- source: internal/component/resolve/dns/resolver.go -- Resolver.query --> <!-- source: internal/core/network/source/lookup.go -- LookupHost, RegisterDNSClient --> <!-- source: internal/component/config/cli/import_host_dns.go -- cmdImportHostDNS -->
