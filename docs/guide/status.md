# Project Status

Ze is in **early active development**. It is not yet released and should not be used in production. APIs, configuration syntax, and plugin interfaces may change without notice.

That said, brave souls who understand the risks may find Ze already useful for specific use cases, particularly if they are coming from ExaBGP and want a more capable architecture.

## What Works Today

### BGP Protocol

Ze establishes BGP sessions, exchanges routes, and handles the full FSM lifecycle. The wire layer supports encoding and decoding across all listed address families.

| Area | Status |
|------|--------|
| Session establishment (FSM) | Working -- tested with real peers and built-in test peers |
| OPEN capability negotiation | Working -- ASN4, ADD-PATH, Extended Messages, Extended Next-Hop, GR, Route Refresh, Role, Hostname, Software Version |
| UPDATE encode/decode | Working -- every address family decodes, and all but BGP-LS encode |
| NOTIFICATION handling | Working -- all standard codes including RFC 9003 shutdown communication |
| Keepalive / hold timer | Working |
| TCP MD5 authentication | Working on Linux and FreeBSD. Not available on macOS (kernel limitation). |
<!-- source: internal/component/bgp/reactor/ -- reactor event loop, FSM, wire layer -->

### Address Families

Every listed family decodes, and all but BGP-LS encode. The
[address family table](../features/bgp-protocol.md#address-families) says, for
each one, whether Ze encodes it, decodes it and accepts it in route
configuration.
<!-- source: internal/component/bgp/plugins/nlri/ -- NLRI plugin registrations with Families -->

### Plugins

`show plugin list` reports the registered plugins and schemas covering protocol features, all address families, BFD, BMP, route filters, L2TP/PPP helpers, OSPF config wiring, firewall, traffic control, VPP, NTP, sysctl, FIB backends, route redistribution, and TACACS+/RADIUS admin AAA. The plugin lifecycle uses a 5-stage handshake, newline-framed YANG RPC IPC, and DirectBridge for internal hot paths. Plugins can be written in any language.
<!-- source: internal/component/plugin/all/all.go -- generated plugin imports -->

| Plugin | Status |
|--------|--------|
| bgp-rib (route storage) | Working -- mandatory received/sent route storage, best-path selection and eligible in-memory sent-history replay on peer reconnect; no durable daemon or plugin restart storage |
| bgp-rs (route server) | Working -- forwards each received UPDATE with zero-copy optimization; a client without ADD-PATH whose prefix several sources contest is sent the route `bgp-rib` elects |
| bgp-gr (graceful restart) | Working -- stale route retention, restart marker, timer expiry |
| bgp-rpki (RPKI validation) | Working -- RTR client, origin validation, fail-open safety |
| bgp-adj-rib-in | Working -- keeps received routes for convergent replay and pre-policy `update-filtered` retention for `rs-client true` peers <!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- runAdjRIBInPlugin --> |
| bgp-route-refresh | Working -- RFC 2918 and RFC 7313 enhanced route refresh |
| role (RFC 9234) | Working -- OTC filtering, role mismatch detection |
| bgp-hostname, bgp-softver | Working -- capability advertisement |
| bgp-llnh | Working -- link-local next-hop handling |
| bgp-watchdog | Working -- deferred route announcement |
| All NLRI plugins (9) | Working -- decode and encode for their families |
| ospf | Experimental -- OSPFv2 and OSPFv3 with areas, NSSA, virtual links, graceful restart and Segment Routing. See the [OSPF guide](ospf.md); the RFC status ledger lists the open requirements |
| dnsresolver (LAN DNS resolver) | Partial -- caching forwarder for LAN clients with `allow-from` and `deny-from`, failover, answer and negative caches and work limits; upstreams from its `forward dns-source` list (configured servers, then learned resolvers); no recursion from the root, no DNSSEC validation, no interop scenario yet |
| system-dns-cmd (`show system dns`) | Working -- answers the learned resolver records and every `dns-source` consumer's selection from the daemon; functional test `test/plugin/show-system-dns.ci` |
| container (`ze_container`) | Working (Linux) -- OCI container runtime, image store, networking, operator surface, periodic report-only `health-check` probes (spanning doctor check `811`, twelve Prometheus metrics including `ze_container_instance_healthy` and `ze_container_instance_health_checks_total`), and interactive/piped/bounded container shells (`request container shell name`, `show container session list`, `delete container session id`, `container shell` limits, doctor checks `809`–`810`, 16 `container-shell-*.ci` tests and 6 libcontainer root integration tests) |
<!-- source: internal/plugins/container/register.go -- registerContainer -->
<!-- source: internal/plugins/container/shell.go -- shellCommandDecl, sessionListCommandDecl, deleteSessionCommandDecl -->
<!-- source: internal/plugins/ospf/register.go -- OSPF registry entry and lifecycle -->
<!-- source: internal/plugins/dnsresolver/register.go -- dnsresolver registry entry -->
<!-- source: internal/plugins/system-dns-cmd/cmd/show_dns.go -- registerShowSystemDNS -->
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- OSPF config schema -->
<!-- source: internal/component/bgp/plugins/ -- all plugin register.go files -->

### Infrastructure

Route policy is Experimental. Source import chains and the central `rib`
chain apply in the daemon's Loc-RIB. The system RIB has internal and external
readers with shared forwarding behavior and a runtime `rib-routing-view`
doctor check. Paired daemon, kernel, restart and peer evidence must be complete
before a Supported declaration. See [Route Policy](route-policy.md) and its
feature declaration in `features/route-policy.md` for scope and evidence.
<!-- source: internal/core/rib/locrib/policy.go -- admit -->
<!-- source: internal/component/sysrib/route_view_client.go -- openRouteViewMonitoredClient -->
<!-- source: internal/component/sysrib/doctor_route_view.go -- findings -->
<!-- source: features/route-policy.md -- Meta -->

| Area | Status |
|------|--------|
| YANG configuration + validation | Working -- unknown keys rejected with suggestions |
| Interactive config editor | Working -- tab completion, rollback, live validation |
| Config reload (SIGHUP) | Working -- add/remove/update peers without restart |
| SSH-based CLI | Working -- interactive and single-command modes |
| Hierarchical logging | Working -- per-subsystem levels, runtime changes |
| ExaBGP config migration | Working -- auto-detect and convert |
| ExaBGP plugin bridge | Partial -- compatibility bridge exists, but not all ExaBGP behavior is equivalent |
| Chaos testing (`le chaos run`) | Working -- deterministic replay, property validation |
| MRT recording (RFC 6396) | Working -- the `mrt` plugin writes three independent streams: BGP4MP updates, BGP4MP all messages, and periodic TABLE_DUMP_V2 RIB snapshots, plus an on-demand `request mrt dump-rib`. Reading and analysis work via `./le mrt` |
<!-- source: internal/plugins/mrt/component.go -- Component; internal/plugins/mrt/register.go -- request mrt dump-rib -->
| Plugin setup results | `show plugin list` reports each recorded setup outcome and reason. The daemon refuses to start on a recorded hard failure. `memlock` supplies a result. Plugins that have registered without recording a result appear as `unknown`. |
| Local certificate authority | Ze issues certificates for external plugin transport and unnamed managed listeners from the CA selected at startup. `pki local-ca` selects a private directory or an inline PEM pair. The default source is the owned store, with a process-lifetime root for genuinely storeless stdin. `show pki local-ca pem` exports the active public certificate. `ze doctor` checks the selected source and the daemon reports its active issuer. |
| Fleet device registry, reporting, metric history, and alarms | Working -- the hub persists per-device session, fetch, acknowledgement, hardware inventory, and component health history under `meta/fleet/device/<name>/record`, bounded dual-resolution metric history shards under `meta/fleet/history/`, and bounded hub/device alarm shards under `meta/fleet/alarm/`, serves `show fleet devices` (with `\| limit label <key>=<value>`), `show fleet device \| limit name <name>`, `show fleet device inventory` and `show fleet device health` (with optional `\| limit name <name>`), `show fleet health`, `show fleet sample latest`, `show fleet sample series`, `show fleet sample storage`, `show fleet alarm` (with `\| first <N>`), and `show fleet alarm history \| limit name <name>` (with `\| first <N>`) with caller-scoped local visibility on every command surface, reloads managed clients, certificates, history, and alarm settings live, scales past 2,000 concurrent sessions, and reports certificate/session/report/history/alarm failures in `ze doctor` on both hub and device |
| ICMP probe socket check | Working -- `ze doctor` tries the raw ICMP socket and then the unprivileged datagram one, and reports `doctor-icmp-probe` when neither opens or `doctor-icmp-probe-unprivileged` when ping runs on the datagram socket and traceroute cannot |
| MTU local-state check | Working -- `ze doctor` reads the two kernel sources `show mtu` reports beside the wire, the fragmentation counters of `/proc/net/snmp` and `net.ipv4.tcp_mtu_probing`, and reports `doctor-mtu-local-state` for each one it cannot read, naming the source and the finding the run then reports as unreadable |
| VPP host readiness checks | Working (Linux, `ze_vpp`) -- `ze doctor` checks VPP worker/NIC NUMA alignment and active `kernel.numa_balancing` (`doctor-vpp-numa-alignment`), unisolated worker SMT siblings (`doctor-vpp-smt-siblings`), per-node hugepage reservations (`doctor-vpp-hugepages`), and kernel-bound DPDK queue readability (`doctor-vpp-dpdk-queues-unreadable`, silent on `vfio-pci`); over-maximum queue counts fail validate/commit under `config-host-backend` and skip with `Warn` (`doctor-vpp-dpdk-queues-skipped`) at VPP startup |
| Store diagnostics | `ze doctor` opens the tree read-only and names corrupt keys, unsafe permissions or an unavailable store. It never creates one. It also walks config history: a history entry whose object is missing, a malformed entry, an object whose bytes do not hash to its name, and a pointer naming a missing entry are errors, and an unreferenced object is a warning, the same findings `ze data check` prints. `ze data` reads every key namespace recursively; offline mutations require exclusive ownership. `check` and `repair --output` accept a database directory or blob artifact |
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- YANG config; internal/component/config/cli/ -- config CLI; internal/component/cli/ -- interactive CLI; internal/core/slogutil/ -- hierarchical logging; internal/exabgp/ -- ExaBGP migration -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig; internal/component/pki/local_ca_source.go -- LocalCAInspection.Activate; internal/component/pki/show.go -- handleShowPKILocalCAPEM; internal/component/pki/doctor.go -- checkCARoot; internal/component/pki/local_ca_observation.go -- checkRuntimeCARoot; internal/core/probe/doctor.go -- checkICMPProbeSocket; internal/component/mtu/cmd/doctor.go -- checkMTULocalState; internal/component/vpp/register_doctor_codes.go -- doctorDiagnosticCodes; internal/component/vpp/doctor_numa_linux.go -- checkVPPNUMAAlignment; internal/component/vpp/doctor_smt_linux.go -- checkVPPSMTSiblings; internal/component/vpp/doctor_queue_linux.go -- checkVPPDPDKQueues; internal/component/managed/cmd_devices.go -- handleFleetDevices, handleFleetDevice; internal/component/managed/cmd_reports.go -- handleFleetDeviceInventory, handleFleetDeviceHealth, handleFleetHealth; internal/component/managed/cmd_history.go -- handleFleetSampleLatest, handleFleetSampleSeries, handleFleetSampleStorage; internal/component/managed/cmd_alarms.go -- handleFleetAlarm, handleFleetAlarmHistory -->

### Test Suite

Unit, functional, fuzz, browser and interoperability tests cover the tree, and
the website's test health page carries their current counts.

Unit tests run with the race detector enabled (`-race`). Functional, browser, and compatibility suites do not currently use the race detector.
<!-- source: internal/le/test/unit/actions.go -- Actions -->
<!-- source: internal/le/test/functional/actions.go -- Actions -->
<!-- source: internal/le/test/fuzz/actions.go -- Actions -->
<!-- source: internal/le/go/lint/actions.go -- Actions -->

## What Does NOT Work Yet

### Not implemented

| Feature | Notes |
|---------|-------|
| BGP confederations | Ze reads the confederation segments of an AS path. It cannot be a member of a confederation. |
| External plugin filesystem discovery | External plugins must be configured. Built-in plugins auto-load by config roots, families, event types, and send types. |
| Multi-instance | Single daemon per config file. |

### Known rough edges

| Area | Issue |
|------|-------|
| ExaBGP compatibility | The bridge does not reproduce every ExaBGP behavior. `./le test functional exabgp` runs every compatibility case and names the ones that fail |
| macOS MD5 | TCP MD5 auth returns "not supported" on Darwin (kernel limitation, not a bug) |
| Error messages | Some parse errors could be more specific about what went wrong |
| Packaging | Versioned install layout (`<prefix>/bin/ze` launcher + `<prefix>/lib/ze/<release>/ze`), package-managed update backend, and `./le build release` (tarballs, `.deb`, signed `.rpm`, Homebrew formula, signed update statements, and news-fragment changelog) are implemented so operators can build packages themselves ([releasing runbook](../contributing/releasing.md)); unsigned nightly archives and `.deb` packages are published at [nightly.ze-software.net](https://nightly.ze-software.net/ze/), signed packages come with the first release, and APT/DNF repository hosting remains post-first-release. |
<!-- source: internal/component/bgp/ -- FSM, wire layer, reactor implementation -->

### API stability

Nothing is stable yet. Expect changes in:

- Configuration syntax (YANG schemas evolving)
- JSON event format (field names and structure may change)
- Plugin IPC protocol (RPC names and payloads)
- CLI command names and output format
- Go package APIs (not intended for library use yet)

## Ze vs ExaBGP: When to Choose Which

### Choose Ze if you want

- **Plugin architecture** -- plugins in Go, Python, or any language, with typed IPC instead of stdin/stdout line parsing
- **RPKI validation** -- built-in RTR client with fail-open safety
- **YANG configuration** -- schema-validated config with tab completion and an interactive editor
- **Route server** -- zero-copy forwarding with ADD-PATH support
- **Graceful restart** -- proper RFC 4724 implementation with restart markers
- **Chaos testing** -- deterministic fault injection for validating your setup
- **Modern Go codebase** -- if you want to contribute or extend

### Choose ExaBGP if you need

- **Production stability** -- 15+ years of production use in networks worldwide
- **Community knowledge** -- large user base, extensive troubleshooting resources
- **Packaging** -- available via pip, Docker, and OS package managers
- **Complete wire encoding** -- handles more edge cases in attribute encoding
- **Proven integrations** -- well-documented integration patterns with monitoring and SDN systems

### Choose another routing suite if you need

- **Production-hardened OSPF/IS-IS** -- Ze ships experimental OSPFv2/OSPFv3 and IS-IS engines (SPF, LSDB, areas, redistribution), but they are pre-release and not yet proven across vendors in production.
- **Production-proven router functionality** -- Ze has FIB, static, connected, kernel, MPLS, LDP, RSVP-TE, firewall, interface, OSPF, IS-IS, and VPP code in tree, but it remains pre-release

## For the Brave

If you decide to use Ze today:

1. **Pin to a commit** -- there are no releases or version tags yet
2. **Run the test suite** -- `./le verify current` before deploying any build
3. **Start with monitoring** -- use Ze to observe BGP sessions before relying on it for route injection
4. **Keep ExaBGP as fallback** -- Ze can migrate ExaBGP configs, so you can switch back easily
5. **Report issues** -- [github.com/ze-software/ze/issues](https://github.com/ze-software/ze/issues)
6. **Join early** -- feedback from real-world usage shapes the project more than any test suite
