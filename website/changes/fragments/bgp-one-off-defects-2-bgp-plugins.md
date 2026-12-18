---
spec: bgp-one-off-defects-2-bgp-plugins
topic: BGP
found-by: review
---

## Before

Several BGP plugin operations behaved inconsistently or dropped information on the wire and in operator output:

- `request peer teardown` silently truncated Shutdown Communications longer than 128 UTF-8 octets instead of refusing them like `request peer notify`, and `request peer disable` did not reject invalid or over-length text before closing the session.
- An export policy or egress community tag that added the `65535:666` (`BLACKHOLE`) community could advertise that route to a bilateral eBGP neighbor that had not agreed to BLACKHOLE propagation under RFC 7999 Section 3.1.
- `show rib bgp | best` rendered IPv4 and IPv6 MPLS-VPN routes using the plain CIDR decoder, producing malformed prefixes instead of `<RD> <prefix>`.
- SRv6 Prefix-SID extraction in the RIB read both L3 and L2 Service TLVs without scoping by address family, allowing a VPN route to fall through to an L2 Service TLV or an EVPN route to fall through to an L3 Service TLV.
- ADD-PATH source-DOWN recovery against a destination peer with no sent-route inventory in `bgp-rib` returned an empty withdrawal set with no warning or diagnostic event.
- `bgp-rr` logged normal route-reflection attempts with no established destination peers at `ERROR` level instead of `DEBUG`.
- `ze bgp decode` and plugin hex decoding for RTC, VPLS, MUP, and FlowSpec decoded only the first NLRI in a packed section and silently discarded trailing bytes; BGP-LS Node Flag Bits (TLV 1024) emitted legacy `"T"` instead of RFC 9552 `"A"` for the Attached Bit; and MVPN Leaf A-D (type 4) misread the first 8 octets of its Route Key as a Route Distinguisher.
- A malformed community `add` buffer whose length was not a whole multiple of the community width bypassed the size check in the community attribute handler.

## After

- `request peer teardown`, `request peer notify`, and `request peer disable` share one RFC 9003 Shutdown Communication validation contract: valid UTF-8 messages up to 128 octets succeed identically, while over-length or invalid UTF-8 messages are refused with the same error without closing the BGP session.
- The RFC 7999 BLACKHOLE agreement gate runs over the final egress communities Ze will transmit, withholding policy-added or egress-tagged `65535:666` routes from unagreed bilateral eBGP neighbors while continuing to deliver them to agreed eBGP peers, iBGP peers, and route-server clients.
- `show rib bgp | best` decodes MPLS label stacks and 8-octet Route Distinguishers to display IPv4 and IPv6 VPN routes as `<RD> <prefix>` (such as `65001:100 10.0.0.0/24` and `65001:100 2001:db8::/48`).
- SRv6 Service SID extraction scopes VPN and L3 families to the RFC 9252 SRv6 L3 Service TLV and EVPN to the SRv6 L2 Service TLV with no cross-type fall-through.
- ADD-PATH source-DOWN recovery against an untracked destination logs a warning and raises a `doctor-bgp-recovery-destination-untracked` diagnostic event so operators know stale routes may remain until the peer attaches to `bgp-rib` or resets.
- `bgp-rr` logs empty-destination reflection skips at `DEBUG` without raising a doctor fault, keeping `ERROR` logs reserved for real transport or engine refusals.
- RTC, VPLS, MUP, and FlowSpec NLRI hex decoders decode every NLRI packed in a section (including per-NLRI ADD-PATH Path Identifiers) and reject empty or malformed trailing octets; BGP-LS TLV 1024 emits `"A"` per RFC 9552 Table 7; and MVPN Leaf A-D (type 4) formats `leaf-ad` without reading a Route Distinguisher (RFC 6514 Section 4.4).
- The community attribute handler validates `add` buffers for whole 4-, 8-, and 12-octet values before writing to the wire, refusing malformed buffers cleanly at `WARN`.

## Corrects

none

## Exposure

Routers using an export policy statement or egress community tag to attach `65535:666` (`BLACKHOLE`) toward bilateral eBGP neighbors without a `blackhole { communities [ blackhole ]; }` agreement could previously advertise BLACKHOLE-tagged prefixes to those unagreed neighbors. Routers that only propagated received BLACKHOLE routes, or peered over iBGP or a route server, were not exposed.

## Upstream

none

## Asked by

none
