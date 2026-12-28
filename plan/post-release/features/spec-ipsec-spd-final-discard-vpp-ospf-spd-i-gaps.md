# Spec: ipsec-spd-final-discard-vpp-ospf-spd-i-gaps

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | ipsec |
| Release reason | `spec-ipsec-spd-final-discard-vpp-ospf` (`696a90b448`) closed `RFC4301-4.4.1-3` whole across Linux XFRM, VPP bound-WAN SPD, and OSPFv3 RFC 4552 manual-key SPDs and closed both VPP and OSPFv3 gaps in `RFC4301-5.2-1` and `RFC4301-5.2-9`. Both `RFC4301-5.2-1` and `RFC4301-5.2-9` retain two narrowed operational `{gap}` windows governed by prior owner rulings (`unmatched bypass` and startup ruling 5c refusal window), which belong after the first release alongside IPsec's post-release conformance work. |
| RFC gaps | RFC4301-5.2-1, RFC4301-5.2-9 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-28 |

## Task

Track and decide the remaining operational `{gap}` windows on `RFC4301-5.2-1` and `RFC4301-5.2-9` left open after `spec-ipsec-spd-final-discard-vpp-ospf` closed the VPP bound-WAN SPD and OSPFv3 RFC 4552 manual-key gaps:

1. **Explicit `unmatched bypass` configuration:** When an operator explicitly sets `vpn ipsec unmatched bypass`, packets matching no SPD-I entry are forwarded in the clear rather than discarded (`RFC4301-5.2-1`, `RFC4301-5.2-9` still carry this as an open RFC 4301 gap under owner decision of 2026-10-20).
2. **Startup catch-all refusal window (owner ruling 5c, 2026-11-20):** During daemon startup (`assertUnmatched` / `installUnmatchedAtStart` / `recordInterfaceCatchAllAtStart`), if the dataplane refuses catch-all installation, startup logs `doctor-ipsec-spd-catch-all-missing` and stays running with `ze signal restart` recovery until restart or reload, leaving an operational window where an unmatched inbound packet can be delivered.

Done means either closing those operational exceptions (requiring explicit owner reversal of the prior rulings or RFC summary/correction reconciliation under `./le rfc`) or obtaining formal RFC exception retirement where owner-decided policy diverges from RFC 4301 Sections 4.4.1 / 5.2.
