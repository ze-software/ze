# Spec: srv6-evpn-label-width -- the SRv6 Service SID of an EVPN route

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | An EVPN route that carries an SRv6 Service SID is judged for best-path selection on the wrong Service TLV, and its transposed SID is never rebuilt, so the RFC 9252 resolvability check never runs on it. |
| RFC gaps | RFC9252-6.2-1 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Symptom. `bgp-rib` handles the SRv6 Service SID of an EVPN route wrongly in
three ways. Each is read at the producer, none was run.

| # | What happens today | Producer | RFC 9252 |
|---|--------------------|----------|----------|
| 1 | An EVPN Route Type 5 route that carries its SID in an SRv6 L3 Service TLV is excluded from best-path selection | `pool.serviceTLVFlagsForFamily` answers "L2 Service TLV only" for the whole EVPN family, so `isSRv6Ineligible` finds no valid SID | Section 6.5: "The SRv6 Service SID is encoded as part of the SRv6 L3 Service TLV." |
| 2 | An EVPN route whose SID Structure declares a transposition yields no SID. The route stays eligible, and the resolvability check is skipped for it | `nlrisplit.TranspositionLabel` reads only the VPN label field, so `srv6SIDFromResult` answers an invalid address and `candidateSRv6SIDResolved` treats the route as carrying no SID | Section 6: "the ingress PE MUST perform a resolvability check for the SRv6 Service SID before considering the received prefix for the BGP best path computation." |
| 3 | A received transposition on an EVPN route type that has no label field is accepted up to 24 bits | `nlrisplit.TranspositionLabelWidth` answers 24 for the whole EVPN family | Section 7: "The transposition offset and length MUST be 0 when the Sub-Sub-TLV is advertised along with routes where the Transposition Scheme is not applicable" |

Root cause. The Service TLV a route's SID comes from, and the field that
carries its transposed bits, depend on the EVPN route type. Both are decided
today from the address family alone.

Fix. One table per family, read from the route's own NLRI, says which Service
TLV binds to which carrier. `bgp-rib` reads the SID from the bound TLV, reads
the carrier at its full width (24 bits for EVPN), rebuilds the SID, and then
runs the eligibility and resolvability rules that already exist on the SID the
peer signaled. An operator sees the difference in `show`: a Route Type 5 SRv6
route becomes a best path, and an EVPN route whose rebuilt SID does not resolve
is listed as excluded.

Not changed here. The origination check (`CheckSRv6TranspositionForFamily`)
keeps judging the family: it accepts a transposition of up to 24 bits on any
EVPN route. Judging the route type there needs the NLRI at three entry points
that hold only the family today. `standards/rfc/short/rfc9252.md` row
RFC9252-3.2.1-2 records that the origination side does not judge the EVPN route
type, and this fix writes that into the row.

## Required Reading

- [ ] `ai/doors/bgp-plugins.md` - what a BGP plugin may reach
  → Constraint: `bgp-rib` never imports the EVPN NLRI plugin. The EVPN layout it needs is read through `internal/core/bgp/nlri/nlrisplit`, the core leaf that already frames and keys EVPN routes.
  → Constraint: `bgp-rib` runs internal or forked. Nothing in this fix crosses a process boundary: every byte it reads is in the RIB's own store.
- [ ] `ai/doors/bgp-engine.md` - core BGP packages
  → Constraint: `internal/core/bgp` imports no component, so the binding table holds no type of the RIB plugin.
  → Constraint: ADD-PATH is per family and per direction. The carrier read skips the four identifier octets only when the storing session frames the family with ADD-PATH, as `TranspositionLabel` does today.
- [ ] `docs/architecture/fib/fib-depth-4-srv6.md` - SRv6 SID extraction and the FIB chain
  → Decision: the Prefix-SID attribute is stored as opaque bytes and the SID is extracted lazily, at best-path time. This fix keeps that: it adds no stored copy of a label.
- [ ] `docs/architecture/plugin/rib-storage-design.md` - how a non-CIDR route is stored
  → Constraint: a non-CIDR route is keyed without its labels, and the wire NLRI it was last received with is kept beside the key (`FamilyRIB.setRouteNLRI`). The winner's labels are read from that wire NLRI (`Candidate.Route`).
- [ ] `standards/rfc/full/rfc9252.txt` - Sections 3.1, 3.2.1, 6.1 to 6.6 and 7, read in full
  → Constraint: Section 6.2: "MPLS Label1: This is associated with the SRv6 L2 Service TLV." and "MPLS Label2: This is associated with the SRv6 L3 Service TLV."
  → Constraint: Section 6.3: the PMSI Tunnel Attribute label "carries the whole or a portion of the Function part of the SRv6 SID when ingress replication is used and the Transposition Scheme of encoding (Section 4) is used; otherwise, it is set as defined in [RFC6514]."
  → Constraint: Sections 6.4 and 6.6: Service TLVs "are not advertised along with this route" (Route Type 4), and Route Types 6, 7 and 8 "do not require the advertisement of SRv6 Service TLVs".
  → Constraint: Section 7: "The path having any such Prefix-SID attribute without any valid SRv6 SID information MUST be considered ineligible during the selection of the best path for the corresponding prefix."
- [ ] `standards/rfc/full/rfc7432.txt` - Sections 7.1 and 8.2.1
  → Constraint: "Ethernet Tag ID {0xFFFFFFFF} is known as MAX-ET." and, for the Ethernet A-D per ES route, "The Ethernet Tag ID MUST be set to MAX-ET." The Ethernet Tag is how a Route Type 1 NLRI says which of the two it is.
- [ ] `standards/rfc/full/rfc6514.txt` - Section 5, PMSI Tunnel Types
  → Constraint: Tunnel Type "6 - Ingress Replication".

## Current Behavior

**Source files read:**
- [ ] `internal/core/bgp/nlri/nlrisplit/transposition.go` - `TranspositionLabelWidth` switches on the family and answers 20 for the two VPN families, 24 for EVPN, 0 otherwise. `TranspositionLabel` answers a label only for the VPN families: the 20-bit value of the first label of the stack. Its comment names the EVPN carriers it does not read.
- [ ] `internal/core/bgp/nlri/nlrisplit/evpn_key.go` - `keyEVPN` already walks the layout of Route Types 1 to 5 to build the route key, and drops the labels from it.
- [ ] `internal/component/bgp/plugins/rib/pool/srv6sid.go` - `ExtractSRv6SIDForFamily` reads the first L3 Service TLV for the unicast, labeled and VPN families and the first L2 Service TLV for EVPN (`serviceTLVFlagsForFamily`). `SRv6SIDResult` records the SID, the transposition offset and length, and not the TLV type. `parseSIDStructure` refuses a SID whose Argument Length is not 0. `ApplyTransposition` takes the label width as an argument and already handles 24.
- [ ] `internal/component/bgp/plugins/rib/rib_bestchange.go` - `entrySRv6SID` and `srv6SIDFromResult` rebuild the SID for the winner. `srv6SIDValidForFamily` bounds the Transposition Length by the family width. `isSRv6Ineligible` takes the family and the stored entry, and no NLRI.
- [ ] `internal/component/bgp/plugins/rib/rib_next_hop.go` - `candidateSRv6SIDResolved` runs the resolvability check on the SID `entrySRv6SID` answers, and treats an invalid address as "no SID, admitted".
- [ ] `internal/component/bgp/plugins/rib/storage/familyrib_opaque.go` - `RouteKey`, `routeNLRI`, `setRouteNLRI`: the wire NLRI of a non-CIDR path, labels included, is kept per path.
- [ ] `internal/component/bgp/plugins/rib/bestpath.go` - `Candidate.Route` is that wire NLRI.
- [ ] `internal/core/bgp/attribute/prefixsid.go` - `CheckSRv6TranspositionForFamily` refuses, at origination, a Transposition Length wider than `TranspositionLabelWidth` of the family. Its comment says a Ze receiver rebuilds no EVPN SID.
- [ ] `internal/component/bgp/plugins/rib/srv6_family_tlv_test.go` - `TestRIBSRv6ServiceTLVScopedByFamily` asserts that an EVPN path with a valid L3 Service TLV and no valid L2 one is ineligible. It passes no NLRI, so it holds for no route type in particular.

**Behavior to preserve:**
- VPN transposition and its tests (`TestSRv6TranspositionRestoresFunctionBitsFromNLRILabel`, `TestSRv6TranspositionTracksTheLabelValue`, `TestSRv6TranspositionWiderThanLabelFieldIsIneligible`).
- An EVPN route with no Prefix-SID attribute, or with one that holds no SRv6 Service TLV, is eligible and carries no SID.
- Only the first Service TLV of each type and the first SID Information Sub-TLV are read (RFC 9252 Section 7 and Section 3.1).
- A SID whose Argument Length is not 0 is ignored (RFC 9252 Section 3.2.1).
- The local policy that ignores SID resolvability (`srv6-sid-resolvability`).
- `isSRv6Ineligible` allocates nothing (`TestIsSRv6IneligibleAllocatesNothing`).
- A path whose attributes cannot be read stays excluded and is logged once.
- What the origination check accepts and refuses: up to 20 bits on the VPN families, up to 24 on EVPN, none on any other family.

**Behavior to change:**
- The three rows of the Task table.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Label width per family | `internal/core/bgp/nlri/nlrisplit/transposition.go` `TranspositionLabelWidth` | One width per family, read by the RIB's validity rule and by the origination check | replaces: the RIB reads the width of the route's own carrier. The family answer the origination check needs becomes the widest carrier the family's binding declares, so the width is still declared once (`ai/rules/no-layering.md`) |
| Label read for transposition | `internal/core/bgp/nlri/nlrisplit/transposition.go` `TranspositionLabel` | Reads the VPN label from the wire NLRI the route is stored with | extends: the same read, from the same stored NLRI, for the EVPN label fields |
| Service TLV per family | `internal/component/bgp/plugins/rib/pool/srv6sid.go` `serviceTLVFlagsForFamily` | A family list inside the RIB pool decides which Service TLV is read | replaces: the binding names the Service TLV, so one table holds both facts and the second family list goes |
| Per-family NLRI operations | `internal/core/bgp/nlri/nlrisplit/register.go`, the splitter and route-key tables | Each family registers its splitter and its key operation; `keyEVPN` knows the Route Type layouts | extends: the binding is a third per-family operation registered the same way, and the EVPN one reuses the offsets `keyEVPN` already checks |
| Stored wire NLRI of a non-CIDR path | `internal/component/bgp/plugins/rib/storage/familyrib_opaque.go` `setRouteNLRI`, `routeNLRI` | Keeps the labels a route key drops | extends by use: it is the source of the EVPN label, so no label side store is added |
| SID rebuild | `internal/component/bgp/plugins/rib/pool/srv6sid.go` `ApplyTransposition` | Merges label bits into the SID for a given width | does not apply a change: it is called with width 24 |
| Eligibility and resolvability | `internal/component/bgp/plugins/rib/rib_bestchange.go` `isSRv6Ineligible`, `internal/component/bgp/plugins/rib/rib_next_hop.go` `candidateSRv6SIDResolved` | RFC 9252 Section 7 exclusion and the Section 5 and 6 resolvability check | extends: both judge the SID the binding selects, and `isSRv6Ineligible` gains the path's NLRI |
| Origination check | `internal/core/bgp/attribute/prefixsid.go` `CheckSRv6TranspositionForFamily` | Refuses a transposition the family cannot carry | does not apply a behavior change: it reads the family's widest carrier from the binding registration and keeps judging the family. Its comment about the Ze receiver is corrected |
| Other-attribute walk | `internal/component/bgp/plugins/rib/rib_bestchange.go` `isSRv6Ineligible` | Walks the stored other-attributes bytes in place to find attribute 40 | extends: the same walk finds the PMSI Tunnel Attribute (22) for Route Type 3 |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | The RIB owes no order between different prefixes it sends together | agrees | The fix changes which EVPN paths are eligible. It changes no order of what the RIB sends. |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/bgp/plugins/rib` | The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block | agrees | The rebuilt SID is resolved by the same resolution a next hop uses, so a SID on a connected network resolves with no `connected { }` block. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib` | The pipe wins: a command path names the subject and stops | agrees | The fix adds no command and no pipe. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib` | A pipe operation works on the answer of the command before it | agrees | No pipe operation changes. The `show` answers keep their format; only which path is best changes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib` | reserve storage for its restart marker before it is needed | agrees | The graceful-restart marker is not read or written by this fix. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib` | a record holding scalar keys beside a nested list renders its scalar key-value block above | agrees | No output layout changes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib` | BGP peer `capabilities` and `statistics` views are declared command-owned pipe operations | agrees | The fix adds no view and no subcommand. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib` | no `request interface` command | agrees | The fix adds no command. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | A commit fails when it configures a feature that programs only the Linux kernel | agrees | The fix reads received routes. It adds no configuration and no data-plane feature. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | by one verdict that is the same at each | agrees | The fix adds no configuration verdict. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | The VPP firewall verifier, not a YANG annotation, decides | agrees | The fix touches no firewall code and no YANG. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | Every data-plane selector names the plane it programs | agrees | The fix adds no selector and no backend name. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | BGP egress next-hop rewriting belongs exclusively in the export filter chain | agrees | The fix is on the receive side, in best-path selection. It rewrites no next hop. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent | agrees | The fix does not touch an export chain. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | are BGP engine steps compiled into `policychain.Chain` | agrees | The fix adds no chain member. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | use standard last-write-wins folding | agrees | The fix sets no next hop. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | support both IPv4 (attr 3) and IPv6/MP_REACH | agrees | The fix does not touch `policy { statement }` or `Sets.NextHop`. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | applies only to forwarded routes and preserves the originator-chosen next hop | agrees | The fix changes no forwarded or originated route. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | is published through one queryable implied-filter seam | agrees | The fix inserts no filter. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | Ze always starts. The configuration of one service never makes `ze start` exit | agrees | The fix adds no start-time refusal. An EVPN path it excludes is one path left out of selection, with the daemon in service. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | is superseded for the start: ze starts, that feature stays off | agrees | The fix adds no start-time check. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | hold for the additional services only | agrees | The RIB stays an essential service. The fix changes nothing in how it starts. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | ze keeps only the management plane running | agrees | The fix changes no plugin start or failure path. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | reaches the peers without the reactor lock `r.mu` | agrees | The fix is in the RIB plugin and two core leaves. It takes no reactor lock. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | An incomplete BGP peer definition, an undecodable peer family | agrees | The fix reads no peer definition. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | An accepted configuration commit retries every BGP neighbour | agrees | The fix changes no commit or session path. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | are leaf-lists, so the config editor adds, removes and places one member at a time | agrees | The fix touches no firewall configuration. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` | agrees | The fix changes which BGP path is selected and the SID it carries. The path still reaches the FIB through `locrib` and `sysrib`, and no LDP binding decorates an SRv6 route. |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/bgp/plugins/rib` | installs it on the running listener at that reload | agrees | The fix touches no listener or certificate. |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/bgp/plugins/rib` | An authorized operator can commit the first or a later version of a declared device | agrees | The fix touches no fleet surface. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bgp/plugins/rib` | Every engine operation names the message it carries or `none` with a reason | agrees | The fix adds no engine operation and no message. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bgp/plugins/rib` | Engine-to-plugin event delivery never drops events on queue overflow | agrees | The fix changes how a stored path is judged, after delivery. It drops no event. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bgp/plugins/rib` | a plugin that only an optional dependency edge loads | agrees | The fix adds no plugin dependency. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bgp/plugins/rib` | mints one internal, non-wire boolean grant | agrees | The fix adds no grant and touches no AS_SET path. |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/rib` | use symmetric `short-lived` and `long-lived` containers inside `graceful-restart` | agrees | The fix touches no graceful-restart configuration. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/plugins/rib` | The short form at the edge of the tree is a screen display only | agrees | The fix prints no configuration. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/plugins/rib` | A list the printer groups into one multi-entry block prints its entry on the list's own line | agrees | The fix prints no configuration. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/plugins/rib` | A validation hint whose line is the line that opens a context | agrees | The fix adds no validation hint. |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/plugins/rib` | A deactivated list entry never shares its key with another entry of the same list | agrees | The fix reads no configuration list. |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/plugins/rib`, `internal/core/bgp/attribute` | Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in | agrees | The fix emits nothing and touches no FlowSpec code. |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/plugins/rib`, `internal/core/bgp/attribute` | A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write | agrees | The fix changes no sent receipt, replay or rebuild. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/bgp/plugins/rib` | starts each declared external program in query mode, never its run loop | agrees | The fix changes no plugin declaration or start. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp/plugins/rib`, `internal/core/bgp/attribute` | Record the exact count, latest reason and time for each peer and route refusal class | agrees | The reactor's refusal record is not touched. A path the RIB excludes is counted by the RIB's own unresolvable-SID counter, as today. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib` | it keeps the line intact and places an inline `# implied: ...` comment on the same line | agrees | The fix implies no configuration. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib` | Everything on the bus is a participant named by its configuration path | agrees | The fix adds no participant and no message. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib` | A `send > to` list written on a participant replaces the destinations | agrees | The fix reads no bus filter. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib` | A `receive > from` list limits who may address a participant | agrees | The fix reads no bus filter. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib` | A send and a receive allow-list of message names | agrees | The fix reads no bus filter. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib` | compile into one filter per participant | agrees | The fix reads no bus filter. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib` | The bus does not arbitrate between participants | agrees | The fix adds no arbitration. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib` | One display shows every registered default beside what the operator wrote | agrees | The fix registers no default. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib` | Keep allowing plaintext gNMI on loopback | agrees | The fix touches no listener. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib` | Route distribution that is not normal BGP distribution is controlled on the bus only | agrees | The fix adds no distribution setting. It changes which received EVPN path the RIB selects. |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Facts | FRR's transposition bound | FRR refuses an SRv6 SID Structure whose Transposition Length is above 20 for every route family, EVPN included, and withdraws the routes of that UPDATE. | agrees | RFC 9252 Section 6 sets 24 for EVPN, so the RFC decides and Ze accepts 21 to 24 on EVPN. An FRR peer never sends such a length, so the two interoperate. The interop scenario therefore cannot use FRR for a length above 20. |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Facts | FRR's Service TLV for Route Type 5 | FRR reads the SRv6 L3 Service TLV of an EVPN Route Type 5 route, and its EVPN code holds no transposition of a SID. | agrees | Ze reads the L3 Service TLV for Route Type 5, as Section 6.5 says and as FRR does. FRR cannot be the peer that sends a transposed EVPN SID. |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Facts | GoBGP as the interop sender | The GoBGP API copies the Transposition Length and the Transposition Offset of an SRv6 SID Structure from the request as given. | agrees | The interop scenario drives GoBGP through its API to send an EVPN route with a transposed SID. |

## Data Flow

### Entry Point
- A received EVPN UPDATE: MP_REACH_NLRI with one or more EVPN NLRIs, a Prefix-SID attribute (40) with SRv6 Service TLVs, and for Route Type 3 a PMSI Tunnel Attribute (22).

### Transformation Path
1. `bgp-rib` stores the path: the route key without labels, the wire NLRI beside it, the Prefix-SID and the PMSI Tunnel Attribute inside the stored other-attributes bytes. Unchanged.
2. When candidates are gathered, the RIB asks the family's binding operation for the route's bindings, from the wire NLRI.
3. For each binding in order, the RIB extracts the SID of that Service TLV type. The first binding whose SID is valid for the route is the route's SID. A SID is valid when the pool accepts its structure and its Transposition Length is not above the width of the binding's carrier.
4. When that SID declares a transposition, the RIB reads the carrier: the NLRI label field at the binding's offset, or the label of the PMSI Tunnel Attribute. It passes the value and the width to `ApplyTransposition`.
5. No binding with a valid SID, while the attribute holds an SRv6 Service TLV: the path is ineligible (Section 7).
6. A valid SID goes through the resolvability check, then best-path selection, then the best-change event, as today.

### The binding contract

One binding is a Service TLV type, a carrier and a width in bits. The binding
operation takes one wire NLRI without its path identifier and answers the
bindings in the order the RIB tries them.

| Family | Route | Service TLV | Carrier | Width |
|--------|-------|-------------|---------|-------|
| IPv4 and IPv6 unicast, labeled unicast | any | L3 | none | 0 |
| IPv4 and IPv6 VPN | any | L3 | first label of the NLRI label stack, its 20-bit value | 20 |
| EVPN | Route Type 1, Ethernet Tag not MAX-ET (per EVI) | L2 | the 3-octet MPLS Label field of the NLRI | 24 |
| EVPN | Route Type 1, Ethernet Tag MAX-ET (per ES) | L2 | none | 0 |
| EVPN | Route Type 2 | L2, then L3 | MPLS Label1 for L2; MPLS Label2 for L3, none when the NLRI holds one label | 24 |
| EVPN | Route Type 3 | L2 | the 3-octet label of the PMSI Tunnel Attribute when its Tunnel Type is 6; none without that attribute or with another type | 24, or 0 |
| EVPN | Route Type 5 | L3 | the 3-octet MPLS Label field of the NLRI | 24 |
| EVPN | Route Types 4, 6, 7, 8 and every other type | L2 | none | 0 |
| every other family | any | none | none | 0 |

An EVPN carrier is read as the whole 24-bit field, most significant bit first.
RFC 9252 says of each EVPN label field "the value is set in the 24 bits", so
the RFC 8277 read that drops the low four bits is never used for it.

A width of 0 means the Transposition Scheme does not apply: a SID whose
Transposition Length is not 0 is invalid there.

Why Route Type 1 per ES has no carrier. Section 6.1.1 puts the transposed bits
of a per-ES route in the ESI Label extended community, as Argument bits, and
bounds the Transposition Length by the Argument Length. Ze ignores every SID
whose Argument Length is not 0, which is the Section 3.2.1 rule for a receiver
that knows no Endpoint Behavior. So a per-ES SID with a transposition either
has an Argument and is ignored, or has none and breaks the Section 6.1.1 bound.
Ze holds no valid SID in both cases, and reads no ESI Label.

Why Route Type 2 tries L2 then L3. The route is a MAC route first: its L2
Service TLV is always present on a conforming route and its L3 one is optional
(Section 6.2.2). Section 7 excludes a path only when it has no valid SID
information at all, so an invalid L2 SID beside a valid L3 SID leaves the path
eligible, on the L3 SID.

Why Route Types 4, 6, 7 and 8 keep the L2 Service TLV. Sections 6.4 and 6.6 say
a sender does not advertise Service TLVs with them and say nothing about a
receiver that gets one. Ze keeps what it does today for a SID with no
transposition, so this fix changes nothing for them except the refusal of a
transposition that has no field to ride.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Stored path to binding | wire NLRI bytes, read in place | No |
| Binding to SID extraction | Service TLV type, to the pool's extractor | No |
| Stored attributes to carrier | attribute 22 found in the other-attributes bytes, read in place | No |

### Integration Points
- `nlrisplit` per-family registration: the binding operation is registered beside the splitter and the key operation.
- `pool`: the extractor takes the Service TLV type to read, and `SRv6SIDResult` records the type it read.
- `bgp-rib`: `entrySRv6SID`, `srv6SIDFromResult`, `isSRv6Ineligible`, `candidateSRv6SIDResolved` and the show path (`entrySRv6SIDResolved`) all select the SID through the binding. Each caller passes the path's wire NLRI.
- `attribute.CheckSRv6TranspositionForFamily`: reads the family's widest carrier from the binding registration.

### Changed-wire census
No byte Ze sends changes. The fix changes how received bytes are read. Readers
of the transposition carrier and of the width, from a search of `internal/` Go
sources for `TranspositionLabel`, `TranspositionLabelWidth`,
`serviceTLVFlagsForFamily`, `ExtractSRv6SIDForFamily` and `entrySRv6SID`
(control: the search finds `srv6SIDFromResult`, the known reader):
`rib_bestchange.go`, `rib_next_hop.go`, `rib_pipeline_bestfact.go`,
`rib_commands.go`, `rib_flowspec_validation.go`, `pool/srv6sid.go` and
`attribute/prefixsid.go`. Non-Go sources were not searched.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | The PMSI Tunnel Attribute of a stored path is in the other-attributes bytes | Inferred: `storage.Bundle` has no PMSI field and `isSRv6Ineligible` finds attribute 40 there. Not read at the store's writer | The Route Type 3 unit test stores a path through the real UPDATE entry point and reads the label back. If the attribute is not there, the store keeps it the same way it keeps attribute 40 | unvalidated |
| A-2 | Every caller of `isSRv6Ineligible` holds the path's wire NLRI | `Candidate.Route` in the gather path, `item.rawNLRI` in the show path; the two callers in `rib_commands.go` and `rib_flowspec_validation.go` were not read | A caller with no NLRI for a family whose binding needs one gets no binding, so the path is ineligible: it fails closed. The review reads each caller | unvalidated |
| A-3 | The interop lab can call the GoBGP API of its container | The existing GoBGP scenarios hold only `gobgp.toml` and `ze.conf`; no API step was found | Read `internal/le/interoplab` before the scenario is written. If no step exists, the scenario adds a native action that calls `AddPath` | unvalidated |
| A-4 | No GoBGP command-line option originates an EVPN route with a Prefix-SID | A search of `cmd/gobgp/global.go` that was cut at 30 lines | Read the EVPN argument parser of `cmd/gobgp` at the lab's version. If it can, the scenario uses the command line | unvalidated |
| R-1 | A Route Type 5 SRv6 route that was excluded becomes a best path and is published | `show` output after the fix | This is the fix. The functional test asserts it | open |
| R-2 | An EVPN route whose rebuilt SID does not resolve was a candidate and is now excluded | The unresolvable-SID counter and `show` | This is RFC 9252 Section 6. The local policy `srv6-sid-resolvability` still ignores the verdict where the operator set it | open |
| R-3 | A stored NLRI shorter than its Route Type layout | `keyEVPN` already refuses such a layout for the key | The binding operation checks the same lengths before it reads a label and answers no binding, so the path fails closed | open |
| R-4 | A Route Type 3 route with a transposition and a PMSI tunnel that is not ingress replication is now ineligible | Section 6.3 leaves multicast trees out of scope | Section 7 makes it invalid: the scheme has no field there | open |
| R-5 | `TestRIBSRv6ServiceTLVScopedByFamily` asserts the old EVPN rule with no NLRI | The test goes red | Its EVPN cases are rewritten per route type. That is a change to what a test proves, so the `ze-test-judge` skill judges it against Sections 6.2 and 6.5 before it lands | open |
| R-6 | The eligibility hot path gains a read of the NLRI | `TestIsSRv6IneligibleAllocatesNothing`, the best-path benchmarks | The binding operation reads bytes in place and returns values, with no allocation. It runs only for a path whose Prefix-SID holds an SRv6 Service TLV | open |
| R-7 | Origination accepts a transposition on an EVPN route type that has no carrier, and a Ze receiver now refuses that route | An operator originates such a route by hand with `update text` | The attribute octets are explicit operator input (`ai/rules/rfc-compliance.md`). The RFC summary row RFC9252-3.2.1-2 records the origination side | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| EVPN UPDATE, Route Type 5, L3 Service TLV | → | binding, SID extraction, eligibility | `TestEVPNRouteType5ReadsL3ServiceTLV` |
| EVPN UPDATE, Route Type 5, transposed SID | → | 24-bit carrier read, `ApplyTransposition` | `TestEVPNRouteType5TranspositionReads24BitLabel` |
| EVPN UPDATE through the daemon, then `show` | → | the whole path | `test/plugin/evpn-srv6-transposition.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Route Type 5, valid SID in an L3 Service TLV, no transposition | The path is eligible and its SID is the attribute's SID. Survivor: a Route Type 5 path whose only Service TLV is L2 stays ineligible, because Section 6.5 binds the route to the L3 TLV |
| AC-2 | Route Type 5, Transposition Length 16, the label field holds the Function bits | The SID equals the one the sender started from, bit for bit. Survivor: the same route with another label value yields another SID, because the SID tracks the label |
| AC-3 | Route Type 5, Transposition Length 24, a label value whose low four bits are not 0 | All 24 bits are in the SID. Survivor: none; a 20-bit read would lose those four bits and is not permitted on EVPN |
| AC-4 | Route Type 2 with Label1 and Label2 holding different values, valid L2 Service TLV with a transposition | The SID is rebuilt from Label1. Survivor: Label2 is ignored for the L2 SID, because Section 6.2 binds it to the L3 TLV |
| AC-5 | Route Type 2, no valid L2 SID, valid L3 Service TLV with a transposition | With Label2 present the SID is rebuilt from Label2 and the path is eligible. Survivor: with one label only, that L3 SID is invalid and the path is ineligible, because its carrier is absent |
| AC-6 | Route Type 1 per EVI, valid L2 Service TLV with a transposition | The SID is rebuilt from the NLRI label field. Survivor: none; every per-EVI route with a valid transposed SID is rebuilt |
| AC-7 | Route Type 1 per ES (Ethernet Tag MAX-ET), SID Structure with a Transposition Length above 0 | The path is ineligible. Survivor: a per-ES path with Transposition Length 0 and Argument Length 0 keeps its attribute SID and stays eligible |
| AC-8 | Route Type 3, L2 Service TLV with a transposition, PMSI Tunnel Attribute of Tunnel Type 6 | The SID is rebuilt from the PMSI label. Survivor: the same route with no PMSI attribute, or with another Tunnel Type, is ineligible, because the scheme has no field there |
| AC-9 | Route Type 4, 6, 7 or 8 with a Service TLV whose Transposition Length is above 0 | The path is ineligible. Survivor: with Transposition Length 0 the path behaves as today (L2 Service TLV SID, eligible), because the RFC states no receiver rule for it |
| AC-10 | Route Type 5, Transposition Length 25 | The path is ineligible. Survivor: Transposition Length 24 is eligible, the last valid value |
| AC-11 | A VPN route with a transposed SID | The three existing VPN transposition tests pass unchanged: 20-bit label, width 20. Survivor: none changes |
| AC-12 | An EVPN route with no Prefix-SID, or a Prefix-SID with no SRv6 Service TLV | Eligible, no SID, as today. Survivor: all such routes, because Section 7 excludes only a path that has a Service TLV |
| AC-13 | An EVPN route whose rebuilt SID has no route in the Loc-RIB | The path is excluded from candidacy and counted as unresolvable. Survivor: the same route is a candidate when a route covers the rebuilt SID, or when `srv6-sid-resolvability` ignores the check for that peer |
| AC-14 | Origination of a Prefix-SID with a transposition | The existing origination tests pass unchanged: accepted up to 20 on the VPN families and up to 24 on EVPN, refused above, refused on every other family. Survivor: a transposition on an EVPN route type with no carrier is still accepted at origination (R-7) |
| AC-15 | The pages that state EVPN transposition | `docs/features/srv6.md`, `docs/architecture/fib/fib-depth-4-srv6.md`, `docs/architecture/wire/nlri-evpn.md` and `docs/architecture/route-selection.md` state the per-route binding, and `standards/rfc/short/rfc9252.md` rows RFC9252-6.1-1, RFC9252-6.2-1 and RFC9252-3.2.1-2 state what Ze now reads and what stays a gap (the Function Length bound, the route type at origination) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestTranspositionBindingPerRoute` (`nlrisplit`) | Every row of the binding contract, from wire NLRI bytes; a short NLRI answers no binding | |
| `TestEVPNRouteType5ReadsL3ServiceTLV` (`rib`) | AC-1, red today: the path is ineligible | |
| `TestEVPNRouteType5TranspositionReads24BitLabel` (`rib`) | AC-2 and AC-3, red today: no SID | |
| `TestEVPNRouteType2BindsLabelToServiceTLV` (`rib`) | AC-4 and AC-5 | |
| `TestEVPNRouteType1PerEVITransposition` (`rib`) | AC-6 | |
| `TestEVPNRouteType1PerESTranspositionIsIneligible` (`rib`) | AC-7, red today: eligible | |
| `TestEVPNRouteType3TranspositionReadsPMSILabel` (`rib`) | AC-8 | |
| `TestEVPNRouteTypeWithoutLabelFieldRefusesTransposition` (`rib`) | AC-9, red today: eligible | |
| `TestEVPNTranspositionWiderThan24IsIneligible` (`rib`) | AC-10 | |
| `TestRIBSRv6ServiceTLVScopedByFamily` (`rib`, changed) | AC-12 and the VPN half unchanged; the EVPN cases name a route type | |
| `TestEVPNResolvabilityUsesReconstructedSID` (`rib`) | AC-13, red today: the path is a candidate | |
| The existing origination tests of `CheckSRv6TranspositionForFamily` (`attribute`) | AC-14, green before and after | |

The `rib` tests drive a received UPDATE through the RIB to best-path selection,
as `TestSRv6TranspositionRestoresFunctionBitsFromNLRILabel` does. Each test
that carries an `RFC requirement:` tag owes its discrimination record in the
same commit (rows RFC9252-6.2-1, RFC9252-5-1, RFC9252-5-2, RFC9252-3.2.1-2).

### Boundary Tests
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Transposition Length, EVPN carrier | 0 to 24 | 24 | N/A | 25 |
| Transposition Length, VPN carrier | 0 to 20 | 20 | N/A | 21 |
| Transposition Length, no carrier | 0 | 0 | N/A | 1 |
| EVPN label field value | 0 to 16777215 | 16777215 | N/A | N/A (3 octets) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `evpn-srv6-transposition` | `test/plugin/evpn-srv6-transposition.ci` | A peer sends a Route Type 5 route with a transposed SID. A route in the Loc-RIB covers the rebuilt SID and does not cover the SID with zeros in place of the transposed bits. `show` lists the route as best. A second route with another label value is listed as excluded, unresolvable | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-evpn-srv6-transposition-gobgp` | `test/interop/scenarios/` | GoBGP, through its API (`UnmarshalSubSubTLVs` copies the two transposition fields) | Ze selects an EVPN Route Type 5 route GoBGP sends with an L3 Service TLV and a transposed SID, and shows the rebuilt SID. Red before the fix: the route is not a best path | |
| `bgp-evpn-frr` (existing) | `test/interop/scenarios/` | FRR | Control: EVPN routes with no SRv6 Service TLV are selected as before | |

## Subsystems changed
- `internal/core/bgp/nlri/nlrisplit` - the per-family binding operation and its registration; the family-only width function and the VPN-only label read go into it
- `internal/component/bgp/plugins/rib/pool` - SID extraction by Service TLV type; the result records the type; the family list goes
- `internal/component/bgp/plugins/rib` - SID selection through the binding, the 24-bit carrier read, the PMSI label read, eligibility with the path's NLRI
- `internal/core/bgp/attribute` - the origination check reads the family's widest carrier from the binding registration; its comment is corrected

### Integration Checklist
- [ ] Applicable surfaces checked. YANG, CLI grammar, completion, env var, doctor check, Prometheus counter: N-A, the fix adds no config, command, dependency or counter. It reuses the unresolvable-SID counter and the existing `show` and doctor reports. BGP family surface: N-A, no new family, capability or attribute.

### Documentation Update Checklist
- [ ] `docs/features/srv6.md`: the Transposition and SID extraction rows state the per-route binding. The row "Transposition ... (VPN/EVPN)" is false for EVPN today.
- [ ] `docs/architecture/fib/fib-depth-4-srv6.md`, `docs/architecture/wire/nlri-evpn.md`, `docs/architecture/route-selection.md`, `docs/architecture/rib/unified-locrib.md`: each claim about the EVPN label or the Service TLV of a family, found with `./le spec citation anchors spec plan/release/fixes/spec-srv6-evpn-label-width.md`.
- [ ] `standards/rfc/short/rfc9252.md`: rows RFC9252-6.1-1, RFC9252-6.2-1 and RFC9252-3.2.1-2.
- [ ] `internal/core/bgp/attribute/prefixsid.go`: the comment that says a Ze receiver rebuilds no EVPN SID.

## Design presentation

### What changes
- The Service TLV an SRv6 SID is read from, and the label field that carries its transposed bits, are decided per route, from one table, and no longer per address family.

### Before and after
- **Before:** a peer sends EVPN Route Type 5 `10.1.0.0/24` with an L3 Service TLV, SID `2001:db8:1::`, Transposition Offset 48, Length 16, and label field `0x00AB10`. Ze excludes the route from best-path selection, and `show` lists no best path for it.
- **After:** Ze reads the L3 Service TLV, takes the first 16 bits of the label field (`0x00AB`), rebuilds `2001:db8:1:ab::`, checks that it resolves, and selects the route. `show` lists it as best.
- **Before:** the same SID on a Route Type 2 route with an L2 Service TLV is eligible with no SID, and no resolvability check runs.
- **After:** the SID is rebuilt from Label1 and the route is a candidate only when the SID resolves.
- **Before:** a Route Type 4 route with a Service TLV whose Transposition Length is 16 is eligible.
- **After:** it is excluded from best-path selection, because the route has no label field.

### Alternatives set aside
- Keep the family as the unit and read the L3 Service TLV as a fallback for all of EVPN. It fixes Route Type 5 and gets Route Type 2 wrong: a route with both TLVs would use whichever SID came first, with a label bound to the other TLV.
- Store the EVPN labels in a label side store at ingest, as labeled unicast does. The wire NLRI of the path is already stored with its labels, so a second copy of them is a second declaration of one fact.
- Read the ESI Label extended community for Route Type 1 per ES. No SID Ze accepts can use it, because Ze ignores a SID with an Argument.
- Judge the route type at origination too. The three entry points hold the family and not the NLRI where they call the check, so this needs a change of each one; the RFC summary records the gap instead.

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Fix and prove** -- write the failing tests of the TDD plan, add the binding operation and its registration, move SID extraction, selection and eligibility onto it, delete the two family lists it replaces, then edit the pages and the three RFC summary rows. The main thread runs the scoped tests, the lint, `./le rfc record` for each tagged unit and `./le rfc check`. The interop scenario is written after A-3 and A-4 are settled.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `guard-added-to-one-half-of-a-pair.md` | 2026-12-23 | BGP aggregate, `contributorsBesideDiscard`: the SRv6 Service SID of a contributor is not asked for beside the discard |

## RFC Documentation (Scope: protocol)

Add `// RFC 9252 Section X.Y: "<quoted requirement>"` above each row of the
binding the code implements, and above the 24-bit read.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 9252 Sections 6.1.2, 6.2, 6.3, 6.5 | `bgp-rib` loaded, no option: the SID of an EVPN route is read from the bound Service TLV and rebuilt from the 24-bit carrier | none: no option selects the Service TLV or the carrier | AC-1 to AC-8 tests | N-A |
| RFC 9252 Section 7 | Default: a path with an SRv6 Service TLV and no valid SID is ineligible; a transposition wider than its carrier, or with no carrier, makes the SID invalid | none | AC-7, AC-9, AC-10 tests | N-A |
| RFC 9252 Section 6, resolvability | Default: the rebuilt SID must resolve before the path is a candidate | `srv6-sid-resolvability` ignores the verdict per peer or group, as Section 5 allows | `TestEVPNResolvabilityUsesReconstructedSID` | `TestSRv6ResolvabilityBypassConfigAndReload` (existing) |

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | ab1b1789a4 |
| Verdict | REWORK |
| Evidence | The defect holds: `nlrisplit.TranspositionLabel` reads no EVPN label at HEAD |
| Evidence | Names the skeleton cited moved: `labelWidthForSAFI` is now `nlrisplit.TranspositionLabelWidth`, and family-scoped extraction (`pool.ExtractSRv6SIDForFamily`) landed after it was written |
| Evidence | The skeleton missed that Route Type 5 uses the L3 Service TLV (Section 6.5), which the family-scoped extraction turned into an exclusion from best-path selection |

The goal of the June skeleton holds. Its design did not fit `main`: it assumed
one Service TLV per family and left the carrier questions open. This file is
the redesign, written on 2026-12-07.

## Review Gate

### Run 1 (initial)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|

### Fixes applied

### Run 2+ (re-runs until clean)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|

### Final status
- [ ] `/ze-review` re-run shows 0 BLOCKER, 0 ISSUE
- [ ] All NOTEs recorded above (or explicitly "none")

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path <dir>/` and `./le go lint run scope "<dir>"`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
