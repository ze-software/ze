# RFC 7999 BLACKHOLE

## Meta

| Field | Value |
|-------|-------|
| Name | RFC 7999 BLACKHOLE |
| Kind | protocol |
| Subsystem | bgp |
| Scope | complete |
| Level | experimental |
| Components | internal/component/bgp/plugins/rib, internal/component/bgp/plugins/filter_community |
| Real-path tests | test/plugin/bgp-blackhole-honor.ci, test/plugin/community-blackhole-noexport.ci, test/plugin/fib-blackhole.ci, test/vpp/vpp-blackhole-drop.ci, test/plugin/rfc7999-blackhole-readvertise-agreement.ci, test/plugin/community-blackhole-noexport-forked.ci, test/plugin/rfc7999-blackhole-readvertise-agreement-forked.ci, test/reload/rfc7999-blackhole-agreement-removed-by-reload.ci |
| Interop | bgp/bgp-rfc7999-blackhole-frr, bgp/bgp-rfc7999-blackhole-readvertise-frr |
| RFCs | rfc7999 |
| Docs | docs/guide/configuration.md |
| Doc review | 2026-12-31: pointed the source anchor of `blackholeRouteTypeForBest` at its new file, and read `blackholeReadvertiseRefused` against the relay rules described. Earlier, 2026-12-28: verified `test/vpp/vpp-blackhole-drop.ci` proves honored BLACKHOLE emits `FIB_API_PATH_TYPE_DROP` while non-covered prefix stays `FIB_API_PATH_TYPE_NORMAL` on the VPP backend; cleared AC-11 scope gap while keeping VPP marked working but unsupported in the first release. Earlier, 2026-11-28: the clause on the VPP drop now says VPP works but is not supported in the first release, and the Scope gaps row says the VPP backend proof is owed after the first release, which does not support VPP; they state release status and change no claim about the code. Earlier the same day: the clause added to the VPP drop says the VPP backend is planned after the first release; it states release timing and changes no claim about the code. Earlier, 2026-11-09: re-read after docs/guide/configuration.md made its blackhole examples accept imports explicitly and quoted the static action refusal; the blackhole communities and prefixes rules are unchanged, every source anchor resolves, and the description still matches. Earlier, 2026-10-07: every source anchor in the Description resolves to its file and symbol; the blackhole communities and prefixes leaves are augmented as the anchors name |
| Defect review | 2026-10-07: no plan/immediate spec found; standards/rfc/short/rfc7999.md reads Partial while the audit counted its requirements covered |

## Description

Per-session honoring of the BLACKHOLE community, off by default. The peer names the community it uses (`blackhole communities`, the well-known 65535:666 or its own) and the prefixes it is authorized to blackhole within (`blackhole prefixes`); RFC 7999 Section 3.3 states both conditions, so a peer with a community and no covering prefix blackholes nothing. A honored route becomes a discard route directly: a Linux FIB blackhole, or a VPP drop on the VPP backend, with no next-hop to allocate and no static route to pre-create. The same list governs the send side, which is RFC 7999 Section 3.1's requirement that the two networks agree before the community is advertised: `send bgp <sel> blackhole` and `send bgp <sel> unicast <prefix> community 65535:666` reach only the sessions that agreed, and a session that named its own value alone is left out rather than sent the prefix untagged. A relayed route carrying BLACKHOLE follows the same agreement: it reaches an eBGP neighbor only when that session agreed, iBGP sessions and route-server clients are not refused, and a reload that removes the agreement withdraws the route from that neighbor. <!-- source: internal/component/bgp/plugins/filter_community/blackhole.go -- blackholeReadvertiseRefused --> The leaves are augmented at the bgp, group and peer levels. <!-- source: internal/component/bgp/plugins/rib/yang/ze-rib.yang -- grouping blackhole-honor-fields --> <!-- source: internal/component/bgp/plugins/rib/rib_blackhole.go -- blackholeRouteTypeForBest -->
