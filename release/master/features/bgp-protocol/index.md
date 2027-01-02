# BGP Protocol

### Address Families

| Family | Config Name | AFI/SAFI | Encode | Decode | Route Config |
|--------|-------------|----------|--------|--------|--------------|
| IPv4 Unicast | `ipv4/unicast` | 1/1 | Yes | Yes | Yes |
| IPv6 Unicast | `ipv6/unicast` | 2/1 | Yes | Yes | Yes |
| IPv4 Multicast | `ipv4/multicast` | 1/2 | Yes | Yes | Yes |
| IPv6 Multicast | `ipv6/multicast` | 2/2 | Yes | Yes | Yes |
| IPv4 VPN | `ipv4/mpls-vpn` | 1/128 | Yes | Yes | Yes |
| IPv6 VPN | `ipv6/mpls-vpn` | 2/128 | Yes | Yes | Yes |
| IPv4 FlowSpec | `ipv4/flow` | 1/133 | Yes | Yes | Yes |
| IPv6 FlowSpec | `ipv6/flow` | 2/133 | Yes | Yes | Yes |
| IPv4 FlowSpec VPN | `ipv4/flow-vpn` | 1/134 | Yes | Yes | Yes |
| IPv6 FlowSpec VPN | `ipv6/flow-vpn` | 2/134 | Yes | Yes | Yes |
| IPv4 MPLS Label | `ipv4/mpls-label` | 1/4 | Yes | Yes | Yes |
| IPv6 MPLS Label | `ipv6/mpls-label` | 2/4 | Yes | Yes | Yes |
| L2VPN EVPN | `l2vpn/evpn` | 25/70 | Yes | Yes | Yes |
| L2VPN VPLS | `l2vpn/vpls` | 25/65 | Yes | Yes | Yes |
| BGP-LS | `bgp-ls/bgp-ls` | 16388/71 | No | Yes | No |
| BGP-LS VPN | `bgp-ls/bgp-ls-vpn` | 16388/72 | No | Yes | No |
| IPv4 MVPN | `ipv4/mvpn` | 1/5 | Yes | Yes | Partial |
| IPv6 MVPN | `ipv6/mvpn` | 2/5 | Yes | Yes | Partial |
| IPv4 RTC | `ipv4/rtc` | 1/132 | Yes | Yes | No |
| IPv4 MUP | `ipv4/mup` | 1/85 | Yes | Yes | Yes |
| IPv6 MUP | `ipv6/mup` | 2/85 | Yes | Yes | Yes |
| IPv4 SR-Policy | `ipv4/sr-policy` | 1/73 | Yes | Yes | Yes |
| IPv6 SR-Policy | `ipv6/sr-policy` | 2/73 | Yes | Yes | Yes |

The BGP-LS rows describe the general NLRI codec and route-configuration API.
The separate [`bgp-ls-export`](https://github.com/ze-software/ze/blob/main/docs/architecture/wire/nlri-bgpls.md#consumer-decoding-and-origination)
plugin originates standard SAFI 71 routes from native IGP or EPE state. It does
not add generic text/API BGP-LS encoding or SAFI 72 origination.

SR-Policy route encoding leaves the Binding SID's unassigned flag bits clear
(RFC 9830 Section 2.4.2). It does not request S-Flag or I-Flag behavior.

An SR-Policy route carries an SRv6 Binding SID in one of two sub-TLVs, and the
operator chooses which:

| Route keyword | Sub-TLV written | Value |
|---------------|-----------------|-------|
| `srv6-binding-sid <ipv6-address>` | SRv6 Binding SID, type 20 (RFC 9830 Section 2.4.3) | Length 18: Flags, RESERVED, the 16-octet SID |
| `binding-sid srv6 <ipv6-address>` | Binding SID, type 13 (RFC 9830 Section 2.4.2) | Length 18: Flags, RESERVED, the 16-octet SID |
| `binding-sid mpls <label>` | Binding SID, type 13 | Length 6: Flags, RESERVED, the label entry |
| `binding-sid null` | Binding SID, type 13 | Length 2: Flags, RESERVED, no BSID |

RFC 9830 recommends type 20 for an SRv6 BSID and keeps the type-13 form for
speakers that followed early drafts, so use `binding-sid srv6` only toward such a
peer. `binding-sid srv6` takes an IPv6 address; an IPv4, IPv4-mapped or zoned
address is refused at load with the token and the fix. One Binding SID
sub-TLV is written per route: when a route names several `binding-sid` forms,
`mpls` wins over `srv6`, which wins over `null`.

`ze show bgp decode ... | json` shows a received Tunnel Encapsulation attribute under
`tunnel-encapsulation`, one entry per tunnel TLV. A Binding SID sub-TLV is shown
with its `flags` and its `mpls-label` (Length 6), its `srv6-sid` (Length 18), or
neither (Length 2); any other length is shown `malformed` with its value octets
in hex. The SRv6 Binding SID sub-TLV (type 20) is shown the same way with its
`srv6-sid`. Every other sub-TLV is shown as its `type` and its `value` in hex.

An SR-Policy route configured in `nlri { ipv4/sr-policy add ... }` or encoded
with `ze bgp encode -f ipv4/sr-policy` carries only labels it can send as
written. `binding-sid mpls` accepts 16 to 1048575: 0 to 15 are the reserved
MPLS values RFC 9830 Section 2.4.2 forbids, and a label is 20 bits wide.
`type-a mpls` accepts 0 to 1048575. A value outside the range is refused with
the token, the value and the range, before any UPDATE is built.

On receipt, an SR-Policy NLRI whose length is not 12 octets (AFI 1) or 24
octets (AFI 2) makes its UPDATE treat-as-withdraw, and NLRI framing that
cannot be walked resets the session (RFC 9830 Section 5). An SR-Policy
announcement with no Tunnel Encapsulation attribute is treat-as-withdraw
(RFC 9830 Section 4.2.1).

<!-- source: internal/component/bgp/plugins/nlri/srpolicy/config.go -- buildBindingSIDSubTLV, checkBindingSIDLabel, parseSegmentList -->
<!-- source: internal/component/bgp/plugins/nlri/srpolicy/split.go -- judgeSRPolicySection -->
<!-- source: internal/component/bgp/reactor/session_tunnel_encap.go -- applyTunnelEncap -->

<!-- source: internal/component/bgp/plugins/nlri/evpn/register.go -- EVPN family registration -->
<!-- source: internal/component/bgp/plugins/nlri/srpolicy/register.go -- SR-Policy family registration -->
<!-- source: internal/component/bgp/plugins/nlri/flowspec/register.go -- FlowSpec family registration -->
<!-- source: internal/component/bgp/plugins/nlri/vpn/register.go -- VPN family registration -->
<!-- source: internal/component/bgp/plugins/nlri/mup/register.go -- MUP family registration -->
<!-- source: internal/component/bgp/plugins/nlri/ls/register.go -- BGP-LS family registration -->
<!-- source: internal/component/bgp/plugins/nlri/labeled/register.go -- MPLS label family registration -->
<!-- source: internal/component/bgp/plugins/nlri/vpls/register.go -- VPLS family registration -->
<!-- source: internal/component/bgp/plugins/nlri/mvpn/register.go -- MVPN family registration -->
<!-- source: internal/component/bgp/plugins/nlri/rtc/register.go -- RTC family registration -->
<!-- source: internal/component/bgp/plugins/nlri/rtc/encode.go -- EncodeNLRIHex -->

### L3VPN PE integration (`ipv4/mpls-vpn` and `ipv6/mpls-vpn`)

Backbone peers in the `default` instance negotiate `ipv4/mpls-vpn` (`1/128`)
and `ipv6/mpls-vpn` (`2/128`). Named customer VRFs bind to those tables with
`route-distinguisher` and `route-target` (`ze_bgp` builds). The `route-target`
block accepts `import`, `export`, ephemeral `both`, and `allow-ce` inside
`network { instance <name> }`.
<!-- source: internal/component/bgp/plugins/rib/yang/ze-rib.yang -- augment /network-instance:network/network-instance:instance -->

Inside `bgp-rib`, one VRF-aware process allocates per-`(VRF, AF)` MPLS `OpPop`
labels (`mplsfib.SourceL3VPN`). It installs them through
`ze-plugin:mpls-fib-apply` before it originates VPN routes. Target VRF tables
import only RT-matched routes (`vpnImportStore` keyed by `(rd, fam, pfx)`).
Routes share their stored attributes and enforce RFC 4364 Section
4.3.1 CE RT stripping or `allow-ce` filtering. Co-located VRFs exchange routes
with no MPLS labels under RFC 4364 Section 4.3.6. Non-BGP VRFs use `locrib`
in-process or `redistevents` and `routeinstall` forked, and `bgp-rib` and
`sysrib` unmap `::ffff:a.b.c.d` next hops.
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_pe.go -- l3vpnPEController, vpnLocRIBInstance -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_export.go -- overrideEntryExtCommunities, sanitizeCEExtCommunities -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_import.go -- vpnImportStore, applyDefaultVPNBestSnapshot -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_label.go -- l3vpnLabelAllocator, EnsureVRFLabels -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_nonbgp.go -- ensureNonBGPVRF, applyNonBGPRouteBatch -->
<!-- source: internal/component/sysrib/nhresolver.go -- unmapNextHop, ResolveWithTransport -->
<!-- source: pkg/plugin/sdk/mplsfib.go -- ApplyMPLSEntries -->

### Capabilities

| Capability | Code | RFC | Description |
|------------|------|-----|-------------|
| Multiprotocol Extensions | 1 | RFC 4760 | Multi-protocol BGP (AFI/SAFI negotiation) |
| 4-byte ASN | 65 | RFC 6793 | 32-bit AS numbers |
| Route Refresh | 2 | RFC 2918 | Request full route re-advertisement |
| Enhanced Route Refresh | 70 | RFC 7313 | Bounded clear and re-send |
| ADD-PATH | 69 | RFC 7911 | Multiple paths per prefix |
| Extended Message | 6 | RFC 8654 | Up to 65535 bytes: local advertisement permits receive, peer advertisement permits send; OPEN and KEEPALIVE are unchanged |
| Extended Next Hop | 5 | RFC 8950 | IPv6 next-hop for IPv4 NLRI |
| Graceful Restart | 64 | RFC 4724 | Session preservation across restarts (Restarting Speaker: after any restart, planned or not, the R-bit is set for each peer until its session is back; the restart marker kept beside the database remembers that BGP ran) |
| Long-Lived GR | 71 | RFC 9494 | Extended stale route retention with LLGR_STALE community and depreference |
| BGP Role | 9 | RFC 9234 | Peer relationship role |
| Hostname | 73 | draft-walton-bgp-hostname-capability | FQDN capability |
| BFD Strict-Mode | 74 | draft-ietf-idr-bgp-bfd-strict-mode | Holds the session until BFD is up; advertised when configured |
| Software Version | 75 | draft | Software version advertisement |
| Link-Local Next Hop | 77 | draft-ietf-idr-linklocal-capability | A 16-octet next hop holding one IPv6 link-local address, which RFC 2545 has no form for |
| PATHS-LIMIT | 76 | draft-abraitis-idr-addpath-paths-limit | Per-family path count limit for ADD-PATH |

<!-- source: internal/core/bgp/capability/capability.go -- capability code constants -->
<!-- source: internal/core/bgp/capability/encoding.go -- EncodingCaps fields ASN4, ExtendedMessageRecv, ExtendedMessageSend, AddPathMode, ExtendedNextHop, PathsLimitSend, PathsLimitRecv -->
<!-- source: internal/core/bgp/capability/session.go -- SessionCaps fields RouteRefresh, EnhancedRouteRefresh, GracefulRestart -->
<!-- source: internal/component/bgp/plugins/role/register.go -- BGP Role capability plugin -->
<!-- source: internal/component/bgp/plugins/hostname/register.go -- Hostname capability plugin -->
<!-- source: internal/component/bgp/plugins/softver/register.go -- Software Version capability plugin -->
<!-- source: internal/component/bgp/plugins/llnh/register.go -- Link-Local NH capability plugin -->

### AS number notation

An AS number is one 4-octet number on the wire (RFC 6793). RFC 5396 Section 2
names three ways to write that number in text. Ze READS all three wherever an
AS number is configured or typed at a command.

That includes a route distinguisher in every form Ze parses one, and the
administrator of an extended community such as `target:1.10:5`. It also
includes the `as-path` of `show bgp encode route`, the MVPN `source-as`, the
`show rib bgp | limit path` filter, the `AS<n>` peer selector, and `rpki validate`. The
`./le mrt` command reads them on `--peer-asn` and `--local-as`.

One reader answers each of those forms. `selector.ParseASNSelector` is the
`AS<n>` selector, for every peer command and for the policy filter.
`attribute.ParseExtCommunityAdmin` is the extended-community administrator, for
all four of its parsers. A private copy of either is what `./le repo
check` now reports.

The `L` suffix of an extended community forces the four-octet encoding, and it
is orthogonal to the spelling: `65000L`, `0.100L` and `1.10L` each say it. For
a value of more than 65535 the value forces that encoding by itself, so the
suffix is redundant there and is accepted.

AS 65546 is written `65546` in asplain, and `1.10` in both asdot and asdot+.
Each field of the dotted form is a 16-bit value, so `0.65546` is not a spelling
of it. The tree stores the decimal form, so the notation an operator types
changes nothing downstream.

These configured fields hold an AS number and still read decimal only:

- the AS half of a standard community. RFC 1997 page 3 encodes it in the first
  two octets. Two octets hold no four-byte AS number. The only dotted spelling
  that fits is `0.Y`, and that names the AS number `Y` already names.
- the Global Administrator of a large community. RFC 8092 Section 5 pins the
  canonical representation to three decimal integers.
- the 2-octet administrator of a route origin (`origin:ASN:IP`) and of a
  filter's extended-community match. Two octets again, as above.

`bgp { as-notation }` selects the notation Ze WRITES. `asplain` is the default,
and RFC 5396 Section 3 recommends it. `asdot` writes an AS number of 65536 or
more as `X.Y`, and leaves a lower one as a decimal integer. `asdot+` writes
every AS number as `X.Y`.

The leaf reaches every surface an operator reads an AS number on:

- the route rows of `show rib bgp`
- the peer rows of `show bgp peer` and of bare `show bgp`
- the ROA and ASPA rows of `show bgp rpki`
- the `show bgp irr` rows
- the CLI dashboard
- the looking glass tables and topology graph
- the BGP pages of the web interface

Under a dotted notation those AS numbers are JSON STRINGS rather than JSON
numbers, because `1.10` is not a JSON number. Every Ze reader of such a payload
accepts both forms (`asn.Number`, `asn.FromJSON`), so a client renders what the
producer rendered.

Five surfaces stay asplain whatever the leaf says, because their text is a
contract rather than a display:

- the AS path of the plugin event stream
- the `update text` command Ze replays to itself
- the `as-path` field a filter plugin reads
- the text form of the plugin process protocol
- the `as_path` of the birdwatcher-compatible looking glass API

A dotted AS number there would stop a configured filter matching, or fail a
client that parses an integer. The ExaBGP bridge writes ExaBGP's own text
format, and that program fixes the spelling.

<!-- source: internal/core/bgp/asn/asn.go -- Parse, Append, Number, Configured -->
<!-- source: internal/core/bgp/attribute/text.go -- ParseASPathText, ParseCommunity, ParseLargeCommunity -->
<!-- source: internal/component/bgp/config/routeattr.go -- ParseRouteDistinguisher, ParseASPath, ParseAggregator -->
<!-- source: internal/core/bgp/nlri/rd.go -- ParseRDString, the RD reader every command word reaches -->
<!-- source: internal/core/bgp/attribute/text.go -- ParseExtCommunityAdmin, the one extended-community administrator reader -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- as-notation leaf -->
<!-- source: internal/component/bgp/plugins/rib/rib_attr_format.go -- asPathList -->
<!-- source: internal/core/bgp/attribute/text_append.go -- AppendText, which stays asplain -->

### Peer AS check and AS migration (RFC 7705)

Ze refuses an OPEN whose AS is not the one the peer is configured for, and an
OPEN carrying AS 0, with NOTIFICATION 2/2 Bad Peer AS. The AS judged is the
Four-octet AS capability's value when the peer sends one. A dynamic peer, whose
AS is learned from its OPEN, is exempt. Each refusal is counted in
`ze_bgp_open_rejected_bad_peer_as_total` (`docs/guide/monitoring.md`).

`session { asn { migration <asn> } }`, on a peer or a group, runs one iBGP
session under either of two local AS numbers (RFC 7705 Section 4.2). Ze accepts
an OPEN carrying the local or the migration AS, treats the session as internal
whichever AS won, and opens with the local AS first, switching to the other one
on the next attempt only after the peer answers Bad Peer AS. The external-session
options of RFC 7705 Section 3.3 are `local` and `local-options`. Both are in
`docs/guide/configuration.md`, "AS Migration (`local-as`)" and "Internal AS
Migration (RFC 7705 Section 4.2)".

<!-- source: internal/component/bgp/reactor/session_open_as.go -- validateOpenPeerAS, rejectOpenPeerAS -->
<!-- source: internal/component/bgp/reactor/session_as_migration.go -- peerASAccepted, isIBGPWith, noteASMigrationRejection, openLocalAS -->
<!-- source: internal/component/bgp/reactor/config.go -- parsePeerSettings, migration -->

### Multipath installation

When several BGP candidates tie under multipath selection, Ze carries the
winner and its equal-cost sibling next hops into the shared Loc-RIB. The system
RIB then emits one ECMP group to the active FIB backend. Membership-only
changes, such as one equal-cost peer disappearing, update the installed group
without requiring the winning peer to change. The labels of a labeled route are
not carried per sibling yet: every member of the group gets the winner's label.

`show rib | ecmp` reports one row per member of the group, each carrying the
group's member count in `ecmp-paths`. Together the rows are the complete
installed next-hop set.

<!-- source: internal/component/bgp/plugins/rib/bestpath.go -- SelectMultipath -->
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- mirrorToLocRIB -->
<!-- source: internal/core/rib/locrib/candidate.go -- Path.ECMP -->
<!-- source: internal/core/rib/locrib/manager.go -- siblingNextHops -->

### Ordinary BGP transit

`bgp-rib` carries learned routes between peers, and its registered bus defaults
admit it on every peer, so no `bus` block is needed. A peer that narrows its
`bus` keeps transit only while `bgp-rib` receives its UPDATEs and session state
as a source, and may send it UPDATEs as a destination. The
[ordinary transit guide](../../guides/route-reflection/index.md#without-route-reflection)
lists the messages.

<!-- source: internal/component/bgp/plugins/rib/rib_dissemination.go -- disseminationDecls -->
<!-- source: internal/component/plugin/busgraph/dissemination_validate.go -- validateDisseminationProcess -->

Ze advertises the selected learned route when the destination's configured
export policy accepts it. This applies to internal and external peers. A new
session receives the current exportable selection, and a negotiated route
refresh resends the selection for the requested address family. Ze replaces
or withdraws earlier advertisements as selection or export eligibility changes.

<!-- source: internal/component/bgp/filterapi/export_kind.go -- UnconfiguredExportAccepts -->
<!-- source: internal/component/bgp/plugins/rib/rib_ordinary_destination.go -- updateSelectedDestination -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh.go -- requestRefresh -->
<!-- source: internal/component/bgp/reactor/selected_flush.go -- writeSelected, retireSelected -->

### Startup convergence hold (`update-delay`)

`bgp update-delay max-delay <seconds>` holds the first advertisement of a
speaker that has just started, so a neighbor receives one settled route set
instead of an initial set followed by corrections. The optional
`establish-wait <seconds>` ends the hold early, on the peers that have reached
Established by then. It must not be more than `max-delay`, and Ze refuses a
configuration where it is, at `ze config validate` as well as at startup.

While Ze holds, sessions negotiate, reach Established and receive UPDATE
messages as usual. Ze sends no UPDATE and no End-of-RIB marker, because the
initial routing update has not completed and RFC 4724 Section 4.1 makes the
marker a claim that it has. The hold ends on the first of three conditions:
every configured peer sends its own End-of-RIB marker, `establish-wait` expires
with one or more peers established, or `max-delay` expires. A peer that never
comes up cannot extend the wait past `max-delay`.

After the markers or `max-delay`, Ze also waits until its routes are selected, so
its own End-of-RIB follows them. That wait ends 30 seconds after the longest
`max-delay` of all network instances at the latest, with a warning.
`establish-wait` ends the hold without it.

Ze waits for the marker rather than for Established, because Established says
only that the neighbor answered. RFC 4724 Section 4.1 excludes two kinds of peer
from that wait by name, and Ze excludes the same two: a peer that advertised no
graceful-restart capability, which has promised no marker, and a peer whose
capability carries the Restart State bit, which is deferring its own initial
update.

A dynamic-group member is held like every other peer. Ze cannot know how many
members will come, so `show bgp update-delay` counts the configured peers only.
The route selection does wait for a member that is up, when that member has
graceful restart and did not restart itself, until it has sent its End-of-RIB or
its session ends. The advertisement follows the selection.
<!-- source: internal/component/bgp/plugins/rib/selection_deferral.go -- onPeerNegotiated, evaluateReleasesLocked -->

`show bgp update-delay` reports the hold: whether it is running, which condition
ended it, and how many expected peers have converged.

The hold applies at startup alone. A reload validates a changed `update-delay`
and Ze keeps the hold it already armed, or none: re-arming would withhold routes
from a neighbor that already has them.

When `max-delay` is not written, Ze holds after a restart of BGP for at most 120
seconds, when a peer has graceful restart, and does not hold at its first start.
`max-delay 0` holds nothing at any start. Each network instance has its own
`update-delay`, its own hold and its own peers to wait for. After such a restart
`establish-wait` does not end the hold: only the markers or the time limit do.

Ze does not wait for a neighbor that `shutdown` keeps down, or for one that a
reload removes. A network instance that a reload removes and adds again goes on
with the rest of its hold.

<!-- source: internal/component/bgp/reactor/update_delay.go -- updateDelayHold, Peer.startInitialRoutes -->
<!-- source: internal/component/bgp/reactor/deferral_bound.go -- DeferralBound, deferAtStart -->
<!-- source: internal/component/bgp/config/update_delay.go -- ParseUpdateDelay -->

While the hold can run, `bgp-rib` also defers best-path selection per address
family when Ze starts, for the same time at most, as RFC 4724 Section 4.1
requires of a restarting speaker. A family is selected once every configured peer has negotiated and
each one that advertised Graceful Restart without the Restart State bit has
sent its End-of-RIB marker for that family, or once `max-delay` expires. The
same marker is awaited from each other peer that is up with Graceful Restart and
without that bit, such as a dynamic member, until its session ends. A peer
that advertised no graceful-restart capability, and a peer whose capability
carries the Restart State bit because it is restarting itself, are not waited
for. The deferral is armed once per start of BGP. A reload does not arm it again,
and an instance that a reload removes and adds again goes on with what is left.

<!-- source: internal/component/bgp/plugins/rib/selection_deferral.go -- selectionDeferral, onPeerNegotiated, evaluateReleasesLocked, deferSelection -->

### Route aggregation (`bgp aggregate`)

`bgp aggregate <prefix>` makes `bgp-rib` synthesize one IPv4 or IPv6
aggregate route while selected routes more specific than the prefix exist,
following RFC 4271 Section 9.2.2.2, install it in the Loc-RIB as a discard route, and announce
it to the peers outside the contributing ASes.
Routes whose MULTI_EXIT_DISC differs are not aggregated: the aggregate is
suppressed and a warning names the prefix. ORIGIN is the worst of the
contributors (INCOMPLETE, then EGP, then IGP). When the contributors'
NEXT_HOPs differ, `next-hop` names the local address to use, and the
aggregate is suppressed when that address is not local; without it Ze picks a
local session or interface address of the family.

The aggregate is originated from the local AS (`bgp session asn local`)
whatever contributes to it, the consistent brief aggregation of RFC 9774
Section 5.2. Its AS_PATH is empty before Ze adds the local AS for an external
peer, so one ROA for the prefix and that AS covers it. `brief-origin-as <asn>`
names another origin: the AS_PATH is then the leading AS_SEQUENCE the
contributors share, cut after the right-most instance of that AS, and the
aggregate is suppressed with a warning when that sequence does not hold it. A
configuration with no local AS and no `brief-origin-as` is refused, and so is one
that leaves `aggregator` true, its default, without a local AS and a `router-id`.
The AS_PATH never holds an AS_SET, and ATOMIC_AGGREGATE is set
when a contributor carries it or when AS numbers were left out. The
contributors' AGGREGATOR attributes are discarded, and Ze attaches its own
(local AS and router ID) unless `aggregator false`. The aggregate carries none
of the contributors' standard, extended or large communities. Unit tests cover the
synthesis, the origin AS, the discard route and the peers it is sent to. The
interop scenario `bgp-aggregate-withheld-from-contributor-frr` configures an
aggregate between two FRR routers; it is written and has not been run yet. No
functional test configures aggregation.

On this router the aggregate is a discard route (RFC 9774 Section 6.3). A packet
that a more specific route covers is forwarded by that route, and any other
packet inside the prefix is dropped while the aggregate is the selected route.
It is selected over every route BGP learned for exactly that prefix. A static,
connected or IGP route for exactly that prefix wins at the default distances, and
then forwards. `show rib` marks the discard with
`forwarding-action` `blackhole`. The NEXT_HOP peers are told is the one above,
and the discard is never announced.

A more specific route does not contribute when its next hop is reachable only
through a route the discard would hide, such as the default route.

Ze does not announce the aggregate to an AS that contributed to it (RFC 9774
Section 6.2). Those are every AS in the AS_PATH of a contributing route, and the
AS of the external peer the route came from. A peer whose AS starts contributing
later has the aggregate withdrawn, and one whose AS stops contributing is sent
it. An internal peer never counts as a contributing AS. A peer with
`rib from disable` is not sent the aggregate.
A peer the aggregate is kept from is not sent a route Ze learned for exactly that
prefix either, while the aggregate exists. A peer that could not be sent the
aggregate keeps such a learned route. The aggregate is sent to it again after 30
seconds when the sending failed, and after a change of its export policy when that
peer could not take the route. The MED goes to internal peers only.
Two entries that name one prefix, such as `10.0.0.0/8` and `10.1.0.0/8`, are
refused. The more specific routes are not
suppressed for anyone.

<!-- source: internal/component/bgp/plugins/rib/aggregate.go -- parseAggregateRule, refuseUnformableAggregate, synthesizeAggregate, aggregateCheckMED, aggregateOrigin, aggregateNextHop, aggregateOriginAS, aggregateBriefASPath, aggregateAtomic, aggregateOwnAggregator, encodeAggregateAttributes, formatAggregateAnnounceCommand, contributorsBesideDiscard, recomputeAggregateRule, publishAggregateRoute -->
<!-- source: internal/component/bgp/plugins/rib/aggregate_peers.go -- aggregateContributingASes, aggregateWithheldFrom, takesAggregates, aggregateAnnounceCommandFor, settleAggregatePeers, replayAggregatesToPeer -->
<!-- source: internal/component/bgp/plugins/rib/aggregate_standing.go -- learnedHeldBackLocked -->
<!-- source: internal/component/bgp/plugins/rib/aggregate_retry.go -- retryAggregates, offerRefusedAggregates -->
<!-- source: internal/core/rib/locrib/entry.go -- selectBest -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- list aggregate -->
<!-- source: internal/le/interoplab/bgp/check_aggregate_frr.go -- checkAggregateFRR -->

### Long-Lived Graceful Restart readvertisement

RFC 9494 stale-route handling is applied per destination on both normal
forwarding and RIB readvertisement. An LLGR-capable peer receives the stale
route with LLGR_STALE. A non-LLGR peer, eBGP or iBGP, receives a withdrawal.
`session { advertise-llgr-stale enable; }` on a peer or its group sends the route
to a non-LLGR iBGP peer instead, with LLGR_STALE, `NO_EXPORT` and `LOCAL_PREF=0`,
so that a partial deployment keeps reachability without preferring stale
information. Ze refuses the setting on a peer configured as eBGP. A non-LLGR eBGP
member of a listen range that has it still receives a withdrawal.
This applies to a route at the LLGR stale level, one Ze marked LLGR stale or one
received with LLGR_STALE from a neighbor Ze sent LLGR to, on every path that
advertises it: live forwarding, RIB replay and route refresh, and the
`bgp-adj-rib-in` replay. A route in its conventional GR period carries no
LLGR_STALE and is advertised like any other.

During stale readvertisement, Ze runs only the export policy members that
declare `readvertise`, the LLGR filter among them. The whole policy runs for a
route sent before the peer's export policy last changed, for a route the policy
had withdrawn, and for a peer whose policy has no such member.

<!-- source: internal/component/bgp/plugins/gr/gr_egress.go -- LLGREgressFilter -->
<!-- source: internal/component/bgp/plugins/gr/gr_filter.go -- evaluateLLGREgress -->
<!-- source: internal/component/bgp/plugins/gr/gr_advertise_stale.go -- enabledFor, refuseExternalAdvertiseStale -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- sendStaleReadvertise, sendStaleForwardWithoutOptedRail -->
<!-- source: internal/component/bgp/reactor/stale_readvertise_chain.go -- staleChainFor, staleChainForBatch, runStaleChainWithMeta -->

### Egress attribute rules

Several rails write an UPDATE: the announce rails that encode a route Ze
produced, the forward rail that relays another speaker's UPDATE, and the
route-server rail. Each rule below is answered at one site that every rail asks,
rather than re-derived per rail. The rails that re-derived a rule disagreed about
it: the announce rail stripped LOCAL_PREF toward an external peer and the forward
rail did not.

| Rule | RFC | Behavior |
|------|-----|----------|
| LOCAL_PREF off an external session | 4271 Section 5.1.5 | Removed from every UPDATE toward an external peer, relayed UPDATEs included. Recorded after the export filter pass, so a filter that sets LOCAL_PREF does not override the prohibition. A session is internal when the peer's AS is the local AS of the session or its RFC 7705 migration AS. Ze names no confederation member-AS, so the RFC 3065 exception is never active. |
| LOCAL_PREF on an internal session | 4271 Section 5.1.5 | Present in every UPDATE toward an internal peer. A relayed route that arrives without LOCAL_PREF, such as one learned from an external peer, gets LOCAL_PREF 100, the value the announce rail writes. A received value, or one an export filter sets, is kept. |
| IPv4 NLRI behind an IPv6 next hop needs Extended Next Hop | 8950 Section 4 | A relayed route whose MP_REACH_NLRI carries IPv4 or VPN-IPv4 NLRI with an IPv6 next hop is withheld from a peer that did not negotiate the Extended Next Hop pair for that AFI/SAFI, and logged. The next hop the export filter chain selects (built-in `next-hop:auto`/`next-hop:self`/`next-hop:unchanged`, `policy { statement }`, or a raw export override) is the one judged. Withdrawals in the same UPDATE still reach the peer. An announce with an explicit IPv6 next hop is refused for such a peer. |
| A received MULTI_EXIT_DISC is not relayed | 4271 Section 5.1.4 | Removed when the value about to be written is the value that arrived. A metric an announce rail or an export filter sets is kept, because that is Ze originating one. A route-server client keeps the received metric (RFC 7947 Section 2.2.3). |
| Configured MULTI_EXIT_DISC removal | 4271 Section 5.1.4 | `policy/statement/<name>/rule/<rule>/del/med`, on an import chain only. On an export chain the configuration is refused at load and flagged by `doctor-bgp-modify-med-ignored` (Section 9.1.2.2). |
| Post-selection MULTI_EXIT_DISC preservation on iBGP readvertisement | 4271 Section 9.1.2.2 | Because Ze compares MED across same-neighbor-AS iBGP and eBGP candidates, `applyFactsMED` restores the selected MED on internal readvertisement if a raw export replacement omitted it, while standing aside for an explicit egress MED Set and never synthesizing MED when the selected route carried none. Proven on ordinary `bgp-rib` transit by `bgp-med-ibgp-ordinary-post-selection-removal-gobgp` and on the route-server rail by `bgp-med-ibgp-post-selection-removal-gobgp`. |
| No peer receives its own address as next hop | 4271 Section 5.1.3 | Asked of the built body, after the export chain, for a relayed route and for an originated one. The route is withheld from that peer and logged; it is never rewritten, which keeps RFC 7947 Section 2.2.2 transparency. Withdrawals in the same UPDATE still reach the peer. |
| A route naming this speaker is not installed | 4271 Section 5.1.3 | Excluded from best-path candidacy rather than refused at install, so a sound alternative wins. "Itself" is every address on an interface of the network instance the route is in, and the local address of each session there, for every address family. An address that arrives or leaves later elects the stored routes again. [How Ze learns the addresses](https://github.com/ze-software/ze/blob/main/docs/architecture/bgp/interface-event-reactions.md#the-decisions). |
| Partial bit on an unrecognized transitive optional attribute | 4271 Sections 5 and 9; 7947 Section 2.2 | Stamped at ordinary-session ingest. A configured route-server client's optional attributes instead retain their received flags and values, including unknown non-transitive attributes, for transparent client redistribution. A relayed UPDATE going to an ordinary peer is normalized on its outgoing copy without changing the client copy. Recognition comes from Ze's attribute registry. Session-reset and treat-as-withdraw skip the ingest stamp, since they propagate nothing. |
| Partial bit on a well-known or optional non-transitive attribute | 4271 Section 4.3 | Cleared at ingest, at the same site as the stamp above and over the same bytes, so the RIB, the route-server relay and every rebuild carry the repaired octet. RFC 7606 Section 3(c) judges the Optional and Transitive bits only, so a peer's forbidden Partial bit arrives as a valid attribute and would otherwise be relayed unchanged. The two walks act on disjoint classes: an optional transitive attribute keeps the bit an earlier AS set. |
| Redundant Large Community values are removed | 8092 Section 3 | Removed at ingest, at the same site as the Partial-bit walks, keeping the first occurrence of each value in the order received, so the RIB, the route-server relay and every rebuild carry the attribute without the repeat. The removal is silent: no RFC 7606 action, no NOTIFICATION. An attribute with no repeated value is only read, and the received bytes are published unchanged. |
| Withdrawals before announces | 4271 Section 4.3 | All withdrawals run before all announces, in the legacy sections and the multiprotocol ones, so one UPDATE naming a prefix in both leaves it reachable. |
| A relayed withdrawal carries no path attributes | 4271 Sections 4.3 and 6.3 | An UPDATE advertising no reachable NLRI gets no attribute created on it: no next-hop rewrite, no RFC 4456 reflection stamp, no community tag, no policy delta, no AS_PATH prepend. Rewriting an attribute the source already carries stays allowed, which keeps the RFC 6793 Section 4.2.2 width transcode. |
| One attribute order for every builder | 4271 Section 5 | Path attributes are inserted by type code in ascending order on every rail. MP_UNREACH_NLRI stays first, out of type-code order, so a withdrawal precedes an announcement in one message. |
| The next-hop wire form matches its length octet | 4760, 2545 Section 3 | The MP_REACH Next Hop length and the bytes written derive from one value. The IPv6 link-local address is appended after the global one only when this speaker shares a locally connected subnet with the peer and with the entity the global next hop names, and it is always that entity's own link-local. After this speaker's own global it is this speaker's configured `link-local`, which is never paired with another router's global. A next hop Ze writes that names another router on the shared link (an explicit export-chain `policy { statement { rule { set { next-hop ... } } } }`, a static or API route) carries that router's link-local, read from the kernel neighbor table: the global's entry gives a link-layer address on a device, and the one resolved `fe80::/10` entry with the same pair is that router's link-local. When the table names none (no entry for the global, an unresolved entry, no link-local or more than one for that link-layer address) or cannot be read, the global goes alone and Ze logs a warning that names the next hop and the reason. When the table later names the link-local, Ze advertises the route again in place, without resetting the session. A relayed pair must have an IPv6 global unicast first address and an IPv6 link-local unicast second address, apart from the canonical VPN exception below; otherwise the native route is withdrawn before the pair can be advertised or silently reduced to a single address. These checks judge effective policy output, not obsolete received addresses, and preserve an independently valid legacy sibling. For valid pairs, the implemented prefix-membership predicates retain the received link-local only when one locally connected prefix holds both the destination and the effective global address (for VPN-IPv6, when a locally connected prefix holds the destination, RFC 4659 Section 3.2.1.1). Otherwise the link-local half is removed and the global goes alone. This is not proof of next-hop-entity identity or whole RFC2545-3-3 adjacency. The global-unicast requirement also covers unpaired IPv6 globals: loopback, unspecified, multicast and IPv4-mapped next hops in an IPv6-family MP_REACH cause a withdrawal even toward an on-link peer. Native IPv4-family MP next hops and negotiated standalone link-local IPv6 retain separate handling. RFC 4659 Section 3.2.1.1 permits its canonical 48-octet VPN-IPv6 unspecified-global/link-local pair on an established link-local-only peering; that pair is preserved with zero RDs. The `link-local` leaf supplies the address; it does not decide that the address is sent. The second address rides on the NEXT HOP being IPv6 rather than on the prefix, so IPv4 NLRI carried behind an IPv6 next hop (RFC 8950 Section 3) gets the same 32-octet field. |
| A 16-octet link-local next hop needs capability 77 | draft-ietf-idr-linklocal-capability Sections 2, 3 and 5 | The Link-Local-only form is sent only where the session negotiated the capability, and for IPv4 NLRI only where RFC 8950 Extended Next Hop Encoding was negotiated as well. A route whose next hop is link-local is left out of the announcement on any other session, and logged, rather than encoded in a form RFC 2545 Section 3 forbids. This holds for originated and forwarded routes alike, including export-chain `next-hop:self` (and route-origination `next-hop self`) on a session that runs over a link-local address. |
| A malformed 32-octet next hop on a capability-77 session is withdrawn | draft-ietf-idr-linklocal-capability Section 6 | A received Next Hop field of 32 octets must be a Global (or `::`) followed by a Link-Local, or two Link-Locals. Any other pair makes the UPDATE treat-as-withdraw (RFC 7606 Section 7.3). Without the capability, only the length is judged |
| A reflected link-local-only next hop stays on its own segment | draft-ietf-idr-linklocal-capability Section 4 | A route reflector withholds such a route from a client that shares no connected subnet with the original advertiser, and logs the suppression. A client the operator configured next-hop-self for receives it with this speaker's address instead, which is the other answer Section 4 allows. A link-local prefix is never read as evidence of a shared segment. |
| No AS_SET or AS_CONFED_SET is advertised | 9774 Section 3 | Asked of the built body after the export chain, on every rail. Two sources are exempt: raw injection, and a route that a verified `ze exabgp plugin` process originates. For every other route, an UPDATE whose AS_PATH or AS4_PATH, in any occurrence, holds a set segment is written as the withdrawal of its prefixes instead, logged as a rate-limited warning that names the peer and the route count, and counted on `ze_bgp_as_set_withdrawn_total`. Proven against FRR by the interop scenario `bgp-rfc9774-as-set-frr`. |
| A received AS_SET or AS_CONFED_SET is treat-as-withdraw | 9774 Section 3 | An UPDATE whose AS_PATH or AS4_PATH holds a set segment is handled as a withdrawal of its prefixes (RFC 7606), whatever the AS width, on every session except one whose `session as-set` the operator set to `accept` (default `withdraw`). The log line carries `RFC 9774 Section 3: AS_SET in AS_PATH`. Proven by `test/plugin/rfc9774-as-set-receive-treat-as-withdraw.ci` and by `bgp-rfc9774-as-set-frr`, where Ze's own RIB never holds the injected set route. |
| A malformed OTC Attribute is treat-as-withdraw | 9234 Section 5 | An UPDATE whose Only to Customer (OTC) Attribute has a length other than 4 is handled as a withdrawal of its prefixes (RFC 7606). The check runs on every session and for every address family, also when the peer has no `role`. The log line carries `RFC 9234 Section 5: OTC length <n> is not 4`. |
| A received route whose leftmost AS is not the peer's is treat-as-withdraw | 4271 Section 6.3, 7606 Section 7.2, 7947 Section 2.2.2.2 | On an eBGP session, an UPDATE whose AS_PATH does not start with an AS_SEQUENCE naming the peer's AS is handled as a withdrawal of its prefixes, logged as `AS_PATH first AS does not match the neighbor AS`. `session { enforce-first-as false; }` on a peer or group turns the check off (default `true`), and a session configured with `role { import rs-client; }` skips it. iBGP sessions never run it. Proven by `test/plugin/enforce-first-as-default-withdraws.ci` and `test/plugin/enforce-first-as-disabled-accepts.ci`. |
| Non-transitive extended communities stay inside the AS | 4360 Section 6, 5701 Section 2, 7947 Section 2.2.4 | Every community whose T bit is set is removed from the EXTENDED_COMMUNITIES and IPv6 extended communities attributes sent to an eBGP peer, and an attribute left empty is omitted. iBGP peers receive them all. Three kinds are still sent: one the peer's export policy adds with `extended-community-add` (unless the received route already carried it), one on a route Ze originates (a static route or an API announcement), and one on a route relayed from a route-server client to another. Ze has no confederation setting, so a peer in another member AS counts as eBGP. |
| Origin Validation State extended community (`0x43/0x00`) eBGP boundary | 8097 Section 2 | Dropped on receipt from an eBGP peer unless `session { accept-origin-validation-state true; }` is set (default `false`), and stripped on send to an eBGP peer unless `session { send-origin-validation-state true; }` is set (default `false`). iBGP sessions accept and send the community without a setting. |
| A modification that cannot be applied suppresses the route | none | The route is withheld from that destination rather than forwarded unmodified. Counted on `ze_bgp_update_modify_failed_total{reason}`. |

<!-- source: internal/component/bgp/reactor/forward_local_pref.go -- localPrefAllowedTo, applyFactsLocalPref -->
<!-- source: internal/component/bgp/reactor/forward_med.go -- medPropagationAllowedTo, applyFactsMED -->
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- egressNextHopIsPeerOwn, originatedNextHopIsPeerOwn, egressNextHopIsLinkLocalOnly -->
<!-- source: internal/component/bgp/reactor/link_scope.go -- sameLinkLayerSegment -->
<!-- source: internal/component/bgp/reactor/link_scope.go -- linkScope.linkLocalNextHop, linkScope.thirdPartyLinkLocal -->
<!-- source: internal/component/bgp/message/rfc7606_linklocal.go -- validateLinkLocalNextHopPair -->
<!-- source: internal/component/bgp/reactor/peer.go -- linkLocalOnlyNextHopPermitted -->
<!-- source: internal/component/bgp/plugins/rib/rib_self_nexthop.go -- refreshSelfNextHopsLocked, isSelfNextHop, setRouterAddresses -->
<!-- source: internal/component/bgp/reactor/local_addresses.go -- announceLocalAddresses, routerAddresses -->
<!-- source: internal/component/bgp/reactor/forward_build.go -- planAttr, buildModifiedPayload -->
<!-- source: internal/component/bgp/reactor/forward_modify_failure.go -- modifyFailure -->
<!-- source: internal/component/bgp/reactor/session_rfc9774.go -- transmittedPathHoldsSet, writeUpdateAsWithdrawal -->
<!-- source: internal/component/bgp/message/rfc9774.go -- ASPathSetSegment, asPathSetVerdict -->
<!-- source: internal/component/bgp/message/rfc9234.go -- validateOTCAttr -->
<!-- source: internal/component/bgp/config/statement_checks.go -- checkExportStatementMEDDelete -->
<!-- source: internal/component/bgp/policychain/statement_ops.go -- parseStatementDelBlock -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- accept-origin-validation-state, send-origin-validation-state -->
<!-- source: internal/component/bgp/reactor/session_validation.go -- firstASPeer, firstASPathMismatch -->

### Opt-in pre-policy Adj-RIB-In retention (`pre-policy-rib`)

`bgp { pre-policy-rib { ... } }` retains an independent copy of original routes
received from listed peers and address families before inbound import policy
modifies or rejects them. The shared pool bounds total retained paths
(`maximum-paths`, range 1..262144, default 32768) and wire bytes
(`maximum-wire-bytes`, range 1024..268435456, default 33554432). Pre-policy
copies never install routes into Loc-RIB or advertise routes to peers. Inspect
retained paths with `show rib bgp | pre-policy`, using `| limit peer` (any
peer selector), `| limit asn`, `| limit family`, or `| limit exact` pipes.

<!-- source: internal/component/bgp/plugins/adj_rib_in/yang/ze-bgp-adj-rib-in-conf.yang -- pre-policy-rib -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/pre_policy_view.go -- show -->

### Per-family peer overview and bulk session resets

`show bgp peer | limit family <afi/safi>` lists sessions configured for one registered
address family, including sessions that are down or have not negotiated that
family.

`request bgp reset` provides explicitly scoped bulk resets and refreshes with
per-peer results:

- `request bgp reset all`: hard Administrative Reset of every current BGP session.
- `request bgp reset external <afi> <safi>`: hard reset of eBGP peers configured for that family.
- `request bgp reset peer-group hard <group> <afi> <safi>`: hard reset of group members configured for that family.
- `request bgp reset peer-group soft in|out|both <group> <afi> <safi>`: soft Route Refresh or outbound replay for established group members that negotiated that family.

<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpOverview, parseLimitFamilies -->
<!-- source: internal/component/bgp/plugins/cmd/peer/yang/ze-bgp-reset-cmd.yang -- request bgp reset -->

### Excluded by design: BGP route-flap dampening (RFC 2439)

Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support and
vendor parity commands that depend on flap-history suppression. See
[BGP Reactions to Interface Address Changes](https://github.com/ze-software/ze/blob/main/docs/architecture/bgp/interface-event-reactions.md#bgp-route-flap-dampening)
for the design decision and references.

<!-- source: docs/architecture/bgp/interface-event-reactions.md -- BGP route-flap dampening -->

### Unrecognized NLRI types in a typed family

RFC 7606 Section 5.4 requires a speaker advertising a typed address family to
discard routes carrying an NLRI type it does not implement, "unless the relevant
specification for that address family specifies otherwise". The ruling is
registered per family by the plugin that owns the family, so compiling that
plugin out removes both the advertisement and the obligation.

| Family | Ruling |
|--------|--------|
| `l2vpn/evpn` | Discard an unrecognized route type |
| `ipv4/mvpn`, `ipv6/mvpn` | Discard an unrecognized route type (RFC 6514 Section 4 framing) |
| `ipv4/mup`, `ipv6/mup` | Discard an unrecognized route type (draft-ietf-bess-mup-safi Section 3.1 framing). Treat a malformed route of an implemented type as withdrawn (Section 3.1.3.1). Treat a Direct Segment Discovery (Section 3.3.6) or Interwork Segment Discovery (Section 3.3.3) route announced with no Prefix-SID attribute, or whose next hop / ISD Address disagrees with the IS-IS SRv6 locator originator, as withdrawn |
| `bgp-ls/bgp-ls`, `bgp-ls/bgp-ls-vpn` | No discard. RFC 9552 Section 5.2 requires an unknown Link-State NLRI type to be preserved and propagated |
| Every other family | No discard. A family nobody has ruled on discards nothing |

Every recognizer answers about the route TYPE. A family whose specification
answers a malformed body with treat-as-withdraw also judges the body: BGP-MUP
runs every check its decoder makes (draft-ietf-bess-mup-safi Sections 3.1.1 to
3.1.5), so a T1ST whose mandatory fields overrun its Length, whose TLV area is
one octet, or whose TLV overruns the NLRI leaves the announcement and becomes a
withdrawal. The withdrawal joins the same UPDATE as an MP_UNREACH_NLRI, or rides
its own withdraw-only UPDATE when that UPDATE already carries one (RFC 7606
Section 3(g) allows one per UPDATE). Its siblings are kept byte for byte and the
session stays up. A malformed route whose route key cannot form is discarded
instead, because no withdrawal can name it. Both are logged at debug with the
NLRI bytes and counted in `ze_bgp_update_nlri_malformed_total`
(`docs/guide/monitoring.md`).

The withdrawal never carries the malformed bytes. A receiver decodes every field
of a withdrawn NLRI, so for a family whose recognizer judges the body
(`nlritype.RegisterBodyRecognizer`) each peer keeps the last well-formed
generation it announced for each route key, and the withdrawal of a malformed
route names that generation. When no generation is held, the peer never
installed the route and nothing is relayed for it. The same rule applies to a
malformed or unkeyable NLRI a peer sends in an MP_UNREACH_NLRI. FRR and BIRD
build their withdrawals the same way, from the route they hold.

A held generation can be longer than the malformed NLRI it replaces, so the
replacements join the UPDATE only while it carries no other MP_UNREACH_NLRI and
still fits the session's message limit; otherwise they leave in withdraw-only
UPDATEs sized to that limit. The hold lives as long as the routes it mirrors
(RFC 4724 Section 4.2): it survives a reconnect that negotiates Graceful
Restart, is emptied by one that does not, and an End-of-RIB drops the
generations of its family the new session did not announce again.

A family can also register an UPDATE-level check beside its recognizer, for a
rule that judges a route by the UPDATE carrying it. `nlritype.UpdateAttrs`
exposes the post-discard attribute raw values (`RawValue`), the `MP_REACH_NLRI`
next hop (`MPReachNextHop`), and the peer address (`Peer`) to the check. BGP-MUP
registers one for draft-ietf-bess-mup-safi Sections 3.3.3 (Interwork Segment
Discovery) and 3.3.6 (Direct Segment Discovery): an ISD or DSD route in an
MP_REACH_NLRI whose UPDATE carries no Prefix-SID attribute is withdrawn the same
way, and the other routes of the UPDATE are kept. A Prefix-SID that RFC 7606
attribute-discard removes counts as absent, so an ISD or DSD route from an EBGP
peer not configured with `accept-srv6-prefix-sid true` (RFC 8669 Section 4) is
withdrawn too. When a Prefix-SID is present, BGP-MUP extracts its first SRv6
Service SID and resolves the locator originator from the read-locked in-daemon
IGP locator-originator index (`internal/core/locatororigin`, fed by IS-IS over
`locator-origin:snapshot`): a proven mismatch against the DSD `MP_REACH_NLRI`
next hop (Section 3.3.6) or the ISD NLRI Address field (Section 3.3.3, ignoring
the `MP_REACH_NLRI` next hop) treats that route as withdrawn and raises
`doctor-bgp-mup-locator-mismatch`, whereas an unresolved locator (no active IGP
source, no covering locator, anycast, re-advertised without Source Router ID, or
undecoded TLV 237) keeps the route unverified and warns with
`doctor-bgp-mup-locator-unresolved` (`ze show isis database`).

When the length fields do not agree with the section the NLRI boundaries are
unknowable, so no decision is made rather than one being guessed, and RFC 7606
Section 5.3 resets the session.

After `RetainUpdate` removes any discarded types, `typedNLRIEdit` runs a
zero-allocation keyability check via `nlrisplit.RegisteredReceiveKey` for all
typed and labeled families (skipping plain IPv4/IPv6 unicast and multicast, which
`ValidateUpdateRFC7606Peer` already checks). If any route lacks a valid family
key—including an EVPN route with invalid inner MAC, IP, or prefix lengths, an
over-long labeled/VPN prefix, or a VPLS NLRI whose body length is not 17
octets—Ze immediately resets only that peer's session with `NOTIFICATION 3/9`,
logs an `RFC 7606 session-reset` warning naming `peer`, `family`, `reason`, and
`route-hex`, and captures both the UPDATE and offending route octets via
`badpacket.RecordWithRouteInInstance`. Sibling peers, the RIB, and forwarding
workers stay isolated and never receive the unkeyable route. Proven end-to-end by
`test/plugin/bgp-malformed-key-isolates-peers.ci` and against GoBGP by
`bgp-nlri-malformed-key-reset-gobgp`.

<!-- source: internal/core/bgp/nlri/nlritype/nlritype.go -- Register, Retain, RegisterBodyRecognizer, JudgesBody -->
<!-- source: internal/core/bgp/nlri/nlrisplit/prefix_key.go -- RegisteredReceiveKey, keyLabeled4, keyLabeled6, keyVPN4, keyVPN6 -->
<!-- source: internal/core/bgp/nlri/nlrisplit/evpn_key.go -- keyEVPN -->
<!-- source: internal/core/bgp/nlri/nlrisplit/vpls_key.go -- keyVPLS -->
<!-- source: internal/component/bgp/plugins/nlri/evpn/register.go -- EVPN recognizer -->
<!-- source: internal/component/bgp/plugins/nlri/mvpn/register.go -- MCAST-VPN recognizer -->
<!-- source: internal/component/bgp/plugins/nlri/mup/register.go -- MUP recognizer -->
<!-- source: internal/component/bgp/plugins/nlri/mup/rfc7606.go -- recognizerFor, updateCheckFor, checkSegmentDiscovery, checkDSDOriginator, checkISDOriginator -->
<!-- source: internal/core/locatororigin/index.go -- Resolve -->
<!-- source: internal/core/bgp/nlri/nlritype/update_check.go -- RegisterUpdateCheck, UpdateAttrs -->
<!-- source: internal/component/bgp/reactor/session_validation_nlritype.go -- applyTypedNLRIDiscard, typedNLRIUpdateAttrs, typedNLRIEdit, validateNLRIKeys -->
<!-- source: internal/component/bgp/reactor/session_validation_nlritype_held.go -- typedNLRIHold, typedNLRIWithdrawable, typedNLRIWithdrawBodies, typedNLRIHeldRoutes -->
<!-- source: internal/component/bgp/reactor/session_validation.go -- rfc7606ResetNotificationWithRoute -->
<!-- source: internal/core/badpacket/badpacket.go -- RecordWithRouteInInstance -->

### RFC 7911 Path Identifier regeneration

RFC 7911 Section 2 requires a speaker that re-advertises a route to generate its
own Path Identifier, assigned so that (prefix, identifier) uniquely names a path
advertised to a neighbor. Both forward rails do that instead of relaying the
identifier the source chose.

The key is the path at ingress, and how much of the path it holds follows what
the source framed. A source that negotiated no ADD-PATH names a path by its
prefix alone and sends every one of them under identifier 0, so ze holds one
identifier for that source's whole session. A source that negotiated ADD-PATH
names a path by (prefix, identifier), so ze holds one entry per family, received
identifier and prefix. A withdrawn route carries no path attributes, so an
attribute-derived identifier could not be recomputed when the path leaves; the
ingress key can. The same key makes a re-announcement with changed attributes
replace rather than duplicate.

An identifier of the first kind is released only when the peer is removed. One of
the second kind is released when ze has relayed that pair's withdraw, at the
point the recent-update cache evicts the UPDATE that carried it. Neither is
released at session down, so a reconnecting peer re-announces under the
identifiers its destinations already hold. A received zero is accepted like any
other value, because RFC 7911 Section 3 reserves none. Ze never mints zero: it
keeps 0 for a forwarded withdrawal that has no mapping.

Regeneration runs whenever either side of the forward frames identifiers. A
session where neither side negotiated ADD-PATH keeps its zero-copy forward.

<!-- source: internal/component/bgp/reactor/forward_path_id.go -- fwdPathIDs, fwdPathIDTable.generatePath, fwdPathIDTable.mintLocked, fwdReleaseWithdrawnPathIDs -->

### Protocol event capture and replay

A peer writes every message it receives to a bounded JSONL file, together with
the config operations applied while the capture runs. `le test replay <file>`
feeds the file back through the same read path with an injected clock.

The tee sits on the complete wire message in both read paths, before message
processing. RFC 7606 enforcement rewrites attributes and synthesizes
withdrawals, and the family and prefix-limit checks can return before anything
is dispatched, so the plugin message-observer hook cannot see what a bug capture
needs.

Off by default. The tee costs one nil comparison and no allocation per received
message. Config payloads pass a redactor, and TCP-MD5 keys never appear on the
wire, so the file holds routing data and no local secret. `ze doctor` reports
whether an enabled peer's capture directory is usable
(`doctor-bgp-capture-directory`).

```bash
le test replay [--json] [--local-as N] [--peer-as N] [--router-id N] <capture-file|->
```

<!-- source: internal/core/capture/writer.go -- Writer -->
<!-- source: internal/component/bgp/reactor/capture_replay.go -- the session tee and the replay driver -->
<!-- source: internal/test/cli/cmd_replay.go -- CmdReplay -->
<!-- source: internal/component/bgp/config/doctor_checks.go -- doctorCheckBGPCaptureDirectory, capture directory readiness -->

### Path Attributes

| Attribute | Code | JSON Key | Description |
|-----------|------|----------|-------------|
| ORIGIN | 1 | `origin` | igp / egp / incomplete |
| AS_PATH | 2 | `as-path` | AS path segments |
| NEXT_HOP | 3 | `next-hop` | Next hop IP address |
| MED | 4 | `med` | Multi-Exit Discriminator. A configured `med 0` is sent as 0; a route that configures no `med` carries none |
| LOCAL_PREF | 5 | `local-preference` | Local preference, sent to iBGP peers only. A configured `local-preference 0` is sent as 0; a route that configures none carries 100 |
| ATOMIC_AGGREGATE | 6 | `atomic-aggregate` | Atomic aggregate flag |
| AGGREGATOR | 7 | `aggregator` | Aggregator ASN:IP |
| COMMUNITY | 8 | `community` | Standard communities |
| ORIGINATOR_ID | 9 | `originator-id` | Route reflector originator |
| CLUSTER_LIST | 10 | `cluster-list` | Route reflector cluster list |
| MP_REACH_NLRI | 14 | none | Multiprotocol reachable NLRI |
| MP_UNREACH_NLRI | 15 | none | Multiprotocol unreachable NLRI |
| EXTENDED_COMMUNITY | 16 | `extended-community` | Extended communities |
| LARGE_COMMUNITY | 32 | `large-community` | Large communities (RFC 8092) |
| PREFIX_SID | 40 | `prefix-sid` | Segment Routing prefix SID |

<!-- source: internal/core/bgp/attribute/attribute.go -- attribute code constants -->
<!-- source: internal/component/bgp/message/update_build.go -- appendMED, appendLocalPref -->
<!-- source: internal/core/bgp/attribute/origin.go -- ORIGIN -->
<!-- source: internal/core/bgp/attribute/aspath.go -- AS_PATH -->
<!-- source: internal/core/bgp/attribute/community.go -- Communities, ExtendedCommunities, LargeCommunities -->
