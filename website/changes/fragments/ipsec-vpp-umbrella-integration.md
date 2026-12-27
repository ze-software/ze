---
spec: ipsec-vpp-umbrella-integration
topic: IPsec
feature: ikev2-engine
pages: docs/guide/ipsec.md, docs/architecture/testing/interop.md
compare: none: VPP IPsec is post-release and absent from website/compare/nos.md and website/compare/bgp.md
checked: website/labs/vpp-dataplane/index.html
found-by: interop
---
## Before
On the post-release VPP IPsec dataplane, outbound tunnel ESP packets from `esp4-encrypt` or `esp6-encrypt` re-entered the WAN outbound SPD. VPP then dropped them with `IPSec policy (no match)`. Also, VPP v26.06 left the outer IPv4 header checksum invalid on inner DF=1 packets under `df-bit copy`. Receiving Linux peers dropped every encrypted packet with `Ip: InHdrErrors`.

## After
Ze's VPP IPsec backend installs one outbound-only, endpoint-pinned `tunnel-encap-bypass` SPD entry per outbound tunnel PROTECT pair. `show vpn ipsec dataplane policy` reports that role, and inbound ESP and AH filtering stays unchanged. Patched VPP v26.06 updates the outer IPv4 header checksum when it copies the DF bit. An opt-in live-VPP integration test proves IKEv2 negotiation, bidirectional encrypted traffic against Linux XFRM, CLI readback, and teardown.

## Corrects
none

## Exposure
none

## Upstream
FD.io VPP v26.06 (`tunnel_encap_fixup_4o4_w_chksum` in `src/vnet/tunnel/tunnel_dp.h`) passed `outer->tos` instead of `outer->flags_and_fragment_offset` to `ip_csum_update` on DF copy. That corrupted the outer IPv4 checksum on DF=1 traffic. Ze fixes it in Apache-2.0 patch `0110`.

## Asked by
none
