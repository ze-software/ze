---
spec: ipsec-spd-final-discard-vpp-ospf
topic: IPsec
feature: ikev2-engine
found-by: rfc-check
pages: docs/guide/ipsec.md, docs/guide/vpp.md, docs/guide/ospf.md, docs/architecture/testing/interop.md
compare: none: no comparison table describes VPP IPsec catch-all or OSPFv3 RFC 4552 final discard policies
checked: website/compare/nos/security.md, website/compare/igp/ospf.md, website/use-cases/site-to-site-vpn/index.md
---

## Before

VPP's IPsec dataplane declared `CatchAllUnavailable: true` and failed
`CatchAllSupported` with `ErrNoNodeWideSPD`, so operators had to configure `set
vpn ipsec unmatched bypass` and VPP never received a `PolicyRoleCatchAll` entry
(`DISCARD` or `BYPASS`) at `PriorityUnmatched` (`math.MinInt32`) on its bound
WAN SPD. Under `unmatched discard` (or `unmatched` unset), VPP installations
had no explicit catch-all entry, and startup / commit validation failed against
the VPP capability check.

For OSPFv3 RFC 4552 manual-keyed IPsec (`ospf address-family ipv6 interfaces
interface <name> ipsec`), Ze installed only `PROTECT` policies for protocol 89
in the outbound, inbound, and forward directions, with no per-interface final
`DISCARD` catch-all beneath them. While interface installation failed or during
teardown ordering, no interface-scoped protocol 89 `DISCARD` barrier held the
slot below the `PROTECT` policies.

## After

VPP declares `CatchAllUnavailable: false` and `CatchAllSupported()` returns
`nil`. Ze installs `PolicyRoleCatchAll` entries (`IN` and `OUT`, skipping the
redundant forward direction because VPP enforces its single bound-WAN SPD in
`IN` and `OUT` only) at `PriorityUnmatched` (`math.MinInt32`) on the bound WAN
interface SPD under both `unmatched discard` (the default) and `unmatched
bypass`. On live VPP 26.06, `TestVPPRealCleartextCatchAllProbe` proves
`DISCARD` install, drop with `IPSec policy discard`, upsert to `BYPASS` with
forwarding (`IPSec policy bypass`), and removal via `RemovePolicyParams`.
Reconciliation and late WAN interface recovery also enforce the catch-all when
`vpn ipsec` config is present, removed, or re-bound.

OSPFv3 manual-keyed IPsec now introduces `PolicyRoleOSPFCatchAll`
(`ospf-catch-all` in `show vpn ipsec dataplane policy`) and installs three
per-interface, protocol 89, interface-scoped `DISCARD` policies (`out`, `in`, and
`fwd`) at `PriorityUnmatched` beneath the three `PolicyRoleOSPF` `PROTECT`
entries (`installLocked`). On removal (`uninstallLocked`), Ze deletes the
`PROTECT` policies first, then SAs, and removes the `ospf-catch-all` `DISCARD`
entries last. Startup leftover cleanup (`removeLeftovers`) purges stale
`ospf-catch-all` entries alongside stale `ospf` entries.

Both paths are recorded against `RFC4301-4.4.1-3` (with `standards/rfc/short/rfc4301.md`
now `YES`), closing the gap alongside XFRM `PolicyRoleCatchAll` and
`PolicyRoleInterfaceCatchAll`.

## Corrects

Fixes the partial-enforcement gap flagged during independent auditing of
`RFC4301-4.4.1-3`: VPP bound-WAN SPDs now accept and enforce explicit
`PolicyRoleCatchAll` `DISCARD`/`BYPASS` entries at `PriorityUnmatched`, and
OSPFv3 RFC 4552 manual-key SPDs now install per-interface protocol 89
`PolicyRoleOSPFCatchAll` `DISCARD` entries first beneath `PROTECT` and remove
them last.

## Exposure

Before this change, operators running OSPFv3 RFC 4552 manual keys had no
interface-scoped protocol 89 `DISCARD` catch-all beneath the `PROTECT`
policies during policy removal windows, and VPP deployments could not install an
explicit `PolicyRoleCatchAll` `DISCARD` entry on the bound WAN SPD (`unmatched
discard` was refused and `unmatched bypass` relied on implicit `no-match` behavior).

## Upstream

none

## Asked by

none
