# Egress attribute conformance (RFC 4271 Section 5)

## Meta

| Field | Value |
|-------|-------|
| Name | Egress attribute conformance (RFC 4271 Section 5) |
| Kind | protocol |
| Subsystem | bgp |
| Scope | complete |
| Level | experimental |
| Components | internal/component/bgp/reactor |
| Real-path tests | test/plugin/local-pref-strip-ebgp.ci, test/plugin/med-not-propagated-across-as.ci, test/plugin/med-removal-before-decision.ci, test/plugin/med-locally-set-reaches-peer.ci, test/plugin/med-ibgp-post-selection-removal.ci, test/plugin/med-ibgp-ordinary-post-selection-removal.ci, test/plugin/rfc4271-partial-unknown-transitive.ci, test/plugin/rfc4271-attr-flags-low-nibble-relay.ci, test/plugin/rfc8092-large-community-no-repeat-egress.ci |
| Interop | bgp/bgp-local-pref-strip-gobgp, bgp/bgp-med-across-as-gobgp, bgp/bgp-attribute-default-localpref-gobgp, bgp/bgp-relay-withdraw-shape-frr, bgp/bgp-attr-flags-low-nibble-gobgp, bgp/bgp-large-community-no-repeat-gobgp, bgp/bgp-med-ibgp-post-selection-removal-gobgp, bgp/bgp-med-ibgp-ordinary-post-selection-removal-gobgp |
| RFCs | rfc4271, rfc8092 |
| Docs | docs/features/bgp-protocol.md |
| Doc review | 2026-12-28: judged the changed rows of the "Egress attribute rules" table of `docs/features/bgp-protocol.md` against code. LOCAL_PREF: `localPrefAllowedTo`, `applyFactsLocalPref`, `InternalSession`. MULTI_EXIT_DISC: `medPropagationAllowedTo`, `applyFactsMED`, `checkExportStatementMEDDelete`. Next-hop wire form: link_scope.go and peer_forward_facts.go. Also the AS_SET, first-AS, OTC, non-transitive and Origin Validation State rows. The flag and large-community sentences here match `normalizeTransmittedUpdateAt`, which the writer calls on every rail. Corrected in the page: a session with the RFC 7705 migration AS is internal too, the AS_SET rule has a second exemption, and the Origin Validation State wording. Corrected here: the name of the normalizer. Read but not judged against code: the rows whose text did not change (Partial bit, withdrawals before announces, relayed withdrawal, attribute order, RFC 8950, capability 77, own next hop beyond its two call sites). The other sections of the page are outside this subject |
| Defect review | 2026-11-23: RFC 4271 Section 9.1.2.2 iBGP MED post-selection preservation implemented and backed by ordinary-path unit and GoBGP interop proof; journal NEXT_HOP rail and LOCAL_PREF producer rows taken as open |
| Extra criteria | supported: each egress rule asserted on every rail that writes an UPDATE = test/plugin/egress-rules-every-rail.ci |

## Description

Each rule is enforced at one site and applies on every rail that writes an UPDATE (announce, forward, route server): LOCAL_PREF is never sent on an external session (5.1.5); a received MULTI_EXIT_DISC is not relayed to another neighboring AS (5.1.4), with the route-server client exempt per RFC 7947 Section 2.2.3; a selected MULTI_EXIT_DISC is preserved against raw post-selection egress removal on internal readvertisement (9.1.2.2) without synthesizing MED or overriding an explicit egress Set; no peer is sent its own address as NEXT_HOP (5.1.3); the Partial bit is set on an unrecognized transitive optional attribute (Sections 5 and 9); withdrawals are applied before announces (4.3); a relayed withdrawal creates no attribute (4.3 and 6.3); and attributes are inserted by ascending type code with MP_UNREACH first. The final session writer also clears the four unused low-order bits of every Attribute Flags octet (4.3) and drops a repeated LARGE_COMMUNITY value whichever producer added it (RFC 8092 Section 3), on the raw rail too. <!-- source: internal/component/bgp/reactor/session_egress_normalize.go -- normalizeTransmittedUpdateAt --> <!-- source: internal/component/bgp/reactor/forward_next_hop.go -- Section 5.1.3 --> <!-- source: internal/component/bgp/reactor/forward_med.go -- Section 5.1.4, Section 9.1.2.2 --> <!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- Section 5.1.5 -->
