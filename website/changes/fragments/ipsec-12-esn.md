---
spec: ipsec-12-esn
topic: IPsec
feature: ikev2-engine
pages: docs/guide/ipsec.md, docs/guide/command-reference.md, docs/architecture/testing/interop.md
compare: none: no comparison page lists ESN
checked: website/compare/nos/security.md, website/labs/ipsec-interop/index.html, website/use-cases/site-to-site-vpn/index.md
---

## Before

Ze negotiated only 32-bit ESP sequence numbers (RFC 7296 Transform Type 5 value
0) on Child SAs. Operators had no way to enable 64-bit Extended Sequence Numbers
(ESN) for high-throughput tunnels. Peers that required ESN failed to establish a
Child SA with Ze. Neither `show vpn ipsec` nor `show vpn ipsec dataplane sa`
reported ESN state on an installed Child SA.

## After

Operators can set `esn disabled`, `esn optional`, or `esn required` (default
`disabled`) per proposal under `vpn ipsec esp-group <name> proposal <n>`. Ze
also accepts the leaf under `vpn ipsec ike-group <name> proposal <n>` for
configuration symmetry, where it stays inert on the wire (RFC 7296 Section
3.3.2).

Ze offers `[0]` for `disabled`, `[1]` for `required`, and `[0, 1]` for
`optional`. When both peers permit both values, Ze selects 64-bit ESN. Ze
refuses malformed or unoffered ESN answers before Child SA installation across
initial IKE_AUTH, EAP, new Child SA, and Child SA rekey exchanges. Changing a
proposal's `esn` mode reconciles every affected peer.

Both Linux XFRM (including outbound zero-replay-window ESN states on Linux
6.10+) and VPP (`USE_ESN`) install and read back the negotiated ESN state.
`show vpn ipsec` reports negotiated ESN under `child-sa.esn`. `show vpn ipsec
dataplane sa` reports installed dataplane ESN in its `esn` column and JSON key.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
