---
spec: address-group-consumers-3-services-protocols
topic: IPsec
feature: policy-address-group
---

## Before

Detection, DNS, MPLS admission, and IPsec address matches each parsed raw CIDR prefixes independently, could not reference `policy address-group` definitions, and handled malformed entries inconsistently: `anomaly shape allowlist` silently dropped non-prefix strings instead of refusing them; `ddos detect policy rule`, `service geodns source`, `rsvp-te reservation-policy`, and `vpn ipsec` certificate-URL exceptions silently masked host bits on non-canonical prefixes; `vpn ipsec policy` and `vpn ipsec site-to-site peer` traffic selectors accepted only one literal prefix per side; oversized literal traffic-selector lists had no validation ceiling; and IKEv2 traffic-selector encoding truncated payload counts past 255 without preflighting payload or buffer bounds.

## After

All seven service and protocol address-matching positions now use the shared `policy:address-member` YANG type and static CIDR `policy address-group` resolution, with tab completion scoped to `policy address-group`, strict refusal of prefixes with host bits set (naming the exact canonical correction), bare-host normalization to `/32` and `/128`, standby empty placeholder support beside populated members, fail-closed handling of explicit `none` and `invert yes` empty complements, and live policy-only reloads with transaction rollback:

- **Anomaly shaping (`anomaly shape allowlist`):** Resolves `@<group>` references across IPv4 and IPv6, refuses malformed non-prefix entries instead of dropping them, accepts standby empty placeholders beside real members and lone `none`, and restores the prior allowlist cleanly on transaction rollback.
- **DDoS detection policy (`ddos detect policy rule <prefix>`):** Expands `@<group>` list keys into one rule per member carrying the entry's `action`, `match`, and `scope` (preserving single-member semantics on `match source` and longest-prefix matching with deny winning ties), merges identical settings, refuses colliding prefixes with different settings naming both keys, accepts standby empty keys beside populated keys and `@<group>` holding `none` or an empty complement, and refuses bare `none` as a key.
- **GeoDNS (`service geodns source <prefix>`):** Expands `@<group>` list keys into one client-IP source entry per member pointing at the entry's `host-set`, merges identical prefix and host-set pairs, refuses conflicting host-sets for the same canonical prefix naming both keys, preserves longest-prefix matching and atomic snapshot reloads, and wires `ze plugin geodns` to the shared plugin CLI runner.
- **RSVP-TE admission (`rsvp-te reservation-policy rule * sender-prefix` and `endpoint-prefix`):** Resolves `@<group>` to the union of IPv4 members per side (accepting mixed dual-family groups while refusing nonempty IPv6-only values, including an IPv6 empty complement, ahead of empty-complement handling), keeps omitted leaves matching any sender or endpoint while `none`, `@nobody`, or an IPv4 empty complement matches nobody even on `deny`, and preserves multi-rule evaluation order.
- **IPsec Hash-and-URL certificate exceptions (`vpn ipsec site-to-site peer * authentication certificate-url-allow`):** Expands `@<group>` references for both the live certificate fetcher and `ze doctor` checks, requires `hash-and-url true`, and treats `none` as permitting no private destination exceptions.
- **Local IPsec SPD entries (`vpn ipsec policy * local prefix` and `remote prefix`):** Projects distinct same-family member pairs into flat kernel XFRM policies up to 256 pairs per entry (independent of the 64-pair peer selector cap), preserving direction, port, ICMP mask, transit, ordering, and partial-install rollback behavior. Family compatibility is checked before empty-complement inertness, and explicit `none` or a compatible empty complement withdraws all kernel projections even on `discard`.
- **IPsec peer traffic selectors (`vpn ipsec site-to-site peer * traffic-selector * local prefix` and `remote prefix`):** Expands distinct same-family member pairs into one TSi and one TSr proposal up to 64 pairs per peer (enforcing RFC 7296 Section 3.13 combination closure and keeping transport mode at one entry and one host pair), refuses written selector lists that yield zero total pairs so a peer never falls back to accepting any proposal, and preflights the 1-to-255 per-payload selector count and protected-message buffer capacity before writing bytes on the wire. Verified end to end against strongSwan 6.1.0 in both responder and initiator roles with bidirectional encrypted traffic across disjoint branch subnets and off-policy blocking.
- **Scoped startup isolation:** `anomaly shape`, `ddos detect`, `service geodns`, `rsvp-te`, and `vpn ipsec` each isolate invalid group or consumer references at daemon start under `doctor-service-not-started` while unrelated services start cleanly and strict validation continues to refuse invalid commits and reloads.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
