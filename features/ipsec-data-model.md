# IPsec Data Model

## Meta

| Field | Value |
|-------|-------|
| Name | IPsec Data Model |
| Kind | daemon |
| Scope | partial |
| Scope gaps | close-action and dead-peer-detection action values all produce the same behavior, key-exchange ikev1 still negotiates IKEv2 |
| Level | experimental |
| Components | internal/component/ike/ipsec |
| Real-path tests | test/parse/ipsec-eap-auth.ci, test/parse/ipsec-psk-hex.ci, test/parse/ipsec-dh-group-range.ci, test/parse/ipsec-traffic-selector-port-needs-protocol.ci, test/ipsec/ipsec-traffic-selector-config.ci, test/reload/tx-ipsec-x509-requires-ca.ci |
| RFCs | rfc4301 |
| Docs | docs/guide/ipsec.md |
| Doc review | 2026-11-09: docs/guide/ipsec.md now states the ike-group and esp-group leafrefs, the local-address source table, local-address taking an address only and remote-address resolved on every connection attempt, which is what the description says; every source anchor resolves. Earlier, 2026-10-26: re-read after the IKE virtual-IP commits changed docs/guide/ipsec.md; every source anchor resolves; the row still states that close-action, the DPD action and key-exchange ikev1 do not change behavior; added the named remote-access pools and the virtual-ip-pool leaf, checked against ze-ipsec-conf.yang and the overlap refusal in validate.go |
| Defect review | 2026-10-07: open: plan/post-release/features/spec-ipsec-close-action-and-dpd-action-select-nothing.md, spec-ipsec-key-exchange-ikev1-runs-ikev2.md; journal unwired-feature.md and documentation-shows-config-the-parser-refuses.md rows name this config; journal rows naming a Component, not each re-verified here: guard-enumerates-instead-of-subtracting.md:22, silent-fall-through.md:24 |
| Extra criteria | supported: every enum value of an action leaf has a test proving distinct behavior = test/ipsec/ipsec-close-action-values.ci; supported: each journal row naming a Component re-verified as fixed or not a defect = none yet |

## Description

YANG `vpn { ipsec {} }` config for site-to-site VPN: ESP groups (proposals, time `lifetime`, volume `life-bytes` and `life-packets`, PFS), IKE groups (proposals, dead-peer detection, key-exchange, close-action; `close-action` and the dead-peer-detection `action` are parsed but every value produces the same behavior, and `key-exchange ikev1` still negotiates IKEv2), site-to-site peers (X.509 and PSK auth, VTI bind, group references). A peer's `remote-address` is an IPv4 literal or a DNS name, resolved again on every connect cycle; its `local-address` is an address literal or absent, and commit refuses anything else (a keyword such as `any`, or a name). With no `local-address` the peer sends from the `vpn ipsec interface` address, waiting while the interface has none and restarting when it changes, or, with no interface, from the source the routing table picks toward the peer. Algorithm enums match strongSwan naming. Cross-reference validation (group names, PKI certificates, interface binding, local-id/CN match). Operator-authored Security Policy Database entries under `vpn ipsec policy`, carrying the BYPASS and DISCARD dispositions of RFC 4301 Section 4.4.1 with a selector, a direction and a total order. Named virtual-IP pools under `vpn ipsec remote-access pool`, each a `range` and `range6` with DNS servers; a `respond` peer names one with `virtual-ip-pool`, and commit refuses a name no pool carries and two pools whose ranges overlap (RFC 3948 Section 5.1). Config diff detection for reload. <!-- source: internal/component/ike/ipsec/config.go -- IPsec config parser --> <!-- source: internal/component/ike/ipsec/types.go -- algorithm enums and struct types --> <!-- source: internal/component/ike/ipsec/validate.go -- cross-reference validation -->
