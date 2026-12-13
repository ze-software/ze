# GTSM: Generalized TTL Security Mechanism (RFC 5082)

Parent: [Architecture Documentation](README.md)

`internal/component/gtsm` installs the Linux kernel state required for RFC 5082 Generalized TTL Security Mechanism (GTSM) beyond what per-socket TTL options can enforce: per-peer host routes carrying `RTAX_HOPLIMIT` and the `ze_gtsm` nftables input table. The protocol requirements live in `standards/rfc/short/rfc5082.md`, and the shared firewall table ownership rules live in `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`.

## Why socket options alone are not enough

For main protocol packets, `internal/core/network/ttl_linux.go` configures `IP_TTL`/`IPV6_UNICAST_HOPS` and `IP_MINTTL`/`IPV6_MINHOPCOUNT` on peer and listen sockets. Three paths required by RFC 5082 Sections 3 and 6.1 sit outside those socket options:

1. **Related ICMP error transmit (IPv4 and IPv6):** Linux builds locally generated ICMP errors on its per-namespace ICMP socket, whose unicast TTL is unset. `ip_select_ttl` / `ip6_dst_hoplimit` therefore reads the route's `RTAX_HOPLIMIT` metric before falling back to the system default TTL.
2. **Related ICMP error receive (IPv4):** Linux `tcp_v4_err` compares `IP_MINTTL` against the TTL *quoted inside the ICMP payload* rather than the outer IPv4 header's TTL. Dropping a spoofed IPv4 ICMP error with a low outer TTL therefore requires an nftables input rule. (Linux `tcp_v6_err` compares the outer ICMPv6 hop limit against `IPV6_MINHOPCOUNT`, so IPv6 needs no ICMP nftables terms.)
3. **Pre-accept TCP SYN receive (IPv4 and IPv6):** Per-connection `IP_MINTTL`/`IPV6_MINHOPCOUNT` exists only after the TCP handshake produces an accepted socket, whereas a listener-wide floor would drop non-GTSM ("Unknown") peers, which RFC 5082 Section 3 forbids. Per-peer and per-range input rules at the nftables input hook drop below-floor TCP packets to the listen port before they consume a request socket or SYN-ACK.
<!-- source: internal/component/gtsm/gtsm.go -- package doc, Peer, Range -->
<!-- source: internal/component/gtsm/route_linux.go -- package doc -->

## Entry point and data-plane registration

The BGP reactor (`internal/component/bgp/reactor/gtsm.go`) calls `gtsm.SetPeers(peers, ranges)` synchronously on config apply and peer lifecycle changes, passing the complete active set on every call. `SetPeers` serializes on a package mutex, normalizes and sorts both slices (`sortedPeers`, `owedRanges(sortedRanges(ranges))`), and skips work when the normalized desired state equals the last published state and `routeMissing` is false.

`register.go` enrolls `"gtsm"` as a kernel-only data-plane feature via `registry.RegisterDataPlaneFeature`. Its predicate (`gtsmDataPlaneInUse`) inspects `bgp` peers and peer groups for any nonzero `connection ttl` leaf (`max`, `set`, or `min`), so configurations mixing GTSM with a VPP dataplane are refused consistently at validate, commit, and start.
<!-- source: internal/component/gtsm/gtsm.go -- SetPeers, sortedPeers, sortedRanges, owedRanges -->
<!-- source: internal/component/gtsm/register.go -- init, gtsmDataPlaneInUse, nonzeroTTLLeaf -->

## Firewall table `ze_gtsm` and rule ordering

`register_tables.go` reserves `ze_gtsm` under owner `"gtsm"` via `firewall.MustReserveTableNames`, preventing operator tables or other producers from merging into it (`docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, Rule 2b). `SetPeers` publishes the result of `FilterTables(wanted, wantedRanges)` through `firewall.RegisterTables("gtsm", tables)` and `firewall.ApplyAll()`. When no peer and no range owes terms, `FilterTables` returns `nil` so non-GTSM deployments never autoload the firewall backend and removing the last GTSM peer withdraws `ze_gtsm`.

`FilterTables` builds one `FamilyInet` table (`ze_gtsm`) with one base chain (`input`, `ChainFilter`, `HookInput`, priority `0`, `PolicyAccept`) containing three kinds of terms:

| Term producer | Scope | Matches and verdict | Purpose |
|---------------|-------|---------------------|---------|
| `listenPortTerm` | Every GTSM `Peer` and GTSM `Range` (`Port > 0`, `Floor > 0`) | `MatchProtocol("tcp")`, `MatchSourceAddress`, `MatchDestinationPort`, `MatchIPv4TTLBelow` or `MatchIPv6HopLimitBelow` -> `Drop` | Drops below-floor TCP segments (including SYNs) to the listen port before TCP accepts them |
| `claimTerm` | Any `Peer` or `Range` (including `Floor == 0`) strictly inside a wider GTSM `Range` on the same port | `MatchSourceAddress`, `MatchProtocol("tcp")`, `MatchDestinationPort` -> `Accept` | Stops a wider GTSM range's drop term from judging a narrower static peer or non-GTSM dynamic group (RFC 5082 Section 3: never drop Trusted or Unknown) |
| `peerTerms` ICMP terms | Every IPv4 GTSM `Peer` (`Floor > 0`) | `MatchICMPType` (types 3, 4, 5, 11, 12), `MatchICMPErrorQuotedDestination`, `MatchICMPErrorQuotedTCPPort` (both `QuotedPortSource` and `QuotedPortDestination`), `MatchIPv4TTLBelow` -> `Drop` | Drops spoofed IPv4 related ICMP errors whose outer TTL is below the session floor (10 terms per IPv4 peer; 11 total including `listenPortTerm`; 1 total per IPv6 peer) |

Ordering invariants:

- **Peers and narrowest ranges first:** Static peer terms (and any `claimTerm` for a static peer inside a wider GTSM range) come first, followed by ranges ordered by `narrowestFirst` (IPv4 before IPv6, longest prefix first), emitting each range's `listenPortTerm` ahead of its `claimTerm`. An `Accept` in `ze_gtsm` ends only this chain and does not bypass other tables' base chains at the input hook.
- **Protocol match first in `listenPortTerm`:** `MatchProtocol{Protocol: "tcp"}` is placed before `MatchSourceAddress` so the IKE engine's ESP-form fast-path analyzer sees `meta l4proto tcp` as the first expression and confirms the rule cannot drop ESP packets.
<!-- source: internal/component/gtsm/register_tables.go -- init -->
<!-- source: internal/component/gtsm/gtsm.go -- FilterTables, peerTerms, listenPortTerm, claimTerm, coveredByWiderGTSMRange, narrowestFirst, relatedICMPTypes, quotedPortSides -->

## Per-peer `RTAX_HOPLIMIT` host routes

On Linux (`route_linux.go`), `applyHopLimitRoutes` reconciles `/32` (IPv4) or `/128` (IPv6) host routes in `RT_TABLE_MAIN` tagged with `rtproto.GTSM`:

- **Install (`installHopLimitRoute`):** Calls `netlink.RouteGet` (`resolveNextHop`) to copy the kernel's current outgoing interface and gateway, sets `Scope` to `SCOPE_LINK` when there is no gateway and `SCOPE_UNIVERSE` otherwise, attaches `Hoplimit = int(p.HopLimit)`, and replaces the route via `netlink.RouteReplace`. Reachability is unchanged; only the outgoing hop limit changes.
- **Withdraw (`withdrawHopLimitRoute`):** Scans routes with `findHopLimitRoute` for `Protocol == rtproto.GTSM` and deletes the exact kernel route object so link-scoped IPv4 routes match cleanly and foreign host routes are never touched.
- **Partial-failure ordering:** `SetPeers` runs `applyRoutes` before `publishFilter`. If a peer's interface is not yet up, `applyHopLimitRoutes` still installs routes for every other peer, sets `routeMissing = true` so the next reconcile retries even with an unchanged peer set, and still publishes `ze_gtsm` so receive protection stays active.
- **Non-Linux (`route_other.go`):** Logs one warning per peer with nonzero `HopLimit` and returns `nil` (avoiding useless retries on development hosts); `hopLimitRouteInstalled` returns `false` and `peerRouteResolvable` returns `errNeedsLinux`.
<!-- source: internal/component/gtsm/route_linux.go -- applyHopLimitRoutes, installHopLimitRoute, withdrawHopLimitRoute, findHopLimitRoute, hostRoute, hopLimitRouteInstalled, peerRouteResolvable -->
<!-- source: internal/component/gtsm/route_other.go -- applyHopLimitRoutes, hopLimitRouteInstalled, peerRouteResolvable, errNeedsLinux -->

## Doctor checks and diagnostic codes

`register.go` and `register_doctor_codes.go` register the `gtsm-kernel-state` post-config doctor check (order `2220`, code `doctor-gtsm-kernel-state`). Because `ze doctor` runs offline before a daemon starts while `show doctor` runs inside the live daemon, `checkKernelState` answers two distinct questions based on `publishedPeers()`:

- **In-daemon (`published == true`):** Compares expected term names from `FilterTables(peers, ranges)` against `ze_gtsm` terms read back via `firewall.GetBackend().ListTables()`, and checks each peer's `rtproto.GTSM` host route via `hopLimitRouteInstalled`. Missing kernel state reports `doctor-gtsm-kernel-state` with the restart remedy from `privilege.RestartRemedy()` (a reload leaves an unchanged peer set untouched).
- **Offline (`published == false`):** Clones and prunes the candidate config tree, resolves the `bgp` section, and calls the BGP reactor's `ConfigPeersFunc` seam registered through `SetConfigPeers` (keeping `gtsm` decoupled from `internal/component/bgp/reactor`). For each peer with nonzero `HopLimit`, it checks `peerRouteResolvable` and warns when the kernel cannot resolve a route yet.
<!-- source: internal/component/gtsm/doctor.go -- CodeDoctorKernelState, SetConfigPeers, kernelStateDoctorCheck, checkKernelState, peersFromConfigTree, installedStateDiagnostics, resolvableRouteDiagnostics -->
<!-- source: internal/component/gtsm/register_doctor_codes.go -- doctorDiagnosticCodes, init -->
