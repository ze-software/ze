---
spec: rfc2545-readvertise-on-condition-flip
topic: BGP
feature: bgp-protocol
---

## Before

When a kernel interface address change or neighbor table update flipped whether
an IPv6 link-local next hop should be included on an established BGP session
(RFC 2545 Section 3, RFC 4659 Section 3.2.1.1, or a third-party router's
link-local next hop), Ze refreshed its internal forwarding snapshot for future
announcements only. Already-advertised routes kept their previous 32-octet
(global plus link-local) or 16-octet (global-only) next hop until a new UPDATE
arrived or the session reset. In addition, an Enhanced Route Refresh bracket
toward an ordinary peer could omit direct locally originated routes or close
with an EoRR after an overtaken replay, concurrent configuration reloads could
race with watch-driven link-scope snapshots, and a peer-wide flag for
configured static route attribution could contaminate concurrent writes.

## After

Ze now re-advertises affected IPv6-capable candidate address families in place
on the surviving BGP session whenever a kernel address-table or neighbor-table
change flips a peer's effective IPv6 link-local next-hop answer, including
IPv6 unicast/multicast/labeled routes, RFC 8950 IPv4-with-IPv6 routes,
VPN-IPv6, SR Policy, and BGP-LS/LS-VPN:

- Each peer runs a coalescing re-advertisement worker that executes the first
  effective change immediately and collapses bursts behind a 1 s per-peer
  cooldown into at most one trailing pass, ignoring unrelated neighbors and
  table reorders.
- Ordinary destinations run their per-family static/default pass and direct-row
  rebuild (preserving `next-hop self` intent while keeping `show bgp rib sent`
  display unchanged), wait for the selecting process to apply those sent
  events, and then complete a family refresh bracket (BoRR/EoRR when Enhanced
  Route Refresh is negotiated) covering every writer of the family, including
  direct routes and ADD-PATH paths.
- Explicit route-server and reflector destinations hold live forwards before
  capturing per-source receive cuts, drain source publication and receive-store
  application within a bounded 2 s budget, replay only the affected family in
  `(msg-id, sequence)` order (on both internal and separate-process stores),
  and flush before releasing the hold so concurrent live withdrawals stay last.
- Link-scope publications from watches, configuration reloads, and session
  establishment are strictly ordered per peer so an older table read never
  overwrites a newer one, and writes built against an older link-scope
  generation trigger one trailing correction pass.
- Both the selected refresh Configured phase and
  `clear bgp rib out-excluding-owner` retry overtaken replays inside the open
  BoRR/EoRR bracket instead of closing EoRR prematurely, with a single
  structured operator error and fix precedence if the command budget expires.
- Degraded condition-flip passes (missing receive store, barrier timeout, or
  failed refeed) surface under `ze show doctor` as runtime check
  `bgp-next-hop-readvertise` (`doctor-bgp-next-hop-readvertise`) with coded
  warning logs and clear automatically on recovery or session reset.
- `clear bgp rib out-excluding-owner` and the internal BGP RIB/Adj-RIB-In
  replay commands declare their operational failure modes and fixes in the
  command registry and CLI help/catalog.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
