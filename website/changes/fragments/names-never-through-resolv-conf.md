---
spec: names-never-through-resolv-conf
topic: DNS
feature: dns-resolver
pages: docs/architecture/testing/interop.md, docs/features/dns-resolver.md, docs/guide/appliance.md, docs/guide/command-reference.md, docs/guide/configuration.md, docs/guide/containers.md, docs/guide/environment-variables.md, docs/guide/fleet-config.md, docs/guide/health-checks.md, docs/guide/ipsec.md, docs/guide/l2tp.md, docs/guide/logging.md, docs/guide/operations.md, docs/guide/production-diagnostics.md, docs/guide/radius.md, docs/guide/self-update.md, docs/guide/tacacs.md, website/use-cases/appliance-lifecycle/index.md, website/use-cases/fleet-management/index.md
compare: none: website/compare/bgp.md and website/compare/nos.md remain accurate against their snapshot and make no claim about resolv.conf
checked: website/compare/nos.md, website/developers/index.md, website/faq/faq.md, website/guides/index.md, website/labs/ipsec-interop/index.html, website/quality/browser-editor.md
---

## Before

Most hostname lookups across Ze bypassed Ze's own DNS client and fell back to Go's default resolver, which reads `/etc/resolv.conf` on the host. Connections for RADIUS, CoA allow-lists, TACACS+, IPsec peers, certificate URLs and OCSP responders, NTP, ping and traceroute probes, HTTP and TFTP downloads, `ze doctor` reachability probes, remote syslog hosts, `ze cli --host`, `ze init --managed` initial hub fetches, `ze update serve --listen`, and `show capture interface` packet filters all queried the host's DNS servers rather than `system name-server` or learned router DNS leases. Containers without explicit `name-server` entries inherited nameservers from the host's `/etc/resolv.conf`, `ze request support archive` copied `/etc/resolv.conf` from the host, and changing a remote syslog host in a live commit succeeded silently even though running loggers kept sending to the boot-time target until a restart.

## After

Every name lookup in Ze now routes strictly through Ze's own DNS client and never reads `/etc/resolv.conf` at runtime. IP literals, `localhost`, and `/etc/hosts` resolve directly without network traffic; every other hostname queries the router's selected DNS servers (configured `system name-server` entries with a usable `source-address`, or dynamically learned DHCPv4, DHCPv6, PPPoE IPCP, and RA RDNSS servers) and fails closed when no server is available, raising `doctor-dns-no-server` in the daemon with the exact fix lines.

Offline CLI commands (`ze cli --host`, `ze resolve`, `ze config edit`, offline `ze doctor`, `ze start --web-only`, and appliance commands) read `system { name-server ...; }` from standard local `ze.conf` (located via `--config-file` / `ze.config.file`, `--config-dir` / `ze.config.dir`, or defaults) under `CLI > env > config` precedence (`--system-name-server` > `ze.system.name-server` / `ZE_SYSTEM_NAME_SERVER` > `ze.conf`, while offline `ze resolve` continues to accept `--server` / `--dns-server`). Operators who want to populate a local `ze.conf` from the host's `/etc/resolv.conf` can run the explicit one-shot `ze config import-host-dns [--dry-run]` command.

Managed devices provisioned with a hub written as a hostname now accept `--system-name-server` during `ze init --managed` and appliance assembly/build, storing a first-start DNS server used only to fetch the initial configuration. If a managed device later receives a configuration that names its hub without a usable DNS server, `show doctor` reports `doctor-dns-no-server` with the 5-line fleet-frozen recovery sequence (`request fleet disable`, set `system name-server`, `commit`, `request fleet enable`, and adopt on the hub).

Containers without explicit `container instance <name> name-server` entries now inherit the router's selected DNS servers instead of the host's `/etc/resolv.conf`, and `ze request support archive` records Ze's active DNS servers and their origins (matching `show system dns`) without reading `/etc/resolv.conf`.

Remote syslog hosts under `system { log { syslog { host <address> { ... } } buffer { max-entries; max-memory; } } }` accept hostnames resolved through Ze's DNS client, buffer early-boot and outage entries in the bounded memory buffer (`show log recent | limit state pending | limit host <addr>`), flush per host once reachable, rotate oldest non-fault entries under memory pressure, and surface `doctor-log-syslog-pending` while awaiting resolution or delivery. Committing a change to `system log syslog` on a running router now emits `doctor-log-syslog-restart` in `show doctor`, the daemon log, and SSH and web commit answers with `run request restart`.

`ze update serve --listen` (`update serve start listen`) and `show capture interface` packet-capture filters now enforce address-only inputs and refuse hostnames before binding or compiling BPF (listeners still accept IP addresses, `:port`, and `localhost`; capture filters still accept IP addresses, CIDRs, port names such as `bgp`, and hardware addresses).

Upgrade note: routers that previously relied on the host's `/etc/resolv.conf` to resolve hostnames in configuration (RADIUS, TACACS+, IPsec, NTP, syslog, downloads, or a managed hub) must configure `system name-server <ip> { source-address <ip | auto>; }` or rely on a learned DHCP/PPPoE/RA DNS lease. Operators running offline CLI commands against hostnames on a workstation should run `ze config import-host-dns`, configure `system name-server` in local `ze.conf`, or pass `--system-name-server` / `ze.system.name-server`.

## Corrects

none

## Exposure

Routers that configured external services by hostname (including RADIUS, TACACS+, IPsec peers, certificate/OCSP URLs, NTP, syslog, or a managed fleet hub) previously resolved those names through the host's `/etc/resolv.conf` even when `system name-server` was configured, allowing an unconfigured host DNS server to steer those connections. In addition, `ze request support archive` copied the host's `/etc/resolv.conf` into the bundle. Routers that configured IP addresses only and hosts whose `/etc/resolv.conf` matched the intended resolvers were not exposed.

## Upstream

none

## Asked by

none
