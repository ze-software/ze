# Single VRF-aware process per Ze routing plugin (Option B2)

Thomas Mangin, 2026-12-25, reversing the 2026-12-21 per-VRF plugin-copy choice
for routing protocols after the codebase stress test of Option A
(`spec-vrf-4e-1-plugin-by-instance.md`) against Option B2:

> ok take over VRF development with Option B2 there is some specs do what you need to them

## What Option B2 states

1. **One running process per Ze built-in plugin across all VRFs.** Every Ze
   routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`,
   `bgp-role`, `bgp-rs`, `bgp-rr`, `bgp-filter-*`, `bgp-hostname`,
   `bgp-softver`, `bgp-llnh`, `bgp-route-refresh`, `ospf`, and `isis`) runs as
   one VRF-aware process serving all configured network instances — matching
   `iface`, `locrib`, `sysrib`, `fib-kernel`, `fib-vpp`, `firewall`, `static`,
   `bfd`, `sysctl`, `policyroute`, and `redistribute`.
2. **Single multi-VRF BGP reactor and shared heavy caches.** Inside the `bgp`
   plugin, one `Reactor` manages peers and listeners keyed by `(network-instance,
   address)` with per-instance configuration (`router-id`, `local-as`, timers,
   dynamic groups), one netlink watch, and shared pools. Inside `bgp-rib`, one
   process holds `default` (including VPNv4/VPNv6/EVPN) alongside per-VRF tables
   for direct in-memory RFC 4364 L3VPN and EVPN Route-Target import/export.
   `bgp-rpki` shares one VRP/ASPA cache and RTR session group across VRFs, and
   `bgp-filter-irr` shares one compiled dataset cache and `statestore` interest
   key across VRFs.
3. **VRF-aware wire contract.** BGP plugin RPCs, `DirectBridge` slots,
   `StructuredEvent`, `DeliveryGraph`, `Dissemination`, `CapabilityInjector`,
   `FilterInsertions`, `Claims`, and `report` carry an optional
   `network-instance` field (`omitempty`, absent meaning `default`, preserving
   byte-identical default-instance messages and zero added allocations on
   `DirectBridge`).
4. **Unmodified external plugins and ExaBGP scripts.** Operators run a
   VRF-unaware external plugin or ExaBGP script in a specific VRF by naming an
   explicit bus endpoint with `network-instance <vrf>`
   (`bus { endpoint <name> { network-instance red; external { run ...; } } }`),
   keeping plugin-host process management single-name with no `(instance, name)`
   composite process keys and no `declares-only` default copies.

## Why Option A was abandoned

- **PE scaling wall:** 13 BGP plugins auto-load on any `bgp` block, causing
  650–2,600 processes, 3,250–13,000 idle goroutines, 50–200 concurrent
  `attrpool` compactors, 100–400 netlink watches serialized behind
  `refreshPeerLinkScopesMu`, 650–2,600 serial commit participants, and
  2.5–15 GiB of duplicated `bgp-rpki` VRP tables at 50–200 VRFs.
- **L3VPN (RFC 4364) and EVPN conflict:** Isolating `default`'s `bgp-rib` from
  each VRF's `bgp-rib` breaks RFC 4364 Section 4.3.6 BGP-attribute preservation
  across VPNv4 ↔ CE BGP, leaves non-BGP VRFs with no `bgp-rib` copy, and
  conflicts with EVPN's underlay-session multi-EVI/IP-VRF architecture.
- **Unnecessary plugin-host rewrite:** `4e-1` required ~600 files of
  `(instance, name)` plumbing across `ProcessManager`, startup, restart, tokens,
  and transactions while OSPF (`instanceManager`) and IS-IS naturally fit a
  single process.
