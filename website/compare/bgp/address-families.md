# Address families

## Address Families

These rows cover the exchange of routing information. A reflector can relay
routes without providing the corresponding VPN service or installing labels.

Ze is marked Partial for VPN, EVPN and VPLS because no service follows from the
routes. Other products keep Yes when they exchange the routes.

<!-- comparison:address-families -->

<!-- source: internal/core/family/registry.go -- newEmptyState, RegisterFamily -->
<!-- source: internal/component/bgp/plugins/nlri/labeled/register.go -- init -->
<!-- source: internal/component/bgp/plugins/nlri/vpn/register.go -- init -->
<!-- source: internal/component/bgp/plugins/nlri/evpn/register.go -- init -->
<!-- source: internal/component/bgp/plugins/nlri/vpls/register.go -- init -->
<!-- source: internal/component/bgp/plugins/nlri/flowspec/register.go -- init -->

[BIRD 2][bird2] and [BIRD 3][bird3] call SAFI 4 `ipv4 mpls` and `ipv6 mpls`.
RustyBGP has a [VPNv6 round trip](https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/daemon/src/event/mod.rs#L10789-L10820) and lists
[IPv4 and IPv6 FlowSpec scenarios](https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/tests/e2e/README.md#L113).
It relays EVPN types 1–5 without MAC-VRF import or export.
[rustbgpd][tour] reflects labeled and VPN routes, filters VPN and EVPN reflection
by RTC membership, and receives and exports BGP-LS. Its [VPN FlowSpec controller][rust-limits]
can originate rules. It discards received VPN rules. [GoBGP][go-policy] can match
RTC membership routes in policy. With RTC enabled, its [export path](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/pkg/server/server.go#L620-L639)
also filters VPN routes by the route targets a peer has requested.

**BGP-LS, MVPN and RTC:** Ze reads BGP-LS from a peer, and `bgp ls-export`
announces the topology Ze's own IS-IS, OSPF and Egress Peer Engineering hold. No
text command or configuration announces a hand-written BGP-LS route. For MVPN, Ze encodes and
decodes the routes and does no multicast VPN work: no PMSI tunnel, no
auto-discovery and no PIM or mLDP. For RTC, Ze encodes and decodes the membership
routes, and it does not use them to limit which VPN routes a peer receives.
<!-- source: internal/component/bgp/plugins/nlri/ls/register_attr.go -- registerLsAttrTLV calls, one per TLV -->
<!-- source: internal/component/bgp/plugins/ls_export/yang/ze-bgp-ls-export-conf.yang -- container ls-export -->
<!-- source: internal/component/bgp/plugins/nlri/mvpn/encode.go -- EncodeNLRIHex, parseMVPNFields -->
<!-- source: internal/component/bgp/plugins/nlri/rtc/encode.go -- EncodeNLRIHex -->
<!-- source: standards/rfc/short/rfc4684.md -- RFC4684-3.2-1, RFC4684-3.2-2, RFC4684-3.2-3, RFC4684-6-1 -->
<!-- source: standards/rfc/short/rfc6514.md -- Enrolment reason -->

**SR Policy and MUP:** Ze exchanges these routes with its peers. It programs no forwarding from them.
<!-- source: internal/component/bgp/plugins/nlri/srpolicy/register.go -- init -->
<!-- source: internal/component/bgp/plugins/nlri/mup/register.go -- init -->
