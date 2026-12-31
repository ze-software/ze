# UPDATE Message Building Architecture

## TL;DR (Read This First)

| Concept | Description |
|---------|-------------|
| **Three Paths** | Receive (zero-copy ingest) → Forward (reflection) → Build (origination) |
| **Receive Path** | conn.Read → WireUpdate(owns buffer) → API/Cache (zero-copy) |
| **Build Path** | Config → *Params → UpdateBuilder.Build*() → Update{[]byte} |
| **Forward Path** | WireUpdate{payload, sourceCtxID} → one built body per destination ContextID |
| **Key Insight** | Zero-copy from read buffer to API; high-volume forwarding uses wire cache |

**When to read full doc:** Understanding message building, *Params design, FlowSpec differences.

---

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| A direct-rail withdrawal inspects the slot under `adjOut.mu`: when another direct participant's route survives it re-announces the survivor; when the last direct route held a slot that displaced or held back a RIB selection (`directHeld && displacedRIB`), `writeWithdrawNLRIBatch` clears both marks and calls prefix-restricted `refresh-selected` to hand the prefix back, writing the held-back withdrawal immediately whenever `refresh-selected` fails or returns without installing a replacement; when the RIB holds the slot and no direct route does (`!directHeld && selection != nil`), the withdrawal is held back, counted in `adjRIBOut.heldForRIB`, logged at Info, and returned as `route.ErrWithdrawHeldForRIB` (separate from `route.ErrWithdrawWithheld`). | internal/component/bgp/reactor/session_ownership.go adjOutWrite.allow, internal/component/bgp/reactor/reactor_api_batch.go writeWithdrawNLRIBatch, internal/component/bgp/reactor/reactor_api_batch.go partitionDirectWithdrawals, internal/component/bgp/reactor/reactor_api_batch.go handBackDisplacedPrefixes | verified: implemented and traced through `adjOutWrite.allow`, `writeWithdrawNLRIBatch`, `partitionDirectWithdrawals`, and `handBackDisplacedPrefixes` | 2026-12-06 |
| This row covers three of the announcements `adjOutWrite.allow` admits — a selecting process's, a direct one, and a plugin's peer-up replay. A direct announcement (`isDirectOriginWrite`, including the reactor's own session-up replay of `directOriginTable`) takes the slot regardless of prior holder, sets `directHeld`, and records `displacedRIB` if it displaced a selected route; `holdsLocal` yields when a direct write takes a non-direct-held slot even with identical bytes. A selecting process's announcement (`adjOutSelected`) while `directHeld` is set is held back without wire output or sent event, records `displacedRIB`, and returns `rpc.SelectedHeldBack`; a RIB withdrawal or export-policy denial clears `displacedRIB` via `clearDisplacedForSelected` without wire output. A plugin's peer-up replay (`adjOutInitial`) is still refused a populated slot. | internal/component/bgp/reactor/session_ownership.go adjOutWrite.allow, internal/component/bgp/reactor/session_ownership.go isDirectOriginWrite, internal/component/bgp/reactor/session_ownership_walk.go recordNLRI, internal/component/bgp/reactor/selected_flush.go writeSelected, internal/component/bgp/reactor/selected_flush.go retireSelected, internal/component/bgp/reactor/selected_output.go setDisplacedRIB, internal/component/bgp/reactor/selected_output.go clearDisplacedForSelected | verified: implemented and traced across `allow`, `holdsLocal`, `recordNLRI`, `writeSelected`, `retireSelected`, and `clearDisplacedForSelected` | 2026-12-06 |
| For a peer whose compiled bus filter sets `rib from disable`, `Session.handleRouteRefresh` answers a normal ROUTE-REFRESH directly through `Reactor.ResendDirectAndConfiguredForPeer`, and `clear bgp rib out` reaches the same helper via `ResendRIBFromDisabledPeers`. When Enhanced Route Refresh is negotiated, the reactor brackets configured static, default-originate, and standing direct routes with BoRR and EoRR via `Session.sendEngineRefreshMarker` under the engine-owned `engineRefreshHolder`, which no plugin can overwrite or close. For all other peers, `bgp-rib` still answers via `SelectRefresh` or `SendBoundRefresh`. | internal/component/bgp/reactor/session_handlers.go handleRouteRefresh, internal/component/bgp/reactor/reactor_rib_refresh.go ResendDirectAndConfiguredForPeer, internal/component/bgp/reactor/reactor_rib_refresh.go ResendRIBFromDisabledPeers, internal/component/bgp/reactor/selected_refresh.go sendEngineRefreshMarker, internal/component/bgp/reactor/selected_refresh_owner.go engineRefreshHolder | verified: implemented across `handleRouteRefresh`, `ResendDirectAndConfiguredForPeer`, `ResendRIBFromDisabledPeers`, `sendEngineRefreshMarker`, and `engineRefreshHolder` | 2026-12-06 |
| Before the repair, Ze sent byte-identical UPDATEs when a selected local IPv4 unicast or IPv4 FlowSpec announcement was repeated on the same session. | internal/component/bgp/reactor/session_ownership.go adjOutWrite.allow, internal/component/bgp/reactor/selected_origin_writer_test.go selectedOriginFixture.issue, 4619064bf576 | verified: issued two receipts for identical unicast input and compared the socket bodies. For both repeated FlowSpec rules the writer trace showed selected local authority, an existing slot, identical native NLRI, no replay and no attribute signature comparison. | 2026-11-30 |
| FRR 10.7.1 enables outbound duplicate suppression by default. An unchanged active local static path is ignored, and the outbound comparison checks labels and accepts matching attributes from either the advertised path or a queued advertisement. | https://github.com/FRRouting/frr f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1 doc/user/bgp.rst suppress-duplicates, https://github.com/FRRouting/frr f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1 bgpd/bgp_route.c bgp_static_update, https://github.com/FRRouting/frr f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1 bgpd/bgp_updgrp_adv.c bgp_adj_out_set_subgroup | verified: read the documented default, the identical active static-path return and the update subgroup’s duplicate check | 2026-11-30 |
| FRR 10.7.1 forces readvertisement for the negotiated family when it receives a normal ROUTE-REFRESH. Its ordinary outbound duplicate comparison exempts those forced updates. | https://github.com/FRRouting/frr f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1 bgpd/bgp_packet.c bgp_route_refresh_receive, https://github.com/FRRouting/frr f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1 bgpd/bgp_updgrp_adv.c bgp_adj_out_set_subgroup | verified: traced the received normal request to the forced announcement and checked the forced-update exception in the subgroup comparison | 2026-11-30 |
| On an established IPv4 unicast neighbor with inbound soft reconfiguration disabled, FRR 10.7.1 sends a normal ROUTE-REFRESH for that family on an inbound soft clear if the neighbor advertised route refresh capability. | https://github.com/FRRouting/frr f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1 bgpd/bgp_vty.c soft in, https://github.com/FRRouting/frr f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1 bgpd/bgpd.c peer_clear_soft, https://github.com/FRRouting/frr f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1 bgpd/bgp_route.c bgp_soft_reconfig_in, https://github.com/FRRouting/frr f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1 bgpd/bgp_packet.c bgp_route_refresh_send | verified: traced the command through the established-session and family checks, the disabled local reconfiguration branch, the received capability check, and the normal refresh packet queued for writing | 2026-11-30 |
| FRR 10.7.1 advertises both Route Refresh (code 2) and Enhanced Route Refresh (code 70) in its capability-bearing OPEN. | https://github.com/FRRouting/frr f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1 bgpd/bgp_open.c bgp_open_capability | verified: checked both capability codes and the corresponding advertised capability flags | 2026-11-30 |
| FRR 10.7.1 ignores a BoRR received before the family’s End-of-RIB when the peer advertised Graceful Restart. An accepted BoRR marks that family’s routes stale and starts the stale-path timer. An EoRR requires a pending BoRR, stops the timer and clears the remaining stale routes only when peer NSF is active. | https://github.com/FRRouting/frr f8c0b08dcb0c78f9e42b9b86ae70b049e4e617c1 bgpd/bgp_packet.c bgp_route_refresh_receive | verified: traced the Graceful Restart and End-of-RIB guard, the BoRR call to bgp_set_stale_route, and the pending-BoRR, timer and peer NSF checks governing bgp_clear_stale_route on EoRR | 2026-11-30 |
| BIRD 3.4.0 recognizes an ordinary repeat by its route attributes, source and filter state. An unchanged route returns from recalculation before export. | https://gitlab.nic.cz/labs/bird c3669497e3949b942d86d07e343092cc439b4659 nest/rt-table.c rte_same, https://gitlab.nic.cz/labs/bird c3669497e3949b942d86d07e343092cc439b4659 nest/rt-table.c rte_recalculate | verified: read the equality predicate and the return on an unchanged ordinary route | 2026-11-30 |
| BIRD 3.4.0 handles an incoming route refresh for a particular channel by resending its stored outbound routes or requesting an export refeed. | https://gitlab.nic.cz/labs/bird c3669497e3949b942d86d07e343092cc439b4659 proto/bgp/packets.c bgp_rx_route_refresh, https://gitlab.nic.cz/labs/bird c3669497e3949b942d86d07e343092cc439b4659 proto/bgp/bgp.c bgp_begin_route_refresh | verified: followed refresh reception to the selected channel and its two replay paths | 2026-11-30 |

## Three Paths for UPDATE Messages

### Path 0: Receive Path (Zero-Copy Ingest)

For incoming messages from peers (applies to ALL message types):

```
buf := s.getReadBuffer()  ← Get from appropriate pool (4K/64K)
       ↓
conn.Read(buf)            ← Read directly into pool buffer
       ↓
err, kept := processMessage(buf)  ← Callback returns kept=true if caching
       ↓
if !kept: s.returnReadBuffer(buf) ← Return only if not cached
```

**Buffer pools (size-appropriate):**
`bufMuxStd` and `bufMuxExt` are block-backed multiplexers with a shared byte
budget, not `sync.Pool` instances. Read ownership travels as a `BufHandle`;
`returnReadBuffer` returns pooled handles to the size-appropriate multiplexer
and ignores non-pool handles.

**Files involved:**
- `internal/component/bgp/reactor/session.go` - `Session`, read multiplexers, and `returnReadBuffer()`
- `internal/component/bgp/wireu/wire_update.go` - `WireUpdate` struct with derived accessors
- `internal/component/bgp/reactor/reactor.go` - `notifyMessageReceiver()` takes buf ownership when caching
- `internal/component/bgp/reactor/recent_cache.go` - Returns buf to pool on eviction
<!-- source: internal/component/bgp/reactor/session.go -- Session, getReadBuffer, returnReadBuffer -->
<!-- source: internal/component/bgp/wireu/wire_update.go -- WireUpdate struct -->
<!-- source: internal/component/bgp/reactor/recent_cache.go -- RecentUpdateCache -->

**Key types:**
```go
// internal/component/bgp/wireu/wire_update.go
type WireUpdate struct {
    payload     []byte           // UPDATE body (slice into pool buffer)
    sourceCtxID bgpctx.ContextID
}

// internal/component/bgp/reactor/received_update.go
type ReceivedUpdate struct {
    WireUpdate   *api.WireUpdate  // Slices into poolBuf
    poolBuf      []byte           // Returned to pool on eviction
    SourcePeerIP netip.Addr       // Peer that sent this UPDATE
    ReceivedAt   time.Time        // When received
}

// Derived accessors (zero-copy slices)
// Return (nil, nil) for valid empty, (nil, error) for malformed
func (u *WireUpdate) Withdrawn() ([]byte, error)
func (u *WireUpdate) Attrs() (*AttributesWire, error)
func (u *WireUpdate) NLRI() ([]byte, error)
func (u *WireUpdate) MPReach() (MPReachWire, error)   // nil,nil if attr not present; error if under 5 octets or the next hop overruns it
func (u *WireUpdate) MPUnreach() (MPUnreachWire, error) // nil,nil if attr not present
```
<!-- source: internal/component/bgp/reactor/received_update.go -- ReceivedUpdate struct -->

**Buffer lifecycle (ownership transfer):**
1. Session gets buffer from appropriate pool (`getReadBuffer()`)
2. Session reads message into buffer
3. For UPDATE: creates `WireUpdate` from slice (no copy)
4. **Callback executes FIRST** (buffer always valid during callback)
5. Then cache `Add()` - returns `kept=true` if caching
6. If cached: cache owns buf
7. If not cached: session returns buffer to pool immediately

**Cache API:**
- `Add(update)` - cache takes ownership, returns buf to pool if full/rejected
- `Take(id)` - removes entry, transfers ownership to caller
- `Contains(id)` - check existence without taking ownership
- `Delete(id)` - remove and return buffer to pool
- `ReceivedUpdate.Release()` - caller returns buffer after `Take()`

**Critical ordering:** Callback before cache ensures buffer is valid during callback.
Cache `Take()` prevents use-after-free by transferring ownership.

### Path 1: Build Path (Local Origination)

For routes originating from config or API:

```
Config/API → Domain Object → *Params → UpdateBuilder.Build*() → Update
     │              │              │               │              │
     │              │              │               │              └── Contains raw []byte
     │              │              │               └── Packs to wire format
     │              │              └── Typed struct (UnicastParams, PluginParams, etc.)
     │              └── PluginRoute, StaticRoute, etc.
     └── YAML config, CLI commands
```

The MP_REACH exotic families (MUP, VPLS, MVPN, FlowSpec, SR-Policy) all share one
generic path: the family plugin's config-route parser pre-builds the NLRI and the
family-specific path attributes, which flow through `reactor.PluginRoute` →
`message.PluginParams` → `UpdateBuilder.BuildPlugin()`. There is no per-family
`Build*()` in the message package for these families (see plugin-self-containment).

The generic attributes of the update block never pass through the plugin. The
central dispatcher (`bgpconfig.buildConfigRouteRequest`) encodes them once, for
every family, with the attribute types `BuildUnicast` appends for a static
route: ORIGIN, MED, ATOMIC_AGGREGATE, COMMUNITIES (sorted), ORIGINATOR_ID,
CLUSTER_LIST, IPv6 extended communities, Prefix-SID, LARGE_COMMUNITIES, AIGP and
the generic `attribute [ code flags value ]`. AS_PATH, LOCAL_PREF and
AGGREGATOR depend on the session, so they stay typed until `BuildPlugin`, which
builds AGGREGATOR with `appendAggregator` as `BuildUnicast` does. The plugin
receives only the NLRI tokens, the next hop and the extended communities, which
a family reads as input (FlowSpec actions, EVPN's merged set). The load refuses
a route whose plugin does not emit configured extended communities, an
attribute both halves wrote (RFC 4271 Section 6.3), and a generic AS_PATH
holding a set (RFC 9774 Section 3), so no configured attribute is lost in
silence. The session writer removes AIGP where AIGP_SESSION is disabled (RFC
7311 Section 3.3), for these routes as for static ones.
<!-- source: internal/component/bgp/config/bgp_routes_plugin.go -- buildConfigRouteRequest, genericPluginRouteAttrs, pluginRouteFromRegistry -->
<!-- test: internal/component/bgp/config/bgp_routes_plugin_test.go TestPluginRouteCarriesGenericAttributes -->
<!-- test: internal/component/bgp/config/bgp_routes_plugin_test.go TestPluginRouteRefusesWhatItCannotSend -->
<!-- test: test/encode/flow-generic-attributes.ci -->

EVPN config routes take the same path. The pre-built NLRI carries no ADD-PATH
Path Identifier, because ADD-PATH is negotiated per session and per family.
`BuildPlugin` copies `PluginParams.NLRI` verbatim and cannot tell where one NLRI
ends, so the producer frames each NLRI with `message.PluginNLRI` (RFC 7911
Section 3) when the session has ADD-PATH send for the family: the reactor
rail (`sendPluginRoutesVia`, each member of a grouped UPDATE included) and the
`ze bgp encode -i` encoders. The identifier is the route's configured
`path-information`, 0 when none is set, as for a static route; routes with
different identifiers never share a grouped UPDATE.
<!-- source: internal/component/bgp/message/update_build_plugin.go -- PluginNLRI -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- sendPluginRoutesVia, sendPluginRouteGroup, pluginRouteGroupKey -->
<!-- test: internal/component/bgp/reactor/plugin_route_addpath_test.go TestPluginRouteAddPathWritesPathID -->
<!-- test: internal/component/bgp/reactor/plugin_route_addpath_test.go TestPluginRouteGroupSplitsOnPathID -->
<!-- test: test/plugin/update-text-sr-policy-addpath.ci -->
<!-- test: test/encode/addpath-srpolicy-pathid.ci -->

**Files involved:**
- `internal/component/bgp/reactor/peer_settings.go` - Domain objects (PluginRoute, StaticRoute, etc.)
- `internal/component/bgp/reactor/peer_static_routes.go` - Conversion functions (toPluginParams, etc.)
- `internal/component/bgp/message/update_build.go` - UpdateBuilder, *Params structs, Build*() methods
- `internal/component/bgp/message/update_build_plugin.go` - BuildPlugin + PluginParams (generic exotic-family path)
<!-- source: internal/component/bgp/reactor/peer_settings.go -- PluginRoute, StaticRoute -->
<!-- source: internal/component/bgp/reactor/peer_static_routes.go -- toPluginParams -->
<!-- source: internal/component/bgp/message/update_build_plugin.go -- BuildPlugin, PluginParams -->

SR Policy preserves a native four-octet IPv4 next hop under either NLRI AFI.
Its configured-route parser and command encoder do not enable the generic
IPv4-mapped conversion used by MUP. RFC 9830 Section 2.1 gives SR Policy its own
next-hop family contract; an IPv6 field still requires a global IPv6 address,
optionally followed by link-local, without RFC 8950 capability 5 gating.
<!-- source: internal/component/bgp/plugins/nlri/srpolicy/config.go -- parseConfigRoute -->
<!-- source: internal/component/bgp/plugins/nlri/srpolicy/encode.go -- EncodeRoute -->
<!-- test: internal/component/bgp/plugins/nlri/srpolicy/rfc2545_next_hop_wire_test.go TestSRPolicyConfigNextHopWire -->
<!-- test: internal/component/bgp/plugins/nlri/srpolicy/rfc2545_next_hop_wire_test.go TestSRPolicyEncodeNextHopWire -->

The single-route IPv6 announce writer uses the shared family/field admission.
It refuses loopback, unspecified, multicast, native four-octet and unset inputs
with `ErrNextHopUnencodable`, before writing any bytes. This legacy direct rail
also refuses standalone link-local input: it has no capability-77 permission
input. A valid global address can carry its optional link-local second address;
an explicit mapped address is admitted only as a single sixteen-octet field.
These checks belong to `announceNextHopOctets`, shared by diagnosis and encoding,
so bypassing the caller's validation cannot write a malformed announcement.
<!-- source: internal/component/bgp/reactor/reactor_wire.go -- announceNextHopOctets -->
<!-- test: internal/component/bgp/reactor/rfc2545_announce_nexthop_guard_test.go TestSendAnnounceRefusesUnusableIPv6NextHop -->
The announce and default-originate scope fixtures use an explicitly configured
speaker-owned unicast IPv6 address and connected-prefix snapshot, not the
loopback address as an advertised global next hop.
<!-- test: internal/component/bgp/reactor/rfc2545_peer_send_test.go TestSendAnnounceAppendsLinkLocalWhenSection3Holds -->
<!-- test: internal/component/bgp/reactor/peer_initial_sync_test.go TestDefaultOriginateAppendsLinkLocalWhenSection3Holds -->

The shared `attribute.MPNextHopProfile` declares field widths, IPv6 address
roles, RD framing, mapped-address exceptions and RFC 8950 capability scope.
The LS plugin registers its own plain and VPN profiles from `init()`.
The engine has no LS-specific framing branch.
<!-- source: internal/core/bgp/attribute/mpnlri.go -- MPNextHopProfile -->
<!-- source: internal/component/bgp/plugins/nlri/ls/register.go -- init -->

`BuildPlugin` selects the actual address once. It uses the profile's default
conversion and the caller's `MapV4NextHop` request with `IsIPv6`.
It validates that selected value and passes it unchanged to the shared buffer
writer.
<!-- source: internal/core/bgp/attribute/mpnexthop.go -- NextHopProfile.SelectAddress -->
<!-- source: internal/component/bgp/message/update_build_plugin.go -- BuildPlugin, buildMPReachPlugin -->

MUP retains its explicit mapped request even where no profile is registered.
SR Policy retains native IPv4. The typed attribute and VPN builder use the same
framing operations.
<!-- source: internal/component/bgp/message/update_build_plugin.go -- BuildPlugin -->
<!-- source: internal/core/bgp/attribute/mpnexthop.go -- NextHopProfile.WriteNextHops -->
<!-- source: internal/component/bgp/message/update_build_vpn.go -- buildMPReachVPN -->

`ValidNextHopLens` derives its answer from that declaration. Native IPv6
unicast, multicast and labeled fields use 16/32 octets. Their plain IPv4
counterparts also admit four octets, and IPv6 fields require the exact negotiated
capability 5 pair. Both SR Policy AFIs admit 4/16/32 octets without capability 5.
An ordinary IPv6 global slot refuses unset, unspecified, loopback and multicast
addresses; its optional second address must be link-local. RFC 8950 Section 1
also recognizes a single sixteen-octet IPv4-mapped field for IPv6 unicast,
multicast and labeled NLRI. Explicit mapped input is retained without a reverse
capability 5 tuple; native four-octet input and mapped-plus-link-local pairs
remain invalid for those fields. This recognizes the existing control-plane
encoding, not 6PE transport, automatic IPv4 mapping, discovery, LSP installation
or entity adjacency.
VPN keeps its RD-bearing layout and RFC 4659 mapped interpretation; MVPN keeps
its independent IP next-hop family and FlowSpec its ignored zero-hop field.
Unknown and independently defined plugin profiles retain their own contracts.
Configured multicast, labeled and SR Policy builders use the same admission.
`BuildLabeledUnicast` and `BuildPlugin` return nil on refusal; callers must not
pack or send that result. Native IPv4 remains legal where its profile allows it.
Admission checks only serialized inputs: the unicast builder ignores an unused
link-local hint when the emitted next hop is not native IPv6.
<!-- source: internal/component/bgp/message/update_build.go -- BuildUnicast, checkUnicastNextHop -->

The INET NLRI `BuildUnicast` builds states whether it carries a Path
Identifier from the builder's ADD-PATH negotiation (`ub.AddPath`), never from
the value: a path-id of 0 is an identifier like any other.
<!-- source: internal/core/bgp/nlri/inet.go -- NewINET -->
<!-- source: internal/component/bgp/reactor/peer.go -- resolveNextHop, linkLocalOnlyNextHopRefused -->
<!-- test: internal/component/bgp/reactor/rfc2545_static_origination_test.go TestStaticOriginateIPv6NextHopAdmission -->
<!-- test: internal/component/bgp/reactor/mapped_plain_next_hop_test.go TestMappedPlainNextHopBuilder -->
<!-- test: internal/component/bgp/reactor/mapped_plain_next_hop_test.go TestMappedPlainNextHopOrigination -->
<!-- test: internal/component/bgp/reactor/mapped_plain_next_hop_test.go TestMappedPlainNextHopForwarding -->

The established batch API, queued initial-sync writer and named-commit service
also use this family/field admission before their direct MP_REACH construction.
The check follows the actual field, not a blanket NLRI-AFI restriction.
The batch API returns an encoding refusal, queued
initial synchronization still sends End-of-RIB, and named commits report
`AnnounceRefused` without counting the rejected route as announced. Named commits
retain the existing `attribute.ErrUnencodableNextHop` classification for an unset
address: presence validation runs before the additional address-role check.
The batch API's legacy inline IPv4 branch keeps its existing invalid-hint remedy:
it leaves the base NEXT_HOP untouched rather than contributing a malformed one.
That remedy does not apply to MP_REACH, whose emitted next-hop field must pass
the family/field check.
<!-- source: internal/core/bgp/attribute/mpnlri.go -- MPNextHopProfile, ValidNextHopLens -->
<!-- source: internal/component/bgp/message/update_build.go -- ValidateFamilyNextHop, ValidateMPNextHop -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- buildBatchAnnounceUpdate, commitToPeer -->
<!-- source: internal/component/bgp/reactor/peer_rib_routes.go -- buildRIBRouteUpdate -->
<!-- source: internal/component/bgp/rib/commit.go -- buildMPReachNLRI -->
<!-- test: internal/component/bgp/reactor/rfc2545_api_origination_test.go TestAPIBatchRefusesUnusableIPv6NextHop -->
<!-- test: internal/component/bgp/reactor/rfc2545_api_origination_test.go TestQueuedOriginateRefusesUnusableIPv6NextHop -->
<!-- test: internal/component/bgp/reactor/rfc2545_api_origination_test.go TestNamedCommitRefusesUnusableIPv6NextHop -->

The ordinary session writer repeats this shared check on the final next hop
**after** export-policy overrides. Admission checks the original field width
before normalized addresses: stripping a VPN RD cannot authorize that shape in
a plain field. The writer also rechecks the exact RFC 8950 capability 5 pair
and capability 77's standalone-link-local permission, including named commits
that do not use peer resolution. Capability 77 never licenses an invalid pair.
A refusal is route-scoped: initial-sync queues,
separate static groups and withdrawals, and originated forward-queue items
continue to independent usable siblings. The forward worker still flushes
accepted bytes, and API queue acceptance is not a claim of eventual delivery.
`SendRoutes` continues usable groups and retains accepted final-writer counts
beside a later refusal. Both input halves report actual announced and withdrawn
routes and UPDATEs after policy and splitting: an announcement-half refusal keeps
`AnnounceRefused`, a withdrawal send error keeps `SendFailed`, and a withdrawal
build refusal keeps `WithdrawRefused`. A complete earlier split message is counted
even when a later section cannot fit. `WithdrawNLRIBatch`, which a named commit
uses, instead sends a family in as many messages as it needs, and refuses only from
the first route that is too large for a message of its own. The batch API preserves final splitter
NLRI, attribute and MP-overhead encoding errors rather than replacing them with
a no-negotiated-family warning. Connection failures remain fail-fast; the
first-error contract within one split UPDATE and all-or-nothing legacy
static-group recording are unchanged. Intentional raw injection and pre-filtered
forwarding retain their distinct admission boundaries. The three static paths
take each route's family from `StaticRoute.Family`, the same answer the config
loader judges the route's SRv6 Prefix-SID against.
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateGated -->
<!-- source: internal/component/bgp/reactor/peer_send.go -- isRouteScopedSendError -->
<!-- source: internal/component/bgp/rib/commit.go -- Commit -->
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- payloadNextHop -->
<!-- source: internal/component/bgp/reactor/peer_static_wire.go -- sendStaticRoutes, sendStaticRoutesGrouped, withdrawStaticRoutes -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- fwdBatchHandler -->
<!-- test: internal/component/bgp/reactor/rfc2545_api_origination_test.go TestOriginatedIPv6NextHopAdmissionAfterExportPolicy -->
<!-- test: internal/component/bgp/reactor/rfc2545_static_origination_test.go TestStaticOriginateContinuesAfterUnusablePolicyNextHop -->

A named commit goes on after a group that it cannot build or send. It withdraws
the version of those routes that the peer holds, and the peer's row in its report
carries `CommitReasonAnnounceRefused`. Only a failure of the session ends the
commit. The readvertise worker then sends the route of a participant or of the
configuration that the commit had displaced. A route of the RIB that a commit
displaced is not known, so it is not sent again. The same holds for a route of the
RIB that a static route displaced, when that static route is refused or removed.
<!-- source: internal/component/bgp/reactor/refused_give_back.go -- giveBackDisplaced -->
<!-- test: internal/component/bgp/reactor/refused_give_back_test.go TestRefusedNamedCommitGivesTheConfiguredRouteBack -->
<!-- source: internal/component/bgp/rib/commit.go -- deliver, endsCommit, withdrawUnbuilt -->
<!-- source: internal/component/bgp/reactor/commit_refused.go -- SendErrorEndsCommit, WithdrawUnbuiltRoutes -->
<!-- test: internal/component/bgp/reactor/configured_refused_test.go TestRefusedCommitGroupWithdrawsHeldVersion -->
<!-- test: internal/component/bgp/rib/commit_refused_test.go TestCommitGoesOnAfterARefusedGroup, TestCommitStopsOnASessionError -->

The shared splitter receives an ADD-PATH selector per family. Homogeneous
original builder calls supply their fixed framing through a selector; final
Session and parsed-relay splitting use the destination encoding context's
`AddPath` selector. Legacy IPv4 and each MP section therefore retain their own
negotiated framing in a mixed policy replacement.
<!-- source: internal/component/bgp/message/update_split.go -- Split, SplitCompliant -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- queueBehindForwards, sendWithdrawals, withdrawBatchFromPeers -->
<!-- test: internal/component/bgp/reactor/ordinary_withdraw_result_test.go TestOrdinaryWithdrawalFinalResult -->

IPv4 and IPv6 default origination use that peer resolution gate too. With no
local address configured, both take the address the session is connected on. When
that address is absent or unusable, the route is refused; the producer invents
neither `::1` nor `0.0.0.0`. The ordinary End-of-RIB still closes initial synchronization.
When a reload, a changed condition or a route refresh meets a default route that
Ze can no longer send, Ze withdraws the default route that `default-originate`
sent. A default route that a command, a static route, a plugin or a named commit
put there stays, and a refused static default leaves the one of
`default-originate` alone. When a reload removes the static default, or cannot
send its new version, Ze sends the default route of `default-originate` in its
place. The static one is withdrawn when that route cannot be sent either.
<!-- source: internal/component/bgp/reactor/peer_static_restore.go -- giveDefaultBackFor -->
<!-- test: internal/component/bgp/reactor/refused_give_back_test.go TestStaticDefaultGivesDefaultOriginateBack, TestWithheldDefaultIsNotCountedAsSent, TestDefaultOriginateFilterRefusesDuringAReconcile -->
<!-- source: internal/component/bgp/reactor/configured_refused.go -- withdrawRefusedDefault -->
<!-- test: internal/component/bgp/reactor/configured_refused_test.go TestRefusedDefaultRouteWithdrawsHeldVersion, TestRefusedDefaultRouteSparesADirectRoute -->
<!-- test: internal/component/bgp/reactor/configured_origin_test.go TestRefusedDefaultOriginateSparesTheStaticDefault, TestRefusedStaticDefaultSparesDefaultOriginate -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- defaultRouteForAFI, sendDefaultOriginateRoutes -->
<!-- source: internal/component/bgp/reactor/session_connection.go -- connectedLocalAddress -->
<!-- test: internal/component/bgp/reactor/peer_initial_sync_test.go TestDefaultOriginateRefusesUnusableIPv6NextHop -->

Received and policy-written IPv6 next-hop pairs also pass an egress check on
both forwarding rails. Their first address must be IPv6 global unicast and
their second IPv6 link-local unicast. An invalid slot causes a native withdrawal,
not an announcement with the malformed pair retained or silently trimmed.
The existing RFC 4659 48-octet VPN exception still permits its canonical
unspecified first address with a valid link-local second address on qualifying
peering. Capability 77's negotiated single-address form remains separate and
always uses the plain 16-octet field. The common validator refuses an RD-framed
standalone IPv6 Link-Local even when capability 77 is negotiated, before the
plugin builder or final session writer can emit it. This wire-form check
precedes the profile's separate address-role rules, so VPN128 retains its native
and mapped IPv4 forms and qualified unspecified-Global pair.
Validation judges effective policy output, not an obsolete received pair, and
preserves a valid legacy sibling in mixed input. These checks validate address
roles and wire forms, not next-hop-entity adjacency.
An effective 16-octet speaker-owned IPv6 global also receives the configured
speaker Link-Local when one connected prefix contains that global and the
recipient. This happens after policy on both rails, including raw export
fallback under `next-hop:auto` or `next-hop:unchanged`. It uses the existing immutable
ownership snapshot and accumulator storage, without rerunning policy.
An effective 16-octet global that names another router on that same connected
prefix receives that router's own Link-Local, as the kernel neighbor table
names it: the global's entry gives a link-layer address on a device, and the
one resolved `fe80::/10` entry with the same pair is that router's Link-Local
(`network.NewNeighborLinkLocals`). The interface component registers the table
reader and its watcher in `internal/core/network`, so BGP imports no interface
code. The table is read when a session's snapshot is built, and again on an
interface address event or a signal from the neighbor table watch the reactor
starts with itself (`neighborWatchWorker`), never per UPDATE. The watch needs
no `interface` block, so a BGP-only config follows the table too.
With no usable entry or two candidates, the field stays 16 octets and a
rate-limited warning names the next hop and the reason. With no readable
table (no interface backend on this platform, or no interface component in
the build) the field stays 16 octets too, and the warning is given once per
peer, because the cause holds for every route until it is fixed; a later read
that succeeds re-arms it. `ze doctor` reports the same unreadable table before
the daemon starts (`bgp-neighbor-table`, code `doctor-bgp-neighbor-table`),
with the fix the warning names (`reactor.NeighborTableFix`). When
no watch runs, the warning says the table it read is not watched and names
why, rather than blaming the next-hop router for an entry that appeared after
the read. The speaker's own Link-Local never substitutes for another router's.
VPN-IPv6 takes a narrower condition. RFC 4659 Section 3.2.1.1 includes the
link-local "if and only if the advertising BGP speaker shares a common subnet
with the peer the route is being advertised to", naming the peer alone, so Ze
follows it literally (owner decision 2026-10-19): the recipient must share a
connected prefix with the speaker, and the speaker-owned global need not be on
it. A loopback global therefore gets the speaker's link-local toward an on-link
recipient on VPN-IPv6 and none on plain IPv6. `linkLocalConditionFor` names the
condition per family and `linkScope.holdsCommonSubnet` answers it. A configured
VPN route's `VPNParams.LinkLocalNextHop` carries the address
`Peer.linkLocalNextHopFor` chose for the route's family, and `buildMPReachVPN`
then writes the 48-octet field (zero RD, global, zero RD, link-local) instead
of 24 octets. On the forwarding rails a 24-octet RD-plus-global field naming
the speaker's own global is raised to that 48-octet pair for an on-link
destination, and a received 48-octet pair is cut to 24 octets for an off-link
one. A route the
session writes through its egress gate, the API batch announce among them,
reaches the same decision there (`normalizeOrdinaryNextHop`), which asks
`applyEgressNextHopScope` rather than decide again.
An IPv4 next hop of a VPN-IPv6 route occupies 24 octets. The field contains a
zero RD and the IPv4-mapped IPv6 address (RFC 4659 Section 3.2.1.2).
The configured VPN builder and typed attribute encoder use the same profile
default for this conversion. Profiles admitting RD plus native IPv4 use 12
octets. VPN-IPv4 and LS-VPN have such profiles.
<!-- source: internal/component/bgp/message/update_build_vpn.go -- buildMPReachVPN -->
<!-- source: internal/core/bgp/attribute/mpnlri.go -- MPReachNLRI.WriteTo, MPNextHopProfile -->
<!-- source: internal/component/bgp/plugins/nlri/ls/register.go -- init -->

Under export-chain `next-hop:self` or an explicit `policy { statement }` next hop, the forwarding rails select RD
framing from the family's profile. SAFI 128 uses 24 octets (zero RD, global),
or 48 when the VPN-IPv6 link-local decision holds, which the
facts snapshot records apart from the RFC 2545 one (`nhVPNLinkLocal`); 12 octets (zero RD,
IPv4) for VPN-IPv4 and 24 (zero RD, IPv4-mapped IPv6, RFC 4659 Section 3.2.1.2)
for VPN-IPv6 under an IPv4 next hop. LS-VPN uses the same 12/24/48 layouts,
but selects its second address only under RFC 2545's joint-subnet condition.
The shared profile writer builds the RD forms once per forwarding facts
snapshot. The MP_REACH materializer keeps the received next hop rather
than write a length outside the family's own table.
This decision applies to the last nonempty Set, even when an earlier Set has a
valid width. The final address classifier and scope normalizer make the same
selection and retain the received field when that last Set cannot be written.
Scope decodes that complete field through its profile. Pair trimming borrows
the raw first unit, including any received RD; growth preserves that unit and
uses the profile writer for the added link-local address and its RD.
A configured IPv6 labeled-unicast route (SAFI 4) carries the same decided
link-local in `LabeledUnicastParams.LinkLocalNextHop`, and
`buildMPReachLabeledUnicast` writes the 32-octet RFC 2545 Section 3 field.
<!-- source: internal/component/bgp/message/update_build_vpn.go -- buildMPReachVPN, vpnLinkLocalNextHop -->
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- applyEgressNextHopScope, egressLinkLocal -->
<!-- source: internal/component/bgp/reactor/link_scope.go -- linkScope.linkLocalNextHop, linkScope.thirdPartyLinkLocal -->
<!-- source: internal/component/bgp/reactor/link_scope_neighbors.go -- warnNeighborTableUnread, NeighborTableFix -->
<!-- source: internal/component/bgp/config/neighbor_table_doctor.go -- checkBGPNeighborTable -->
<!-- source: internal/core/network/neighbors.go -- NewNeighborLinkLocals, ReadNeighbors -->
<!-- test: internal/component/bgp/reactor/rfc2545_third_party_link_local_test.go TestRFC2545ThirdPartyLinkLocalAnnounce -->
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- applyNextHopWireForBase, precomputeVPNNextHop -->
<!-- source: internal/component/bgp/reactor/filter_delta_handlers.go -- mpReachNextHopHandler, familyAdmitsNextHopOctets -->
<!-- source: internal/component/bgp/message/update_build_labeled.go -- buildMPReachLabeledUnicast -->
<!-- source: internal/component/bgp/reactor/egress_inject_filter.go -- normalizeOrdinaryNextHop -->
<!-- source: internal/core/bgp/attribute/mpnlri.go -- MPReachNLRI.wireNextHop -->
<!-- source: internal/component/bgp/reactor/link_scope.go -- linkLocalConditionFor, linkScope.holdsCommonSubnet -->
<!-- test: internal/component/bgp/reactor/rfc4659_vpn_link_local_test.go TestRFC4659StaticVPNv6LinkLocalCommonSubnet -->
<!-- test: internal/component/bgp/reactor/rfc4659_vpn_link_local_loopback_test.go TestRFC4659VPNv6LinkLocalLoopbackGlobal -->
<!-- test: internal/component/bgp/reactor/rfc4659_vpn_link_local_loopback_test.go TestRFC2545IPv6LinkLocalLoopbackGlobalOmitted -->
<!-- test: internal/component/bgp/reactor/rfc4659_api_vpn_link_local_test.go TestRFC4659APIVPNv6LinkLocalCommonSubnet -->
<!-- test: internal/component/bgp/reactor/rfc4659_api_vpn_link_local_test.go TestRFC4659StaticVPNv6IPv4NextHopIsMapped -->
<!-- test: internal/component/bgp/reactor/rfc4659_api_vpn_link_local_test.go TestMPReachNextHopHandlerRefusesOffTableWidth -->
<!-- test: internal/component/bgp/reactor/rfc4659_vpn_next_hop_rewrite_test.go TestRFC4659ForwardVPNv6NextHopRewriteCarriesRD -->
The global-unicast requirement also covers unpaired ordinary IPv6 globals:
loopback cannot bypass it. The explicit single mapped IPv6 unicast, multicast,
labeled and RD-bearing VPN forms retain their separate control-plane
interpretations. A malformed received four-octet AFI 2 field instead triggers
the existing whole-session reset under RFC 7606 Section 7.11 before forwarding;
its legacy sibling is not published either.
The effective next-hop field length supplies this family, independently of the NLRI AFI and
before addresses are unmapped for identity comparison. Policy replacement updates
that wire-family fact. Native IPv4 next hops, including those for IPv6 SR Policy
NLRI (RFC 9830 Section 2.1), and negotiated standalone link-local IPv6 retain
their separate encodings.
The MP writer requires an existing MP_REACH source. On a legacy-only route,
the extra MP operation recorded alongside an IPv4 next-hop rewrite emits no
attribute and does not trigger IPv6 global-address admission.
For the plain IPv6-role profiles, both rails check the effective field's original
length against its declaration. A native IPv4 or VPN-shaped field cannot replace
a native plain IPv6 field. The same declaration admits extended IPv4 labeled 16/32-octet fields and
both SR Policy AFIs' 32-octet pairs. Addressless
zero/eight-octet raw fields are checked before the no-forwarding-address exit,
so they cannot masquerade as withdrawals. The check preserves wrong-width pairs
before scope trimming could conceal them; the last legal policy replacement
still supersedes obsolete input or an earlier invalid operation. A replacement
of an addressless base remains subject to all address-role, next-hop-self,
peer-identity, capability and link-scope gates. Raw export responses receive the
same check, including the route server's export-policy fallback. When mixed
output is partitioned, the native
width refusal survives materialization even if an unsupported operation would
otherwise leave the original attribute unchanged; it does not withdraw the
independent legacy section. Valid VPN RD forms, SR Policy and MVPN's independent
next-hop families, FlowSpec zero-hop and negotiated capability 77 remain intact.
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- applyEgressNextHopScope, egressNextHopWithheld -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- forwardUpdateCore -->
<!-- test: internal/component/bgp/reactor/rfc2545_forward_subnet_test.go TestRFC2545ReceivedPairSecondAddressValidated -->
<!-- test: internal/component/bgp/reactor/rfc2545_forward_subnet_test.go TestRFC2545ReceivedPairFirstAddressValidated -->
<!-- test: internal/component/bgp/reactor/rfc2545_forward_subnet_test.go TestRFC2545EffectivePairPolicyAndMixedSibling -->
<!-- test: internal/component/bgp/reactor/rfc2545_forward_subnet_test.go TestRFC2545ReceivedSingleGlobalAddressValidated -->
<!-- test: internal/component/bgp/reactor/rfc2545_forward_owned_policy_test.go TestRFC2545ForwardPolicyOwnGlobalJointSubnet -->
<!-- test: internal/component/bgp/reactor/rfc2545_forward_subnet_test.go TestSRPolicyNextHopWireFamily -->
<!-- test: internal/component/bgp/reactor/next_hop_family_admission_test.go TestFamilyNextHopOriginationAdmission -->
<!-- test: internal/component/bgp/reactor/next_hop_family_admission_test.go TestFamilyConfiguredBuilderAdmission -->
<!-- test: internal/component/bgp/reactor/next_hop_family_admission_test.go TestFamilyNextHopForwardAdmission -->
<!-- test: internal/component/bgp/reactor/next_hop_family_admission_test.go TestFamilyIndependentNextHopFields -->
<!-- test: internal/component/bgp/reactor/next_hop_family_admission_test.go TestMappedVPNNextHopForwardAdmission -->

FlowSpec origination omits the MP_REACH next-hop even when configuration or the
API supplies an IPv4 or IPv6 address. RFC 8955 Section 4 requires zero next-hop
length, including the IPv6 families covered by RFC 8956. The config builder,
established API batch builder and queued writer each consult
`message.MPReachCarriesNextHop`, which asks `Family.NeedsNextHop()`.
The socket test compares complete UPDATEs for all four registered FlowSpec
families, preserving the NLRI, VPN route distinguisher and traffic-rate action.
<!-- source: internal/component/bgp/message/update_build_plugin.go -- buildMPReachPlugin -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- buildBatchAnnounceUpdate -->
<!-- source: internal/component/bgp/reactor/peer_rib_routes.go -- buildRIBRouteUpdate -->
<!-- test: internal/component/bgp/reactor/flowspec_origin_wire_test.go TestFlowSpecOriginationOmitsConfiguredNextHop -->

The one optional extension is a route whose action is the
redirect/mirror-to-IP-next-hop community, type 0x0800
(`redirect-to-nexthop-draft`, `copy-to-nexthop`, and ExaBGP's
`redirect-simpson <address>` / `copy-simpson <address>`). Its target is the
MP_REACH next hop (draft-simpson-idr-flowspec-redirect-02 Section 3), which
departs from RFC 8955 Section 4's zero-length MUST. By default
(`session { flowspec-redirect-next-hop false; }`), all three origination rails
emit a zero-length next hop even for 0x0800 routes, keeping the default
configuration path fully RFC 8955 compliant. When an operator explicitly sets
`session { flowspec-redirect-next-hop true; }` on a peer (or group), all three
rails carry the route's next hop for 0x0800 routes when it has one; without an
address the length stays zero, and the receiver ignores the community, as the
draft says. Non-0x0800 FlowSpec routes always emit length zero regardless of
the leaf.
<!-- source: internal/component/bgp/message/update_build_plugin.go -- MPReachCarriesNextHop -->
<!-- source: internal/core/bgp/attribute/flowspec_action.go -- FlowSpecRedirectsToNextHop -->
<!-- test: internal/component/bgp/reactor/flowspec_redirect_nexthop_wire_test.go TestFlowSpecRedirectToNextHopCarriesTheNextHop -->
<!-- test: internal/component/bgp/reactor/rfc8955_redirect_default_wire_test.go TestFlowSpecDefaultPathOmitsRedirectNextHop -->

Forwarding applies that family contract after destination policy and before
next-hop withholding. Received FlowSpec next-hop bytes are ignored for forwarding
decisions; `self`, explicit addresses and filter rewrites cannot supply a
FlowSpec next hop, except to a redirect-to-IP route (below). The registered MP_REACH edit handler removes the received
field in the destination-owned output without changing the cached input, rule,
route distinguisher or actions. A genuine legacy-unicast sibling retains its own
next-hop decisions. The route-server proof drives actual TCP sessions and
covering-route authorization through the registered RIB and route-server plugins.
Its plugin server is installed as the shared event bus before engines spawn, as
in the daemon, so authorization recovery can replay a rule whose first forward
ran before the RIB selected it.
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- payloadNextHop, applyNextHopFamily -->
<!-- source: internal/component/bgp/reactor/filter_delta_handlers.go -- mpReachNextHopHandler -->
<!-- test: internal/component/bgp/reactor/flowspec_forward_wire_test.go TestFlowSpecForwardingOmitsNextHop -->
<!-- test: internal/component/bgp/reactor/flowspec_rs_wire_test.go TestFlowSpecRouteServerOmitsNextHop -->

The later common-subnet scope pass leaves that FlowSpec family decision alone.
It neither reinterprets ignored received bytes as a forwarding address nor
replaces an empty field with part of an invalid pair. Single redirect targets
keep their selected form; ordinary and unknown forwarding families still use
their next-hop scope rules.
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- applyEgressNextHopScope -->
<!-- test: internal/component/bgp/reactor/next_hop_scope_flowspec_test.go TestNextHopScopePreservesFlowSpecFamilyDecision -->

A received redirect-to-IP route follows the same per-session opt-in on the
forward rails too. When the destination peer leaves
`session { flowspec-redirect-next-hop }` at its default `false`,
`precomputeRedirectNextHop` strips the next hop to length zero per RFC 8955
Section 4. When the destination peer sets `flowspec-redirect-next-hop true`,
and the route's EXTENDED_COMMUNITIES carry 0x0800 with a 4- or 16-octet
MP_REACH next hop, the redirect next-hop follows the export filter chain's
resolved `policychain.NextHopIntent` (precomputed once per facts snapshot by
`precomputeRedirectNextHop` as a static fast path when the export chain selects
an unconditional next-hop mode with no conditional filters):

| Destination | Next hop sent |
|-------------|---------------|
| IBGP, `next-hop:auto` or `next-hop:unchanged` | the received address |
| EBGP, `next-hop:auto` | this speaker's address (connected endpoint, else `local ip`), per draft-simpson-idr-flowspec-redirect-02 Section 3 "SHOULD be reset to an address of the advertising router by default" |
| EBGP, `next-hop:unchanged` | the received address, the draft's "MAY be configured to keep the next-hop unchanged" |
| Export chain `next-hop:self` or explicit `policy { statement }` address | that address |
| Route-server client, `next-hop:auto` | the received address, RFC 7947 Section 2.2.1 |
| Not sent extended communities, or EBGP `next-hop:auto` with no own address | zero length: no redirect action reaches it |
| An egress operation takes every 0x0800 community off (a community strip, a replacement, a suppression) | zero length: RFC 8955 Section 4 holds for a route that leaves without the action |
| The address about to be sent is the destination's own | the rule is withheld, the RFC 4271 Section 5.1.3 peer-own gate |

A reset or configured address is written only for a rule of its own family: an
IPv4 rule takes 4 octets, an IPv6 rule 16, because the draft pairs "an IPv4 [or
IPv6] packet" with "the IPv4 [or IPv6] address contained in the MP_REACH_NLRI
next-hop field". A destination with no address of the rule's family, or only a
link-local one, sends the rule with length 0; an IPv4 address is never written
IPv4-mapped. A route also carrying an RFC 8955 Section 7.4 rt-redirect
(0x8008, 0x8108, 0x8208) is no redirect-to-IP route: the draft says the
redirect-to-IP community "should be ignored" beside a redirect-to-VRF. A field
that is not one 4- or 16-octet address (a 12-octet RD form, a 32-octet pair)
voids the action the same way, and the edit handler writes any other Set width
as the empty field. A route the route server or reflector relays from the selecting
RIB keeps its received field, because reconstruction takes it from the stored
MP_REACH_NLRI when no separate next hop is stored.
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- precomputeRedirectNextHop -->
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- flowSpecRedirectNextHop, applyRedirectNextHop -->
<!-- source: internal/component/bgp/reactor/reactor_api_relay.go -- relayFlowSpecNextHop -->
<!-- test: internal/component/bgp/reactor/flowspec_redirect_forward_wire_test.go TestFlowSpecRedirectForwardNextHop -->
<!-- test: internal/component/bgp/reactor/flowspec_redirect_forward_wire_test.go TestFlowSpecRedirectRouteServerKeepsNextHop -->
<!-- test: internal/component/bgp/reactor/flowspec_redirect_egress_test.go TestFlowSpecRedirectEgressStripVoidsNextHop -->
<!-- test: internal/component/bgp/reactor/flowspec_redirect_egress_test.go TestFlowSpecRedirectIgnoredCases -->
<!-- test: internal/component/bgp/reactor/flowspec_redirect_egress_test.go TestFlowSpecRedirectPeerOwnWithheld -->
<!-- test: internal/component/bgp/reactor/flowspec_redirect_egress_test.go TestPrecomputeRedirectNextHopAddressFamily -->
<!-- test: internal/component/bgp/reactor/flowspec_redirect_egress_test.go TestRelayFlowSpecRedirectNextHop -->

**Flow example (FlowSpec via the generic plugin path):**
```go
// 1. The flowspec plugin's config parser pre-builds the NLRI + action attrs.
pr, _ := parser(registry.ConfigRouteRequest{Content: tokens, ExtCommunity: ec})

// 2. At send time, convert to params (NLRI + RawAttrs pre-built by the plugin).
params := message.PluginParams{AFI: 1, SAFI: 133, NLRI: pr.NLRI, RawAttrs: rawAttrs}

// 3. Build UPDATE (BuildPlugin owns only ORIGIN/AS_PATH/LOCAL_PREF/MP_REACH).
update := ub.BuildPlugin(params)  // Returns Update{PathAttributes: []byte}

// 4. Send
peer.SendUpdate(update)
```

### Path 2: Forward Path (Route Reflection)

For routes received from peers and forwarded, the wire bytes never enter a route
struct. The received `WireUpdate` carries them, and it carries the ContextID of
the session that produced them:

```
Receive UPDATE → WireUpdate{payload, sourceCtxID} → Forward
                        │                              │
                        │                              └── One build shared by every
                        │                                  destination on that ContextID
                        └── The read buffer, not a copy
```

`forwardUpdateCore` resolves the source context once for the whole fan-out, then
builds one body per `(destCtxID, wire, extended)` key and reuses it for every
destination that lands on the same key. Peers with identical negotiated
capabilities share one ContextID, so route reflection between same-capability
clients builds once and sends the result N times.

**Files involved:**
- `internal/component/bgp/reactor/reactor_api_forward.go` - ForwardUpdate, forwardUpdateCore, the per-context body cache
- `internal/component/bgp/reactor/update_group.go` - GroupKey, the ContextID that decides which peers share a build
- `internal/core/bgp/context/` - EncodingContext, ContextID, Registry
- `docs/architecture/encoding-context.md` - Detailed context system docs
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- forwardUpdateCore -->
<!-- source: internal/component/bgp/reactor/update_group.go -- GroupKey, UpdateGroupIndex -->
<!-- source: internal/core/bgp/context/registry.go -- ContextID, Registry -->

`rib.Route` takes no part in this path. It is the value the reactor's
`SendRoutes` hands to `CommitService`, and it holds NLRI, next hop, attributes and
AS-PATH only.
<!-- source: internal/component/bgp/rib/route.go -- Route struct -->
<!-- source: internal/component/bgp/rib/commit.go -- CommitService, NewCommitService -->

A named commit does not build one: it holds parsed NLRI groups and sends them
through `DispatchNLRIGroups`, as `send bgp update` does
(`docs/architecture/api/commands.md`).

**Flow example (`SendRoutes`):**
```go
// 1. Build the route from what the operator asked for.
route := rib.NewRouteWithASPath(nlri, nextHop, attrs, asPath)

// 2. Group the routes and build one UPDATE per attribute group.
cs := rib.NewCommitService(peer, encodingContext, grouped)
stats, err := cs.Commit([]*rib.Route{route}, rib.CommitOptions{SendEOR: false})
```

---

## Why Two Paths?

| Concern | Build Path | Forward Path |
|---------|------------|--------------|
| Volume | Low (config rules) | High (millions of routes) |
| Frequency | Once at session start | Continuous |
| Optimization | Pre-pack at config time | Zero-copy forwarding |
| Key structure | *Params structs | WireUpdate payload, cached per destination ContextID |

**The forward path is where scale matters.** Route reflection of millions of routes needs zero-copy. The build path handles low-volume local origination.

### One final ownership and duplicate boundary

#### Selected-route transactions

The selected operation carries a separate process incarnation, native key and
selection revision into the existing Session writer. These fields are separate
from the received message ID and the sent-event receipt. Its source guard holds
the original source-session lease through final flush or cancellation. The
writer checks the captured session and source-policy admission under its socket
lock; a retained source uses its captured facts, never a replacement session's
OPEN or encoding context.
The original source Peer has one stable engine owner identity, independent of
the issuing Session's receipt. Received UPDATE wrappers preserve both through
snapshots and cache reconstruction. The stable identity is the same
`peer-owner` that state, refresh and source-policy events carry; an inbound
connection's remote port never supplies it. Sent events keep the destination
Peer identity separate from the route's original `SourceOwner`.
A received ROUTE-REFRESH captures its producing Session before observers run.
Observer wrappers retain that same Session; the notification path projects its
opaque destination token and checks the ordinary owner against that exact
connection's current dissemination publication. A delayed predecessor cannot
borrow its successor's output eligibility. These event facts describe delivery,
while the selected operation's final writer still authenticates permission.
<!-- source: internal/component/bgp/reactor/source_session.go -- sourceMessageCallback, messageReceiverForPeer -->
<!-- source: internal/component/bgp/reactor/peer_selected_state.go -- selectedDestinationForSession -->
Receive-validation and path-identifier retention queries carry that same original
owner. The selecting RIB reads it from the acquired source reference shared by
the stored path and its owned clones. The typed and JSON validation keys preserve
the owner alongside the native path identity; an address match alone cannot
authorize a different owner's path.
It also captures the destination's immutable dissemination snapshot and refuses
work after that exact peer/session publication changes. Owner kind is resolved
at the forwarding lifecycle boundary; final writes query the selecting owner's
captured connection and never look up a process through its manager.

Selected egress is materialized through the shared forwarding pipeline while
the dispatch lock is held. The prepared sections retain their normal cache,
pool and provenance ownership, and the selected request writes them after
releasing that lock. One cancellable selected-stream lock serializes that
destination's batches. The existing request writer owns socket cancellation,
flush and the joined deadline cleanup.
The stored hex NLRI is decoded once by the existing pooled reconstruction.
Native identity and the original ADD-PATH identifier are checked against those
retained decoded bytes before egress, rather than allocating a second decoded
NLRI merely to validate the same path. Dispatch-lock release is deferred so
error or panic unwinding cannot hold the shared staging gate.
The original numeric source receipt and validated stale projection are set
before the reconstructed update enters the recent-update cache. Reusable
source-session facts exclude these operation annotations.

The same Adj-RIB-Out records the selecting owner, original native key, revision,
export kind and current write attempt on each surviving output slot. A derived
index points only to those current slots. After candidate output is written,
the transaction retires the older slots for that selected key. A replacement
without ADD-PATH overwrites its existing slot; an ADD-PATH source change retires
the previous outgoing identifier. Policy exclusion retires the previous
selected output without selecting a loser. A completed removal deletes its
index membership and creates no selected tombstone. The engine holds no
candidate table or historical selection-revision map.
When the semantic key drops wire framing or other native bytes, the current
selected slot keeps its exact outgoing NLRI for retirement; EVPN route keys,
for example, exclude their framing and label. The removal's sent receipt
names that slot's original source, policy admission and numeric receipt even
though the absence request itself carries no source lease.
After a deciding process stops, its generation cleanup first revokes and joins
source writes, then retires that exact incarnation's current selected slots.
This engine-owned removal does not query the dead process or require a live
source. It uses the owning server's reactor and the captured destination
session. A source-grant cut uses the same boundary restricted to the exact
source peer, preserving other sources and other owners. A failed retirement
ends that destination session before cleanup returns, so a replacement never
inherits the predecessor's advertised frontier. Public selected requests
continue to require a live owner and cannot acquire this removal authority.

The selected writer admits captured Sessions from the engine's authenticated
per-recipient state facts. A caller's initial snapshot and live selection changes
share this writer, and final receipts precede that caller's readiness.
Ordinary Route Refresh still needs exact receiving-Session event capture and
current-selection replay; legacy SENT-history replay does not satisfy it.

Scoped local-origin admission refuses an unissued, revoked or wrong-scope
receipt. An admitted local selection borrows the issuer's original native bytes
and attribute encoding context. It also preserves the next-hop policy and
origin-AS intent. The selected `StoredRoute` is a format echo and cannot replace
the issuer's values. The engine refuses a native-key mismatch before it builds
output.
<!-- source: internal/component/bgp/reactor/selected_origin.go -- selectOrigin, writeContext -->
<!-- source: internal/component/bgp/reactor/reactor_api_selected.go -- SelectRoutes, selectRoute -->

Local selections use the existing destination-aware batch builder and the
selected final writer. `Session.writeUpdate` applies the export gate once.
Received-route forwarding would prepend the AS path again and invent a source
Peer for this destination-specific output.
<!-- source: internal/component/bgp/reactor/selected_origin.go -- selectOrigin, writeContext -->

The originated output kind keeps an internal local route eligible without an
export policy. A missing export policy still suppresses external output. An
explicit rejecting policy also suppresses output. Both forms of suppression
retire prior selected output. Received selections keep their source lease and
forwarding path.
<!-- source: internal/component/bgp/reactor/selected_flush.go -- writeSelected, retireSelected -->
<!-- source: internal/component/bgp/reactor/source_receipt_write.go -- admitWrite, writeContext -->

A selected local route that cannot be built, does not fit, or has no next hop this
peer can use also retires the prior selected output. The batch goes on with its
next route, and the result of the refused one is `rpc.SelectedRefused` with its
cause.
<!-- source: internal/component/bgp/reactor/selected_origin.go -- selectOrigin -->
<!-- source: internal/component/bgp/reactor/origin_refused.go -- writeSelectedItems, refusedSelection -->
<!-- test: internal/component/bgp/reactor/origin_refused_owner_test.go TestRefusedSelectedOriginWithdrawsAndGoesOn -->

The final writer checks the issued origin write under the socket lock.
Revocation cancels its private writer context, and the final writer joins the
actual flush. Completion releases that exact lease. Replacement, exclusion and
absence use the existing selected-slot retirement.
<!-- source: internal/component/bgp/reactor/selected_origin.go -- selectOrigin, writeContext -->
<!-- source: internal/component/bgp/reactor/selected_write.go -- current -->
<!-- source: internal/component/bgp/reactor/session_write.go -- sendUpdateCounted -->
<!-- source: internal/component/bgp/reactor/origin_write.go -- current, complete -->
<!-- source: internal/component/bgp/reactor/selected_flush.go -- writeSelected -->
<!-- source: internal/component/bgp/reactor/selected_output.go -- selectedOutput, selectedSlots, setSelected -->
<!-- source: internal/component/bgp/reactor/selected_cleanup.go -- retireSelectedOwner, hasSelectedOwner -->

Native ADD-PATH presence stays separate from its identifier, including legal
identifier zero. Opaque identities stay native. Local sent receipts carry no
received-source owner, policy epoch or lease.

The Reactor owns the origin issuer before ingress and joins its actual intake
and write work on revocation. Ended producers cannot submit new input.
The engine can reoffer only their accepted original data under fresh receipts.
Down-peer admission retains intent. It publishes no forwarding facts.

Final output still needs the exact original Peer, current provider,
destination Session, publication and selected revision. Provider election remains
a separate plugin responsibility.

Timer/tag retirement matches the captured accepted lineage, not just the current
key or Process. A fresh same-key input is independent. Reoffers preserve the
original lineage. Expiry removes parked local data before remote cleanup, so a
provider restart cannot resurrect it. A restore-configured withdrawal first
joins removal of its API original, then gives back the configured route through
its existing builder. This creates no received source.

A registry entry originally accepted through direct output has no ordinary
receipt. Its retirement carries a private restriction through synchronous sends,
queued chunks and policy-removal children. Under the final socket and Adj-RIB-Out
locks, that cleanup cannot withdraw an entry owned by a selecting process. A
selected local route has no received source, so its separate selection owner
decides this boundary. Current direct output still retires, and explicit manual
withdrawals retain their ordinary semantics.

Peer opQueue entries capture
the same restriction when accepted while down. Both initial-sync drains
reattach it to an owned write for their actual Session, then split the write.
A current selection can reach that Session after Established publication and
before the queue drains. The queued cleanup MUST still check the final owner.

Direct-rail routes and RIB-selected routes arbitrate each Adj-RIB-Out slot at
the final writer (`adjRIBOutRoute.directHeld`, `displacedRIB`,
`displacedOwner`, `displacedRevision`):

- A direct announcement (`isDirectOriginWrite`, including the reactor's
  session-up replay of `directOriginTable` in `replayDirectOriginsForSession`)
  takes the slot whoever held it, sets `directHeld`, and records `displacedRIB`
  with the displaced selected owner and revision when replacing a selected slot.
- A RIB selected announcement (`adjOutSelected`) against a `directHeld` slot
  writes nothing to the wire, emits no sent event, records `displacedRIB`, and
  returns `rpc.SelectedHeldBack`.
- A RIB withdrawal or export-policy denial against a `directHeld` slot clears
  `displacedRIB` through `clearDisplacedForSelected` without wire output; RIB
  incarnation exit clears matching `displacedOwner` marks in
  `retireSelectedOwnerKind` via `clearDisplacedOwnerLocked`.
- When the last direct route for a prefix is withdrawn from a slot with
  `directHeld && displacedRIB`, `writeWithdrawNLRIBatch` clears both marks,
  releases locks, and hands the prefix back to the peer's ordinary owner via
  prefix-restricted `request bgp rib refresh-selected ... prefix <key>`. After
  `refresh-selected` returns, the reactor inspects the slot; whenever the RPC
  fails or returns without installing a replacement selected route (and no
  concurrent direct announce retook the slot), it writes the held-back
  withdrawal immediately and raises a readvertise warning on RPC failure.
- When a direct withdrawal targets a slot held by the RIB with no standing
  direct route (`!directHeld && selection != nil`), the writer does not emit a
  withdrawal, increments `adjRIBOut.heldForRIB` (`HeldForRIBCount()`), logs an
  Info line naming the peer and prefix, and returns a wrapped
  `route.ErrWithdrawHeldForRIB` (distinct from `route.ErrWithdrawWithheld`).
- A direct announcement that Ze refuses withdraws only what its own origin sent.
  When that origin had displaced a RIB route, the prefix goes back to the RIB as
  above, also when the refusal is a next hop that is the peer's own address.
  Each slot records which kind of origin sent its route: the operator, a
  participant, a static route, `default-originate`, a plugin, or another one. The
  kind stays while the RIB is asked, so a prefix it does not take is withdrawn.
<!-- source: internal/component/bgp/reactor/adj_rib_out.go -- adjRIBOutRoute.originSlot -->

On the forward and relay rails, `Peer.mayForwardOrRelay` and
`filterForwardPermittedPeers` block non-explicit cached-UPDATE forwards and
stored-route relays toward any peer whose compiled bus filter sets
`rib from disable`, permitting only an explicit dissemination owner (such as a
route-server or route-reflector process holding an explicit claim on that peer)
so nothing writes forwarded routes outside the reactor's refresh bracket.
<!-- source: internal/component/bgp/reactor/origin_refused.go -- withdrawRefusedBatch, settleRefusedOrigins -->
<!-- test: internal/component/bgp/reactor/origin_refused_rails_test.go TestRefusedPeerOwnNextHopHandsPrefixBackToRIB -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- replayDirectOriginsForSession -->
<!-- source: internal/component/bgp/reactor/peer_queued_withdraw.go -- sendQueuedWithdrawalRun -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- initBatchOwner, queueBehindForwards, writeWithdrawNLRIBatch, partitionDirectWithdrawals, handBackDisplacedPrefixes -->
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- policyRemovalItem -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- allow, isDirectOriginWrite -->
<!-- source: internal/component/bgp/reactor/session_ownership_walk.go -- recordNLRI -->
<!-- source: internal/component/bgp/reactor/selected_output.go -- setDisplacedRIB, clearDisplacedForSelected, clearDisplacedOwnerLocked -->
<!-- source: internal/component/bgp/reactor/selected_flush.go -- writeSelected, retireSelected -->
<!-- source: internal/component/bgp/reactor/selected_cleanup.go -- hasSelectedOwner, retireSelectedOwnerKind -->
<!-- source: internal/component/bgp/reactor/send_permission.go -- mayForwardOrRelay, filterForwardPermittedPeers -->
<!-- source: internal/component/bgp/reactor/origin_runtime.go -- endOwner, replayOrigin -->
<!-- source: internal/component/bgp/reactor/origin_registry.go -- retireTrackedLineage -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- withdrawNLRIBatch -->
<!-- source: internal/component/bgp/reactor/selected_origin.go -- selectOrigin, writeContext -->
<!-- test: internal/component/bgp/reactor/rib_slot_refresh_test.go TestDirectRecordReplayedAtSessionUpAndRefresh -->
<!-- test: internal/component/bgp/reactor/rib_slot_refresh_test.go TestSelectedWriteHeldBackOnDirectHeldSlot -->
<!-- test: internal/component/bgp/reactor/rib_slot_refresh_test.go TestDirectWithdrawalHandsPrefixBackToRIB -->
<!-- test: internal/component/bgp/reactor/rib_slot_refresh_test.go TestWithheldAndHeldForRIBAnswersStayDistinct -->

#### Shared ownership admission

Encoded and pre-encoded managed UPDATEs share the final writer's admission. The existing
`adjOut` table is bound to one Session and stores one current owner per native
route and outgoing ADD-PATH presence/ID. Forwarded owners retain stable source
identity and ingress path identity; local/config/API writes establish local
ownership. Explicit local withdrawals retain their authority, while automatic
RIB cleanup and sent replay carry captured ownership rather than impersonating
an operator.
Each key's entry is a slot of the table's own store: installing a key takes a
zeroed slot, from the slots its withdrawals freed or from a chunk of 256, so a
write allocates no object per key, and a reset of the table frees every chunk
with it.
<!-- source: internal/component/bgp/reactor/adj_rib_out_store.go -- adjRIBOutEntries, take, free, clear -->
<!-- source: internal/component/bgp/reactor/session_ownership_walk.go -- adjOutSectionWalk, recordNLRI -->
Each nonempty family section also checks the bound Session's negotiated family
intersection before changing ownership. The negotiated pointer is published under
`writeMu` during OPEN processing, so this check takes no peer or session read lock
inside the writer. A remote offer alone cannot authorize a family the local side
did not offer; mixed UPDATEs retain their supported sections, and the existing
negotiation rule still admits classic IPv4 when neither side advertises MP.

Policy output is filtered per withdrawal path before PATHS-LIMIT mutates its
counts. For source-bound writes, an original or synthesized withdrawal requires
an existing matching owner. Neither withdrawal reaches a destination that
never advertised the route or removes another owner's route.
Surviving legacy and MP sections are preserved. Removing every route from an
ordinary UPDATE produces no message, not an accidental End-of-RIB.

An owner withdrawal does not decide what a destination without ADD-PATH send
holds next, because only the RIB knows whether another candidate survives. So
when a recovery owner is registered (`request bgp rib recovery`), the writer
does not emit the withdrawal of a source-owned key at such a destination, either
a forwarded owner withdrawal (received or synthesized) or a bgp-rib lifecycle
removal. It records the key in the table's owed set instead: the destination
session, the family, and a copy of the destination-framed NLRI in announcement
framing, because the RIB is asked in that framing (`ribevents.RecoveryRequest`).
For a labeled or VPN family the withdrawal carries the RFC 8277 Section 2.4
Compatibility field where the announcement carried its label stack, and 0x800000
has the S bit clear, so the copy sets that bit and becomes a one-label stack
(`oweAnnouncementFraming`); the RIB's route key drops the stack, and the field
is set back to 0x800000 when the withdrawal is transmitted. The adj-out entry
keeps the old owner until the decision is written. The writer stages these owes
during its filter passes and applies them once after the last pass, and then
wakes the destination's recovery worker without blocking (a one-slot channel,
send or skip, because the owed set itself is the queue). A key the same body
also announces is not owed (RFC 4271 Section 4.3), and an originated
announcement of an owed key removes its record. With no recovery owner
registered, the withdrawal is written as before and one warning is logged per
destination session. A registered owner counts only for a source it receives:
when the compiled bus filter excludes the owner process from the owning source's
received UPDATEs (for example, an operator's `bus` override cutting `bgp-rib`
from that peer), the RIB holds none
of that source's routes, so its election is not the forwarder's and its answer
would only queue the withdrawal behind the source's later UPDATEs. The
withdrawal is then written as it stands, in order, and one warning per
destination session names the source and the `bus` override that fixes it
(`Session.recoveryOwedFor`). The writer takes this answer once per owning
source per write, under the write lock, and every key of the UPDATE, in both
filter passes, reads that one answer, so a filter change during a
write reaches the next write whole rather than splitting one UPDATE's keys
between owed and written (`adjOutWrite.recoveryOwedFor`). A departure is not subject to this test: the RIB's
own command owes its keys. A destination with ADD-PATH send keeps every path
and owes nothing.

The start of a long-lived period also asks for an election, because the route that a
destination holds became the least preferred one (RFC 9494 Section 4.4). The resend at that
moment, `request bgp rib source readvertise`, permits it (`replay-leave-to-election`). The
first row holds at every stale level and for every source. The others hold at stale level 2
or above, for a route whose source the recovery owner receives:

| Destination | What the resend does |
|-------------|----------------------|
| No ADD-PATH send, and an election owes the prefix already | Writes nothing. The election decides |
| No ADD-PATH send | Writes nothing and owes the prefix. The election sends another route, the same one marked, or the withdrawal |
| The same, while the end of the source's session is still being delivered | Writes the marked route and owes the prefix, because an election passes over that source until then. A withdrawal in its place is left to the election |
| ADD-PATH send with a PATHS-LIMIT | Writes it, and owes the prefix |
| ADD-PATH send without a limit | Writes it |

No refresh is ever left to an election.

A round can be in progress when the resend owes the prefix. The RIB then ranked the route
before its long-lived period began, so the resend moves the epoch of the record and that
round settles nothing. The next one asks again. A resend that is written records the stale
level that its offer stated in the digest of the slot, so an election that chooses the same
route afterwards writes nothing.
<!-- source: internal/component/bgp/reactor/replay_election.go -- resendElectionFor, oweResend -->
<!-- test: internal/component/bgp/reactor/rfc9494_replay_election_test.go TestLongLivedResendIsLeftToElection, TestResendWhileTheEndIsDeliveredIsWrittenAndOwed, TestResendDuringARoundAsksAgain -->

A later sibling, unrelated prefix or EOR is not a completion barrier for this
asynchronous election, including source removals admitted by marked policy
subsets. [`request quiesce`](../architecture/api/commands.md#quiesce-barrier-test-synchronization)
waits for the current session's owed decisions and pending destination-table
writes as well as its forwarding and replay work. A local takeover that removes
an owed record still waits for its replacement flush. The recovery worker's
stop alone does not settle the key. A destination reset clears its old
table's route-decision debt. Queued forwards still drain separately.
<!-- source: internal/component/bgp/reactor/session_ownership.go -- owesWithdrawal -->
<!-- source: internal/component/bgp/reactor/recovery_owed.go -- run, decide -->
<!-- source: internal/component/bgp/reactor/peer_sync_owed.go -- syncOwed, routeDecisionOwed -->
<!-- source: internal/component/bgp/reactor/ended_source_withdrawal.go -- withdrawAfterSourceEnd, endedPathsOf, endedWithdrawals, writeEndedWithdrawals -->
<!-- test: internal/component/bgp/reactor/ended_source_replaced_test.go TestReplacedRouteOfAnEndedSessionIsElected, TestReplacedRouteStaysAtAnAddPathClient, TestRouteSentAgainBeforeTheNextLossStays, TestReplacedRouteLeavesWhatTheClientWasSentSince, TestReplacedRouteMovesTheQuestionOfAnOwedPrefix -->
<!-- source: internal/component/bgp/reactor/retained_cleanup.go -- slotWithdrawalLimit, retireRetained, writeSlotWithdrawals -->
<!-- test: internal/component/bgp/reactor/ended_source_rails_test.go TestQueuedWithdrawalOutlivesTheSessionOfItsSource, TestLateWithdrawalReadsEachForm, TestSlowClientDelaysNoLateWithdrawal, TestSlowClientCostsNoOtherClientItsSession, TestBoundWithdrawalOutlivesTheSessionOfItsSource -->
<!-- test: internal/component/bgp/reactor/ended_source_withdrawal_test.go TestWithdrawalOutlivesTheSessionOfItsSource, TestLateWithdrawalLeavesOtherRoutes -->

A key keeps one record while it is owed, and every later owe merges into it,
so a round deciding the key never loses an owe made while it ran. The record
carries a set of excluded sources, an epoch that moves whenever a source is
excluded, the movers, and a done channel its waiters block on. A departure
(`recoverNLRIBatch`, the DOWN command bgp-rs sends) owes a key only where the
departed source owns the destination's entry through a session that is no
longer current. Where another source, the source's reconnected session, or
nobody owns it, nothing is owed, so an old DOWN never overwrites a newer route.
The departure's owe adds the departed source to the excluded set, and the
departure waits a short time for the records it owed (`joinDeparture`). It does not
wait for a client behind its replay fence, and for at most 5 seconds for one that reads
slowly. It then answers with a warning, `route.ErrWithdrawStillOwed`. The end of the
wait stops only the waiter: the worker still decides the records. A departure names only what its source still offered. A source can
withdraw a route and close its session before a forwarder passes the withdrawal
on. The engine then still applies the withdrawals of that UPDATE, and refuses its
announcements (`withdrawAfterSourceEnd`). It takes back only a slot that this
source filled before the UPDATE, on that session or an older one. The final writer
owes the slot to the election, or sends the withdrawal when no process answers
elections. A route that the UPDATE announces, also when it withdraws it too (RFC 4271
Section 4.3), replaced the version that a destination holds, and no departure names it
while Graceful Restart retains it. The older version is not always wrong: a source that
came back sends its whole table again, mostly unchanged. Only the RIB can tell, so
only an election replaces it:

| Destination | An older version of an announced route |
|-------------|----------------------------------------|
| Without ADD-PATH, an election runs | Owed to the election, which sends the retained version under its lease, another route, or the withdrawal. The round waits for the end of the source's session to be delivered, as described below |
| Without ADD-PATH, no process answers elections for that source | Stays. Nothing here knows whether another route takes the slot |
| With ADD-PATH, also under a PATHS-LIMIT | Stays. No election compares this path with the retained version, and a withdrawal would take away a path that Ze can still retain |

A slot that stays is settled later: by the departure of the source when no forwarder
retains the route, by the source's next announcement or withdrawal of it, or by the
purge of `bgp-rib` that ends the retention.

A version that the UPDATE itself or a later one put in the slot stays. When the key
is owed already, its epoch moves, so a round that asked the RIB before it applied the
UPDATE does not settle it. A forward that already waited in the queue of a destination, or that its
worker was writing when the source ended, is treated in the same way
(`Session.writeEndedWithdrawals`). These withdrawals always go through the queue of
each destination, behind the forwards that wait there, so the request that caused
them never waits for a destination. The cleanup after a stopped process does wait:
it serves the destinations in turn and gives each one 35 seconds
(`slotWithdrawalLimit`). It closes the session of a destination whose writer needs
longer, and no other. At an ADD-PATH
destination a departure owes per prefix: the RIB names
each identifier it sent for the source, and the writer withdraws only an
identifier that no current session owns. A forwarded withdrawal of an owed key
by a source that does not own it is dropped and recorded as a mover. A bgp-rib
replay of an owed key (ROUTE-REFRESH, `clear bgp rib out`) is refused and leaves
the record; the refusal is counted once per write on the destination's
owed-refusal counter.

The recovery worker is one goroutine per destination session. The FSM
Established callback starts it before the session publishes Established, and
its first round runs without a wake, so a key owed before it existed is never
stranded. Each round snapshots the owed set under the table mutex and clears
the movers, then captures and drains the source publication cuts, waits for the
RIB to apply its events, and asks the RIB about at most 500 keys of one family
at a time, each with its excluded set. A source whose received publication
failed was torn down by its delivery worker, and every key of the round
excludes it; the destination is not retired for it. The RIB's answer is staged
as one admission on the destination's forward worker, which decides each key
under `writeMu`. A key whose record left, belongs to another session, or
carries a newer epoch is not written. A key whose chosen candidate withdrew
it since the snapshot is left owed without writing that decision. A forwarded
or initial-replay announcement of an owed key is withheld and recorded as an
announcement mover: the drained round may still decide, but leaves the record
owed with an advanced epoch so the next round elects over the newer revision.
The newer bytes cannot bypass election or be overwritten by the older round.
A survivor whose source is still the same
live session is written whatever that session accepted since the round's cut:
an UPDATE of the key itself reaches the destination's writer on the forward
rail, as a mover before the admission or as a write after it, so traffic on
other keys never postpones the decision, and a busy survivor cannot hold a
replacement back. A key whose survivor's source session ended or
restarted since the round's receipt, or whose received publication failed, at
reconstruction or at the final writer, is owed again with that source excluded.
A survivor whose session has ended is sent when `bgp-rib` retains it, under a
write token of its lease, and passed over when it does not. While the end of that
session is still being delivered, the key is held where the destination already
has that source's path, any revision, and otherwise owed again with the source
excluded (ADD-PATH keys are never held). In both cases the key is noted, and is
owed once more when that delivery is over
(`docs/architecture/plugin/rib-storage-design.md`, "Source-DOWN replacement and
sent ordering"). Every other key is written: the first
survivor, in election order, that the destination's export policy permits, as
the new owner (a denied candidate is stepped past, never written), or the
withdrawal when no candidate survives or every one is denied. A route whose
export filter gives no answer and has `on-error reject` counts as denied here,
and so does one whose change Ze cannot build. The client usually holds a route
that is gone, and only the next route or the withdrawal takes that one away.
A
written decision removes its record when its epoch has not moved and no
announcement mover requires another round, completing its waiters; a table
reset drops every record and completes them too.
An admission that reaches the forward worker when the destination has no
Established session, or no connection, writes nothing and settles as
destination-closed; the worker then ends without resetting the session, because
that session is already closing and its close drops the owed set. Each staged
key holds a 4K read buffer until its write completes, and that pool is shared
with every session's reads, so a chunk can find it dry. A buffer shortage is
transient and costs time, never the session: the admission stops staging at
the first key with no buffer, writes the keys it staged, and leaves the rest
owed. After such a partial admission the next round runs at once; when the
first key already found no buffer, the worker waits 10 ms, doubling to 1 s,
and resets the destination only after 32 consecutive rounds decided nothing,
about 25 seconds plus the rounds' own time.

One round asks its filter questions one after the other and writes only when all
are decided, so it bounds what it loses to filters that do not answer. The time
of each question that ends without an answer counts against one allowance of
5 seconds (`filterAllowance`, `rpc.FilterUpdateTimeout`), whichever filter, route
or prefix it was for. Once it is spent, the round asks no plugin's filter again:
each further question fails at once, and that filter's own `on-error` applies. A
filter that is slow and answers costs nothing. The round waits for the allowance
and at most one more question, and the next round has an allowance of its own.
<!-- source: internal/component/bgp/reactor/filter_allowance.go -- filterAllowance -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- libraryCaller.CallFilter -->
<!-- test: internal/component/bgp/reactor/election_filter_test.go -- TestElectionPassesOverRouteItsFilterDidNotJudge, TestElectionStopsAskingFilterThatHangs -->

A refresh waits once as well, but it is a series of offers from `bgp-rib`, so its
allowance is a yes or no that travels with them (`bgptypes.ReplayFilters`). The first
question that reaches its time limit ends the asking for that offer, and the answer
says so. `bgp-rib` then asks each later offer of that refresh to skip the filters of
plugins (`docs/architecture/api/process-protocol.md`, "Update-route command and
admission results"). A question that fails sooner does not end the asking. A route
that no filter judged is neither sent nor withdrawn, unlike in an election, and the
offer fails with a cause of its own. A command of several UPDATEs goes on with the next
one. A resend that waits behind the forwards of its destination keeps the allowance,
because the worker asks the filters. The failure text says that a filter was not asked
only when no question of the offer reached it.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- staleStopsBatch, queueBehindForwards -->
<!-- test: internal/component/bgp/reactor/refresh_stale_rails_test.go TestReplayRailsNoteFilterThatHangs, TestQueuedResendCarriesItsAllowance -->
<!-- test: internal/component/bgp/reactor/group_unanswered_test.go TestRefreshNamesTheFilterThatHung -->
<!-- source: internal/component/bgp/reactor/filter_allowance.go -- refreshAllowance, noteUnanswered -->
<!-- source: internal/component/bgp/reactor/origin_intake.go -- AnnounceNLRIBatchResult -->
<!-- test: internal/component/bgp/reactor/refresh_filter_unanswered_test.go TestRefreshStopsAskingFilterThatHangs, TestRefreshOfReceivedRouteStopsAskingFilterThatHangs -->

Any other
admission the worker cannot decide resets the destination session. Every
teardown path seals the session, and sealing stops the worker without
waiting. `Peer.runOnce`'s deferred cleanup, after the down has been announced,
joins it. Every write that installs an owner also records the owner's source
session generation, which ownership equality ignores. A departure names the
generation of the session whose end it answers, and owes a key only where the
departed source's owner is that session or an older one; the record's
exclusion of the source keeps that bound (`exclude` merges two by their
maximum). So a newer session's route, live or retained by graceful restart, is
neither owed nor withdrawn by an older departure, and a source announcing the
key from such a session is lifted from the round's excluded set.
A destination whose peer advertised PATHS-LIMIT for an ADD-PATH send family
owes a limited election as well as departures. A send admission that refuses a
path at the bound, replaces a path of a contested prefix, or releases a slot of
one marks the prefix contested and, once the write commits, owes the prefix
with identifier zero, so it merges with any departure record of the same key.
The writer owes it through the write's ownership while it still holds the
table mutex (`adjOutWrite.owePathsLimitElections`): taking that mutex again
from the writer would park it forever with `writeMu` held. The round asks the
RIB with `RecoveryRequest.Limit` set to the peer's bound, read under `writeMu`,
and the admission plans the prefix from the paths the session holds
(`pathsLimitHeld`, under `writeMu` then the table mutex, the writer's order):
a held path the RIB still ranks keeps its identifier, an originated path is
pinned and keeps its slot, the first survivors that
are not pinned fill the remaining slots (a pinned path the RIB names among its
survivors is counted once, as its own slot, so no slot stays empty), the better
survivors are staged as announcements, and each demoted
identifier is staged as a demotion withdrawal, which may withdraw a current
owner's ADD-PATH path. `pathsLimitWithdrawFirst` moves the withdrawals ahead
of the announcements, so the peer never holds more than its limit. A lookup the
RIB cannot answer with a limit counts `ze_bgp_paths_limit_election_failed_total`
and retries without it, which decides the keys' departures as before; with no
recovery owner at all the contested prefix keeps its arrival-order paths and is
counted the same way.

A held path whose session ended is judged first by the departures in the owed
record. One that covers that session makes the path departed: it is withdrawn
whatever the RIB answers. An exclusion that an election made does not. Otherwise
the receipt of that session decides (`judgeEndedPath`):

| Receipt of the ended session | The held path |
|------------------------------|---------------|
| Open: the end is still being delivered | Pinned. The prefix is noted on the receipt, so the close asks for another election |
| Closed, and a process did not complete the delivery | Departed |
| Closed, and the electing process retains the session | Ranked with the others. It is pinned when the round excluded its source for an older session, because the RIB then did not rank it |
| Closed, and the electing process does not retain it | Pinned |

The writer checks a demotion of such a path again. It drops the withdrawal when
the round excluded the source for an older session, and the path's session is up
or its end is still being delivered (`recoverySpares`).
<!-- source: internal/component/bgp/reactor/session_paths_limit_elect.go -- owePathsLimitElections, pathsLimitHeld, classify, judgeEndedPath, planPathsLimitElection, queuePathsLimitElection, pathsLimitWithdrawFirst -->
<!-- source: internal/component/bgp/reactor/source_receipt_election.go -- heldSession -->
<!-- test: internal/component/bgp/reactor/election_limited_rank_test.go -- TestPathsLimitElectionRanksRetainedPath -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateBody -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- owesWithdrawal, stageMover, applyStaged -->
<!-- source: internal/component/bgp/reactor/adj_rib_out.go -- adjOutOwed, owe, exclude, removeOwed, dropOwed -->
<!-- source: internal/component/bgp/reactor/relay_recovery.go -- recoverNLRIBatch, oweDeparture, recoveryAdmission.admit, settle, admitRecovery -->
<!-- source: internal/component/bgp/reactor/recovery_owed.go -- recoveryWorker, run, stallWait, recoveryOwedFor -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- fwdBatchHandler, refuseClosedForwardDestination -->

Ordinary UPDATE sizing follows the final policy and next-hop result, after AIGP
stripping. A body that still fits goes directly to the existing writer without
another copy. A larger body is split with the destination's send-size limit and
ADD-PATH framing, without running export policy again. Each final chunk gets its
own ownership admission, PATHS-LIMIT accounting and sent receipt. A later split
error does not leave earlier accepted chunks pending indefinitely: they are
flushed before the error is returned, and a failed flush retires the connection.
<!-- source: internal/component/bgp/reactor/session_write.go -- writeOrdinaryUpdateBody -->

The message and withdrawn-route totals of a named commit's peer rows come from the
final writer's accepted output, not the number or shape of original grouped send
calls. Its existing ownership-record walk counts each final route in its actual
direction, so a policy-generated withdrawal is not reported as an announcement.
Suppressed and PATHS-LIMIT-withheld routes contribute no output count. A later
error retains the earlier accepted counts beside the refusal reason. These are
the same buffered-acceptance counts as sent callbacks. When the send then fails, the
row takes its counts back and states every route of that message as lost, because a
failed flush says nothing about which routes left.
<!-- source: internal/component/bgp/reactor/session_paths_limit.go -- updateSendCounts, commitUpdateSender -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- countedWrite, commitToPeer -->
<!-- source: internal/component/bgp/types/peer_report.go -- Wrote, Unwrite -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- recordSection -->
<!-- source: internal/component/bgp/reactor/session_ownership_walk.go -- recordNLRI -->

Duplicate suppression is performed under the final writer lock, after policy
and normalization, not by an API post-send record/forget bridge. Native semantic
keys deliberately omit labels, so local entries also retain exact NLRI evidence
when it cannot be recovered from that key. A label-only advertisement change
sends, an identical repeat suppresses, and a forwarded replacement puts its
digest in place of the local signature. Forwarded entries retain no attribute
block.

A received announcement leaves a digest in its slot: 32 bytes over the final
path attributes, the next hop and the route's GR/LLGR stale level, shared by
every route of one body section. Sibling NLRI, withdrawals, the MP length
encoding and the position of MP_REACH_NLRI do not contribute. A peer-up replay from
`bgp-rib` names the received message and no source receipt, and it leaves a digest
too. So does each re-send of the route in that slot, such as a refresh. Only a
recovery decision reads the digest of a slot with no receipt. A later write is a
repeat when it comes from the same received UPDATE (source, path, message ID,
receipt, import epoch, connection, session generation and revocation), the key
has no other candidate, and the digest and exact NLRI are equal. Only these
writes are compared, and every other one sends:

| Write | Compared with |
|-------|---------------|
| A live forward | A slot written by a stored-route relay marked `initial-update`: a peer-up replay, an interface flip or a policy reload. The replay fence admits a peer-up replay first, and the parked live copy then adds nothing |
| A stored-route relay marked `validation-change` (`rpc.StoredRoute.ValidationChange`) | The same slots. `bgp-rs` and `bgp-rr` relay a path when its import validation changes, and the fence parks that relay too behind a replay that can carry the path |
| A stored-route relay of an export policy reload (`relayReplay.policyReload`) | Any received slot |
| A selected write without `Refresh` | Any received slot of the same selecting process |
| A recovery decision | The slot of the elected revision. The revision alone is not enough, because a policy reload changes the attributes of a revision the peer already holds |

A refresh, an interface or neighbor flip, a peer-up replay and a relay a process
asks for (`relay-stored-route`) with no mark are always written. The reload mark
and the flip's own mark (`relayReplay.readvertise`) live in the engine and no
plugin request can set them. Only `validation-change`
comes from a plugin. A slot a selecting process holds is compared only with that
process's own writes and with a recovery decision: a live forward or a relay
takes it over by a write, so the selection cannot withdraw the route later. A
repeat from another received UPDATE with the same bytes is still sent.
<!-- source: internal/component/bgp/reactor/session_ownership_received.go -- comparesReceived, holdsReceived, holdsRecovered, readReceivedDigest -->
<!-- source: internal/component/bgp/reactor/session_ownership_walk.go -- recordNLRI -->
<!-- source: internal/component/bgp/reactor/reactor_api_relay.go -- relayLiveRun, relayReplay -->
<!-- test: internal/component/bgp/reactor/rfc4271_received_duplicate_test.go TestPolicyReloadRelaySendsOnlyChangedRoutes -->
<!-- test: internal/component/bgp/reactor/received_duplicate_rails_test.go TestValidationRelayAfterInitialRelay, TestReloadRelayTakesOverSelectedSlot, TestRecoveryDecisionKeepsSelectedSlot -->

Explicit diagnostic raw injection uses the same writer and ownership inventory,
but does not duplicate-suppress an admitted UPDATE. Both raw API forms obey the
session's export final: absent EBGP policy rejects, while absent IBGP policy
accepts. Rejection preserves accountable explicit withdrawals and EOR, projects
mixed UPDATEs to their explicit withdrawals, and suppresses opaque output before
it can reach the socket. The existing raw ownership preflight supplies that last
proof without a second walk. A complete recognized non-UPDATE control packet is
unaffected; uncertain framing or trailing bytes require an accepting final.
Raw's AS_SET diagnostic exception does not waive this export admission.
RFC 7607 Section 2 also applies to a raw UPDATE that Ze can parse (bytes it cannot
read as one UPDATE are not judged): the shared final writer scans
AS_PATH, AS4_PATH, AGGREGATOR and AS4_AGGREGATOR for an AS number of zero after
policy replacement. An offending announcement becomes a withdrawal; original
withdrawals and MP families survive with their negotiated ADD-PATH framing.
For a forwarded replacement, the writer copies the original manifest's path
identities into withdrawal spans before the transformation. Each output chunk
keeps its corresponding source identities, so ownership withdraws the actual
recipient path ID rather than mistaking a destination wire ID for an ingress
ID. The original manifest is restored and the temporary projection is released
after that write.
The rate-limited `doctor-bgp-as-zero-outbound` event identifies the peer and
attribute in `ze show doctor` and `ze show errors`; fix the route source or
export policy and send the corrected route again.
The scan reads only AS fields, leaving zero-valued NLRI descriptors and internal
unknown-AS sentinels alone. Receive-side RFC 7606/6793 discard rules are separate.
<!-- source: internal/component/bgp/reactor/session_rfc7607.go -- transmittedASZeroAttribute, writeASZeroAsWithdrawal -->
<!-- source: internal/component/bgp/reactor/forward_provenance_withdraw.go -- projectFwdWithdrawals, bindWithdrawalChunk -->
Its existing AIGP policy, PATHS-LIMIT admission and Label-Index normalization
remain in force. Accountable final bytes establish local ownership, so a remote
source cannot withdraw them.
Opaque bytes accepted by those policies are emitted and flushed before Ze seals
and closes that exact Session with a diagnostic safety reason. They produce no
invented sent-route or AIGP receipt. This is a local sender policy, not an RFC
7606 receiver obligation; it avoids maintaining a live session with unknowable
outbound history. Ordinary forwarding never falls back to opaque injection.
Recognized full-packet UPDATEs retain their existing header reconstruction;
other full packets with uncertain framing or trailing bytes retire after their
literal emission. Successful emission returns success even when followed by
this reset; a failed write or flush retains the actual transport error.

The table follows the ordered buffered frontier. Pending ownership is visible
only to serialized writer admission until a successful flush commits it. Any
write or flush failure invalidates it, seals the failed Session and closes that
connection without recursively taking `writeMu`; a replacement Session is not
retired by the old writer's failure.
Existing sent callbacks still follow successful buffered acceptance, before
flush; they do not prove successful TCP delivery. Their asynchronous RIB
projection is never consulted for ordinary ownership. Only successful flush
commits the frontier and pending AIGP receipts. A failed session's earlier
callback cannot by itself authorize replay or recovery on its replacement.
The callback borrows a typed `wireu.SentOrigin` view; its scalar source/local
fields are copied into the existing event payload. The optional received-ADD-PATH
sidecar owns its backing storage, so returning the writer transaction to its
pool does not recycle event data. No receipt map is created or cloned for an
ordinary forward, and arbitrary caller metadata is passed through unchanged.
<!-- source: internal/component/bgp/reactor/adj_rib_out.go -- adjRIBOut, announceSignature -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateGated, writeRawUpdateBody, flushWrites -->


---

## *Params Struct Design

### Consistent Types (Unicast, VPN, LabeledUnicast)

```go
type UnicastParams struct {
    Communities       []uint32  // Typed - packed at Build time
    ExtCommunityBytes []byte    // Raw - complex encoding
    OriginatorID      uint32    // Typed - simple fixed format
    ClusterList       []uint32  // Typed - simple fixed format
}
```

### FlowSpec Exception

```go
type FlowSpecParams struct {
    CommunityBytes    []byte   // Raw - pre-packed by config loader
    ExtCommunityBytes []byte   // Raw - complex encoding
    OriginatorID      uint32   // Typed - simple fixed format
    ClusterList       []uint32 // Typed - simple fixed format
}
```

**Why FlowSpec uses `CommunityBytes []byte`:**
1. FlowSpec routes are config-originated, low-volume
2. Config loader pre-packs once at load time
3. Build path passes through without repacking
4. Negligible optimization, but intentional design

**This does NOT affect route reflection** - received FlowSpec routes forward from their WireUpdate payload like everything else.

---

## Domain Objects vs Params

| Layer | Purpose | Example |
|-------|---------|---------|
| Domain Objects | Store route config | `PluginRoute`, `StaticRoute` |
| *Params | Build UPDATE message | `PluginParams`, `UnicastParams` |
| Update | Wire format container | `Update{PathAttributes []byte}` |

**Conversion functions in `internal/component/bgp/reactor/peer_static_routes.go`:**
```go
func toPluginParams(r PluginRoute, fam family.Family) message.PluginParams
func toStaticRouteUnicastParams(r StaticRoute, nf bool) message.UnicastParams
func toVPNParams(r VPNRoute) message.VPNParams
```
<!-- source: internal/component/bgp/reactor/peer_static_routes.go -- toPluginParams, toStaticRouteUnicastParams -->

The exotic MP_REACH families (MUP/VPLS/MVPN/FlowSpec/SR-Policy) share `PluginRoute`
/ `PluginParams`; their NLRI and family-specific attributes are pre-built by the
family plugin, so the message package carries no per-family domain object or builder
for them. (`message.FlowSpecParams` / `BuildFlowSpec` survive only for the chaos orchestrator
load generator, not the config/API route path.)

---

## Update Struct

The `Update` struct holds raw bytes ready for wire:

```go
type Update struct {
    rawData         []byte  // Full message for passthrough
    WithdrawnRoutes []byte  // Withdrawn prefixes
    PathAttributes  []byte  // Packed attributes
    NLRI            []byte  // Announced prefixes
}
```

All `Build*()` methods produce an `Update` with populated `[]byte` fields.

---

## Scratch Contract (Builder and Splitter)

The `UpdateBuilder` and `Splitter` own a **reusable scratch buffer** that backs every
variable-size `[]byte` they emit. Understanding this contract is mandatory before
modifying any `Build*` method or consuming a returned `*Update`.

<!-- source: internal/component/bgp/message/update_build.go -- UpdateBuilder, scratch, alloc -->
<!-- source: internal/component/bgp/message/update_split.go -- Splitter, Split -->

### Why scratch, not `make`

Every `Update.PathAttributes` and `Update.NLRI` is a wire-facing variable-size byte
slice. Per `ai/rules/architecture.md` ("No `make` where pools exist"), such
allocations must come from a bounded pool. The builder's `scratch` IS that pool: one
buffer per builder, sized to `wire.StandardMaxSize` (4096) on first use, grown on
demand for Extended Message peers.

### Lifetime invariant (MUST understand before using)

| Object | Valid from | Invalidated by |
|--------|-----------|----------------|
| `update.PathAttributes` | return of `Build*` | next `Build*` call on the same builder |
| `update.NLRI` | return of `Build*` | next `Build*` call on the same builder |
| Splitter chunk's `PathAttributes` | fires via `emit(chunk)` | return of `emit` callback (next chunk's build reuses scratch) |

**Consequence:** callers MUST consume the Update (WriteTo, copy out, or hand to
SendUpdate which copies internally) before the next `Build*` on the same builder,
and splitter callers MUST complete `emit(chunk)` before the callback returns.

### Grow semantics (stranded backings are safe)

`alloc(n)` on overflow does `make(newSize) + copy + swap`. Sub-slices returned before
the grow still reference the OLD backing; the new backing holds everything allocated
after. The old backing stays alive (GC-pinned by those sub-slices) until all emitted
Updates are discarded. A single `Update` returned from one `Build*` call may therefore
have `PathAttributes` and `NLRI` pointing to two different arrays -- this is memory-safe
and byte-correct. Treat slices as opaque; never assume they share backing.

### Callback-builder offset protocol

`BuildGroupedUnicast` (and `Splitter.Split`) emit multiple Updates per outer call,
all sharing a subset of scratch. To keep this safe without re-building shared
attributes per chunk:

| Region | Offset | Lifetime |
|--------|-------|----------|
| attrBytes (shared across all chunks in batch) | `scratch[0:A)` | Full outer-call duration |
| per-Update NLRI / chunk PathAttributes | `scratch[A:)` | Until the callback returns |

After each callback returns, the builder resets `off` to **A** (the end of the shared
attribute region), NOT to 0. The next chunk's bytes overwrite the previous chunk's
NLRI region but leave the shared attribute region untouched, so the next emitted
Update still has a valid `PathAttributes` pointing at `scratch[0:A)`.

### Who owns a builder/splitter

| Role | Owner | Scope |
|------|-------|-------|
| UpdateBuilder | Short-lived, one per build-group | Created, used for a batch of builds, discarded |
| Splitter | Long-lived, one per peer (or forward worker) | Created at peer up, retained across sessions |

Builders are cheap to allocate; splitters amortise scratch across millions of
split operations and should NOT be created per-call.

---

## Context-Dependent Encoding

Wire format depends on negotiated capabilities:

| Capability | Effect |
|------------|--------|
| ASN4 | 2-byte vs 4-byte AS numbers in AS_PATH and AGGREGATOR. Without it, a non-mappable AS number goes out as AS_TRANS and the real value goes in AS4_PATH or AS4_AGGREGATOR beside it (RFC 6793 Section 4.2.2) |
| ADD-PATH | Path ID prefix in NLRI |
| Extended Message | >4096 byte messages |

Every builder appends AS_PATH through `UpdateBuilder.appendASPath` and AGGREGATOR
through `UpdateBuilder.appendAggregator`, which add the RFC 6793 companion
attributes. `attribute.AS4PathFor` and `attribute.AS4AggregatorFor` answer
whether one is owed, and the forwarding rails in `wireu` ask the same two
functions.
<!-- source: internal/component/bgp/message/update_build.go -- UpdateBuilder.appendASPath, UpdateBuilder.appendAggregator -->

**Build path:** `UpdateBuilder.Ctx` contains pack context
**Forward path:** `WireUpdate.SourceCtxID()` vs the destination's `sendCtxID` determines zero-copy eligibility

---

## Route Grouping (adj-rib-out → Peer)

When sending routes from adj-rib-out, routes with identical attributes are grouped into single UPDATE messages:

```
adj-rib-out Routes → GroupByAttributesTwoLevel() → ASPathGroups → BuildGrouped*()
       ↓                      ↓                         ↓              ↓
  []*rib.Route         []AttributeGroup           Same AS_PATH    Multiple NLRIs
                             ↓                     per UPDATE       per UPDATE
                        []ASPathGroup
```

**Complexity reduction:** O(routes) → O(routes/capacity)

| Family | Builder Method | Notes |
|--------|---------------|-------|
| IPv4 unicast | `BuildGroupedUnicastWithLimit()` | Uses UnicastParams |
| IPv6/VPN | `sendGroupedMPFamily()` | Packs into MP_REACH_NLRI |

**Files involved:**
- `internal/component/bgp/rib/grouping.go` - `GroupByAttributesTwoLevel()`, `RouteGroup`, `ASPathGroup`
- `internal/component/bgp/reactor/reactor.go` - `sendRoutesWithLimit()`, `sendGroupedIPv4Unicast()`, `sendGroupedMPFamily()`
- `internal/component/bgp/message/update_build.go` - `BuildGroupedUnicastWithLimit()`
- `internal/component/bgp/message/chunk_mp_nlri.go` - `ChunkMPNLRI()` for MP family splitting

**Config:** `group-updates true` (default) in peer settings.

Configured static grouping chooses legacy batching only after resolving each
route's next hop, and only for actual IPv4-unicast routes with native IPv4 next
hops. Extended IPv4 routes, including next-hop self resolving to IPv6, and
labeled/VPN routes use their existing per-route builders instead. Each such
successful send is recorded independently; a refused route does not suppress
its usable siblings. Genuine legacy batches keep their all-or-nothing recording.
The IPv4-unicast test reads the route's family from `StaticRoute.Family`.
A legacy batch is written with its first route's attributes, so the grouping
key names every attribute the builder writes: the typed ones, the Prefix-SID,
the aggregator flag, and each raw attribute's code, flags and value in
configured order. Two routes that differ only in a raw attribute, such as a raw
AS_PATH holding an AS_SET, leave in separate UPDATEs, and the RFC 9774 send
guard withdraws only the route that carries the set.
<!-- source: internal/component/bgp/reactor/peer_static_routes.go -- routeGroupKey -->
<!-- test: internal/component/bgp/reactor/rfc9774_send_test.go TestRFC9774SendGroupedStaticRoutesKeepCleanTwin -->
<!-- source: internal/component/bgp/reactor/peer_static_wire.go -- sendStaticRoutesGrouped -->
<!-- test: internal/component/bgp/reactor/peer_static_group_next_hop_test.go TestStaticGroupedResolvedNextHopWire -->

The leaf governs every rail that sends several NLRIs to one peer, not the
adj-rib-out alone. `nlriUnitLen` turns it into framing, and the batch API rails
(`AnnounceNLRIBatch`, `WithdrawNLRIBatch`) and the LLGR readvertise rail each
read it there: with `group-updates false` a batch of N prefixes leaves as N
UPDATE messages carrying one prefix each.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- nlriUnitLen, announceBatchToPeers, withdrawBatchFromPeers -->

An announce or withdraw batch accepted while the peer's queueing gate is
closed (the peer is not Established, or its initial sync still runs) is
framed the same way when the sync drains it. The batch enters the peer's
`opQueue` one entry per NLRI, all under one hold of the peer's lock and each
carrying the batch number of the call that queued it, so no drain can take
part of it; and the queue takes the whole batch or, when its gate has opened,
none of it, which the rail then sends directly. Both drains build a run of
consecutive entries of one batch into the same pair of pooled build buffers
the direct write uses, the NLRIs in one and the attributes in the other, and
send it through the same splitter at the session's maximum message size: the
command decides the framing, never whether it arrived before or after the sync
ended. A run holds announcements or withdrawals, never both, and ends at an
entry another caller queued in between, so the queue's order holds and a
withdrawal never overtakes the announcement it follows. Where the direct write
refuses a whole batch the build buffers cannot hold, the drains send it in
pieces instead: a run ends before the NLRI that would overflow the NLRI
buffer. A run whose attributes do not fit the attribute buffer is built again
with its first route alone: when that fails too, the attributes alone
overflow, and the whole run is refused once, as the direct write refuses the
whole batch; otherwise its MP_REACH_NLRI or MP_UNREACH_NLRI was the cause, and
the run is halved until it fits. Only the piece that is finally built or
refused is logged and counted. With `group-updates false`, and for a route
queued on its own, every entry leaves alone. A failed send charges, and names
in its log line, only the routes of the run the split had not yet written.

A refused announcement withdraws the version the peer holds, on the direct write
and on both drains alike: the routes of a build that was refused, those whose next
hop does not resolve, and those the split had not yet written. The routes behind
it are still sent. In a drain, a next hop that does not resolve refuses the routes
its command queued together, and they are withdrawn as one run, normally in one
message. A drain also gives back what the refused origin had displaced, and the
refused version leaves the record of its participant, as on the direct write.
A participant's route enters that record when it is queued, and only if the queue
took it: a route that a full queue refuses is not recorded.
`bgp/structural-forwarding.md`, "Withheld routes are withdrawn", states which held
routes are spared.
<!-- test: internal/component/bgp/reactor/refused_review_test.go TestQueuedCommandRecordsWhatWasQueued -->
<!-- source: internal/component/bgp/reactor/queued_refused.go -- sendQueuedUnit, settleQueuedRefusal -->
<!-- test: internal/component/bgp/reactor/configured_origin_test.go TestRefusedQueuedRouteGivesTheRouteBack -->
<!-- source: internal/component/bgp/reactor/configured_refused.go -- refusedQueuedRunLocked -->
<!-- test: internal/component/bgp/reactor/configured_refused_test.go TestQueuedCommandWithoutNextHopIsWithdrawnInOneMessage -->
<!-- source: internal/component/bgp/reactor/origin_refused.go -- withdrawRefusedUpdate, withdrawRefusedRoutes, withdrawRefusedBatch -->
<!-- test: internal/component/bgp/reactor/origin_refused_test.go TestRefusedQueuedRouteWithdrawsHeldVersion, TestRefusedCommandWithdrawsHeldVersion -->
<!-- source: internal/component/bgp/reactor/peer_queued_announce.go -- queueAnnounceBatch, queuedAnnounceRunLocked, buildQueuedAnnounceLocked, queuedSendSentOctets, queuedUnitUnsentLocked -->
<!-- source: internal/component/bgp/reactor/peer_queued_withdraw.go -- queueWithdrawBatch, queuedWithdrawalRunLocked, sendQueuedWithdrawalRun, queuedWithdrawal.buildRun -->
<!-- source: internal/component/bgp/reactor/peer_rib_routes.go -- buildQueuedRoutesUpdate, logRIBRouteRefusal -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- queueAnnounceForPeerWithFallback, queueWithdrawForPeer, writeBatchWithdrawUpdate -->
<!-- test: internal/component/bgp/reactor/peer_queued_announce_test.go TestQueuedCommandBatchLeavesAsOneUpdate -->
<!-- test: internal/component/bgp/reactor/peer_queued_announce_test.go TestQueuedCommandBatchUngroupedPeer -->
<!-- test: internal/component/bgp/reactor/peer_queued_announce_test.go TestQueuedCommandNotSplitByDrain -->
<!-- test: internal/component/bgp/reactor/peer_queued_announce_test.go TestQueueAnnounceBatchGateAndCap -->
<!-- test: internal/component/bgp/reactor/peer_queued_announce_test.go TestQueuedCommandBatchFinalDrain -->
<!-- test: internal/component/bgp/reactor/peer_queued_announce_test.go TestQueuedRunHalvesWhenAttributesOverflow -->
<!-- test: internal/component/bgp/reactor/peer_queued_announce_test.go TestQueuedRunRefusedWholeWhenAttributesAloneOverflow -->
<!-- test: internal/component/bgp/reactor/peer_queued_announce_test.go TestQueuedFailedSendChargesOnlyUnsentRoutes -->
<!-- test: internal/component/bgp/reactor/peer_queued_announce_test.go TestQueuedRunIPv6MPReach -->
<!-- test: internal/component/bgp/reactor/peer_queued_announce_test.go TestQueuedRunAddPathIDs -->
<!-- test: internal/component/bgp/reactor/peer_queued_withdraw_test.go TestQueuedWithdrawCommandLeavesAsOneUpdate -->
<!-- test: internal/component/bgp/reactor/peer_queued_withdraw_test.go TestQueuedWithdrawCommandNotSplitByDrain -->
<!-- test: internal/component/bgp/reactor/peer_queued_withdraw_test.go TestQueuedWithdrawalOrderAcrossAnnounces -->
<!-- test: internal/component/bgp/reactor/peer_queued_withdraw_test.go TestQueueWithdrawBatchGateAndCap -->
<!-- test: internal/component/bgp/reactor/peer_queued_withdraw_test.go TestQueuedWithdrawalRunHalvesWhenMPUnreachOverflows -->
<!-- test: internal/component/bgp/reactor/reactor_api_batch_gate_test.go TestAnnounceBatchSendsRefusedAfterGateOpens -->
<!-- test: internal/component/bgp/reactor/reactor_api_batch_gate_test.go TestWithdrawBatchSendsRefusedAfterGateOpens -->

The announce batch retains an `announceTarget` containing both peer and Session.
Shared build facts include the destination family's ADD-PATH send mode from
`peer.sendCtx`; receive mode does not decide outbound NLRI framing. Every split
chunk goes through that captured Session, with the batch's replay flag, rather
than moving to a replacement connection during the send.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- announceTarget, announceFactsFor, announceBatchToPeers -->
<!-- source: internal/component/bgp/reactor/peer.go -- addPathFor -->
<!-- source: internal/component/bgp/reactor/peer_send.go -- sendUpdateWithSplit -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- the config-driven sync reads the same leaf -->

---

## Cross-Peer Update Groups

Update groups are an orthogonal optimization that sits above route grouping. Where route grouping packs multiple NLRIs into a single UPDATE for one peer, update groups share a single UPDATE build across multiple peers.

### GroupKey

Each established peer is assigned a GroupKey combining two fields:

| Field | Source | Purpose |
|-------|--------|---------|
| `CtxID` | `peer.sendCtxID` (ContextID) | Encodes all encoding-relevant capability differences: ASN4, ADD-PATH mode, Extended Message, Extended Next Hop, iBGP/eBGP, and ASN values |
| `PolicyKey` | Currently `0` for all peers | Reserved for future per-peer outbound policy differentiation |

Peers with the same GroupKey produce bit-identical UPDATE wire bytes for the same route set and can share a single build.
<!-- source: internal/component/bgp/reactor/update_group.go -- GroupKey struct, CtxID and PolicyKey fields -->

### Group Lifecycle

The reactor maintains an `UpdateGroupIndex` that maps GroupKey to a set of member peers:

| Event | Action |
|-------|--------|
| Peer session established | Reactor calls `updateGroups.Add(peer)` using the peer's `sendCtxID` |
| Peer session closed | Reactor calls `updateGroups.Remove(peer)` before clearing encoding contexts |
| Group becomes empty | Group entry is deleted from the index |

The index is a simple map with no goroutines or channels. It is accessed only from the reactor event loop.
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- Add on established, Remove on closed (before clearEncodingContexts) -->
<!-- source: internal/component/bgp/reactor/update_group.go -- UpdateGroupIndex, Add, Remove -->

### Group-Aware Build Path (AnnounceNLRIBatch / WithdrawNLRIBatch)

When update groups are enabled, the batch API groups peers by build-equivalent parameters (encoding context, next-hop resolution, AS_PATH form, and the peer's `group-updates` leaf) and builds the UPDATE once per parameter set. All peers sharing those parameters receive the same pre-built wire bytes.

The parameter set is `announceFacts`, and both rails use it. It is the argument set of the build AND the map key that forms the group, so a per-peer fact the build reads is a fact the key holds. A peer carrying `group-updates false` therefore cannot share a build with a peer that packs: the two receive a different number of messages from one batch.

The Prefix-SID field holds the operator's `propagate-srv6-prefix-sid` leaf, not
the resolved answer to "does this peer keep the attribute", and the four rails
in `forward_prefix_sid.go` carry the leaf for the same reason: the key holds
what the builder is given. An internal peer keeps the attribute whatever the
leaf says (RFC 8669 Section 8), so two internal peers differing only in the
leaf build the same bytes twice. That costs one build, and a key that said
something other than the builder's argument would be the defect the struct
removes.
<!-- source: internal/component/bgp/reactor/forward_prefix_sid.go -- the rails carry the leaf -->
<!-- test: internal/component/bgp/reactor/announce_facts_partition_test.go TestAnnounceFactsPartitionUpdateGroups -->

The withdraw rail had a `withdrawFacts` of its own, carrying three fields, while a withdrawal was a bare MP_UNREACH_NLRI and nothing but the framing could tell two peers apart. A withdrawal now carries attributes (below), so every per-peer decision that shapes an announce's attribute block shapes a withdrawal's too. `withdrawFactsFor` leaves the attribute-shaping fields zero for a unicast withdrawal, which carries no attributes whatever the peer answers, so those peers still share one build.

When disabled or when each peer has a unique context, the code falls back to per-peer building with no behavior change.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- groupsEnabled check, announceFacts, withdrawFactsFor -->

### Local Duplicate Evidence in the Shared Adj-RIB-Out

RFC 4271 Section 9.2: "A BGP speaker SHOULD NOT advertise a given feasible BGP route from its Adj-RIB-Out if it would produce an UPDATE message containing the same BGP route as was previously advertised."

Every output rail records through the same final writer. Local advertisements
retain their attribute signature, and received ones a digest ("Shared ownership
admission" above). For an ordinary selected announcement, the writer admits the
issued origin or the source lease, applies
export policy and checks negotiated path admission. It compares the final
normalized attributes, next hop and exact outgoing NLRI with the installed
slot on that Session. The slot must belong to the same selecting process
incarnation and original selected key. If the evidence is readable and equal, the slot keeps its
sent-message receipt and its index membership. The writer advances the
selection to the current revision and attempt, and retires displaced sibling
slots. Before writing or retiring a slot, the writer rejects a request older
than that process incarnation’s installed revision for the original key.
For equal output it rechecks the accepted source and the deciding RIB after
export, then checks the request and the issued origin lease or the source lease
before advancing the slot. The retained advertisement adds no UPDATE, sent event or wire credit.

The selecting process receives `SelectedUnchanged` when an eligible origin or
received route survives without another announcement. An explicit `SelectRoutesInput.Refresh`
replays the eligible route and returns `SelectedWritten` after its actual
announcement. The route follows the same export checks with either basic or
enhanced refresh. An ordinary request during a refresh still compares the
installed slot. Policy exclusion retires prior output and returns
`SelectedSuppressed`.

| Question | Answer |
|----------|--------|
| What is the key | Registered native semantic identity plus outgoing ADD-PATH presence/ID; VPN RD is included and labels/Compatibility are excluded |
| What is compared | The final normalized attribute signature plus exact native NLRI evidence where the semantic key loses wire bytes; MP_REACH payload and its length octets do not make an individual route depend on batch size; for a received route, the digest of the same received UPDATE |
| What empties it | An admitted withdrawal removes its route; a session retirement invalidates the whole table |
| What is never duplicate-suppressed | An authorized withdrawal, an admitted batch carrying `NLRIBatch.Replay`, an explicitly requested selected refresh, the relay of an interface or neighbor flip, and a stored-route relay with no mark |
| What an operator sees | A session debug line naming the peer and suppressed path count, plus the per-peer counter `ze_bgp_adj_rib_out_suppressed_total{peer,network_instance}` on `/metrics` (`"default"` for the default instance, alongside `ze_rib_routes_out{peer,network_instance}` in `bgp-rib`; `docs/guide/monitoring.md`, "Adj-RIB-Out Silences") |

`Replay` keeps an admitted resend reaching the wire instead of satisfying a
refresh with duplicate suppression. It is not ownership authority. A replay
(the resend of `clear bgp rib out`, the answer to a ROUTE-REFRESH, the
Configured phase of the selected refresh) carries the stored sent-message
receipt and preserves the current owner and revision. A condition-flip rebuild
of a direct row (`refeed-local`) also carries the stored sent-message receipt
and preserves the current owner, but it is not a replay: the final writer sets
the path record's revision to the rebuild's own receipt, and the RIB's row
takes the new body, the new next hop and that receipt. For replays, preserving
owner and revision holds on both rails a replay can take: a
route the originate gate first judged is rebuilt on the announce rail, and a
received route is relayed through the forwarding transformation of its source
with every item fenced on the same receipt (`forwardSourceInfo.fenceHeld`,
[core design](core-design.md), "Policy Filter Chain"). Deliberate peer-up replay instead carries the
captured new-Session initial-sync token and explicit local or source/path origin;
it may populate only an empty slot while that initial phase remains open.
A forwarded peer-up replay also carries `initial-source-message`
(`NLRIBatch.InitialSourceMessage`), the received message ID of the source route
it restates. `sendBatchUpdate` writes it into the owner the Adj-RIB-Out entry
records, so a later election of that same revision with the same attributes is
recognized as held and writes nothing; `AnnounceNLRIBatch` refuses a forwarded initial replay that
carries message zero, and the update parser refuses the key on a local replay.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- sendBatchUpdate, AnnounceNLRIBatch -->
See [replay cursor](bgp/replay-cursor.md) for the distinct initial and refresh receipts.

Cursor replay clears prior cursor state before its first group and after its
last group. Each emitted command carries `meta["replay"]` (`true` for refresh
replays, `"drain"` for graceful-shutdown drain replays; decoded by
`replayFromMeta` into `bgptypes.ReplayKind` across both `update text` and
`update hex`, refusing any other value), the captured sent message-ID receipt
and the group's stale level when present. Receipts travel as lossless decimal
strings; stale replay or cleanup cannot overwrite a newer writer owner. Replay
preserves the existing ownership and revision because the projection ignores
replay feedback. ADD-PATH framing remains explicit even for identifier zero:
`formatCursorCommands` emits `path-information` whenever the stored route has
ADD-PATH enabled.
The existing sent event also retains the stable source-Peer incarnation and
received path identity needed when destination encoding removed it. Its scalar
origin is body-common; extra family/announcement ordinals are emitted only for
received ADD-PATH paths. Source attributes are not copied into the writer table.
The sent receipt also carries three send-scoped boolean scalars populated under
`writeMu` (`ConfigStatic`, `NextHopSelf`, and `Selected` from the installed path
record's selected output state), copied directly onto `types.RawMessage` without
allocating a generic metadata map.

For `ReplayDrain` writes, `Session.writeUpdateBody` applies `f(U, scope)` once
per write from the single scope loaded under `writeMu`. When `f`'s change under
the active scope equals its change under `scope.Replaced`, the writer withholds
the duplicate replay before `ownership.filter` (RFC 4271 Section 9.2) and counts
its announced NLRIs in `Peer.drainWithheld`; when the active scope equals its
own `Replaced` (initial epoch 0), `ReplayDrain` is demoted to `ReplayRefresh`.
If `f(U, scope)` grows a near-maximum UPDATE past `len(s.writeBuf.Buffer())`,
the writer copies `U` into a pooled buffer, releases the `adjOut` mutex first
to prevent re-entrant deadlock, and splits `U` (not `f(U)`) via
`message.Splitter` at `maxSize - g`. On splitter refusal (`*NLRITooLargeError`,
`ErrAttributesTooLarge`, `ErrMPOverheadTooLarge`, or framing error), only the
oversized NLRI or refusing section goes out unchanged with a warning and
`Peer.drainSentUntagged` count (announced NLRIs only), while remaining sections
re-enter the normal split path so every fitting route still goes out drained.
Whenever `f` modifies the wire attributes, the sent event carries the undrained
attribute block `U` beside the drained wire body so `ribOut` keeps `U`.
<!-- source: internal/component/bgp/types/types.go -- ReplayKind, ReplayKindFromMetaValue -->
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- replayFromMeta -->
<!-- source: internal/component/bgp/reactor/drain.go -- splitAndWriteDrainUpdate, isolateDrainOversizedNLRI, isolateDrainRefusedSection -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateBodyWithDrain -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay.go -- resendGroupsWithCursor, formatCursorCommands -->

A replayed command carries `path-information <id>` only when the stored route
was received with ADD-PATH, never because its path-id is non-zero.

RFC 2918 Section 4: "Otherwise, the BGP speaker shall re-advertise to that peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound route filtering policy." That "shall" is why the refresh rail outranks Section 9.2 here. Until 2026-09-14 `sendRoutes` set no marker, so a refresh on an up session sent the RFC 7313 BoRR and EoRR with no UPDATE between them, and RFC 7313 Section 4 has the receiver purge on the EoRR every route the BoRR marked stale: the refresh withdrew the family instead of restoring it. `test/plugin/plugin-refresh.ci` is the recording.

Selected output's marker operation uses the captured peer owner and Session,
the same selecting process token and destination lock as its route writes.
The socket completion observer records successful EOR per connection epoch,
so the GR advertised by our own OPEN gates BoRR independently of remote GR.
Its family boundary is the captured Session's negotiated OPEN intersection.
Encoding IDs can be shared by sessions with different family sets and grant
no EOR completion authority for a family absent from that Session.
A cleared initial-sync flag is no EOR evidence. Only a canonical sole empty
MP_UNREACH (normal or extended length) or classic empty UPDATE completes it;
malformed raw diagnostic frames remain sendable without unlocking BoRR.
The deciding worker brackets its own replay and awaits every final receipt;
ordinary replay scheduling remains the selecting plugin's responsibility.
A successful Begin also leaves one engine-owned obligation for that negotiated
family on the exact Session and selecting process incarnation. Only a successful
End from that incarnation clears it. The bounded, immutable Session snapshot
lets process cleanup skip unrelated busy connections without waiting on them.
If the process ends between calls, its existing generation cleanup retires and
joins the original connection, even for an empty replay. Source-specific route
revocation does not retire a healthy process's unfinished refresh. A new Session
starts with no history, and a successor cannot overwrite or complete an older
incarnation's pending Begin.

For a peer whose compiled bus filter sets `rib from disable` (including a
route-server client with `rib from disable`), `bgp-rib` does not feed the peer,
so the reactor answers both received normal ROUTE-REFRESH (`handleRouteRefresh`)
and locally initiated `clear bgp rib out` in the network instance of the command
(`ResendRIBFromDisabledPeersInInstance`) directly through
`ResendDirectAndConfiguredForPeer`. When Enhanced Route Refresh is negotiated,
`Session.sendEngineRefreshMarker` emits BoRR before and EoRR after the resend
under the internal `engineRefreshHolder` sentinel, which no plugin can overwrite
or end and which session teardown clears. Inside the bracket, the reactor
resends configured static routes and `default-originate` (skipping any prefix
currently held by a standing direct route), followed by all standing direct
routes in `directOriginTable`. When a direct route cannot be sent, the reactor
resends the route that stands in for it, an older direct one or a configured one,
before EoRR. A static route first sent by a refresh is withdrawn when a reload
removes it, like any other.

A refresh asked for before Ze sent the End-of-RIB of its family is refused by the
same BoRR gate, and the reactor keeps it instead of sending routes with no BoRR.
The gate and the record of the kept family share one hold of the session's
writer, on the state of that connection, so a family is kept once and goes with
the connection. The write that completes the End-of-RIB wakes the peer's
readvertise worker, which sends the whole answer: BoRR, routes, EoRR. A raw
End-of-RIB wakes it too, because the frame on the socket is what counts. Only a
kept answer leaves from the worker. Any other refresh is still answered from
`handleRouteRefresh`, and `Session.engineRefreshMu` keeps two answers of one
session from mixing. `clear bgp rib out` lists the kept families under
`postponed`.
<!-- source: internal/component/bgp/reactor/refresh_postponed.go -- postponeEngineRefreshHeld, wakePostponedRefresh, answerPostponedRefreshes -->
<!-- test: internal/component/bgp/reactor/rfc7313_rib_from_disable_before_eor_test.go TestRFC7313RIBFromDisableRefreshWaitsForEndOfRIB -->
<!-- source: internal/component/bgp/reactor/refused_give_back.go -- refreshGivenBack -->
<!-- source: internal/component/bgp/reactor/peer_static_wire.go -- refreshStaticRoutesWhere, recordStaticWireSent -->
<!-- test: internal/component/bgp/reactor/rib_slot_refresh_test.go TestRefreshSendsTheConfiguredRouteBehindARefusedOne -->
<!-- test: internal/component/bgp/reactor/refused_review_test.go TestRefreshedStaticRouteCanBeRemoved -->
<!-- source: internal/component/bgp/reactor/selected_refresh.go -- SelectRefresh, sendEngineRefreshMarker -->
<!-- source: internal/component/bgp/reactor/selected_refresh_owner.go -- selectedRefreshPending, selectedRefreshHolder, engineRefreshHolder, recordSelectedRefreshHolder -->
<!-- source: internal/component/bgp/reactor/reactor_rib_refresh.go -- ResendDirectAndConfiguredForPeer, ResendRIBFromDisabledPeers, ResendRIBFromDisabledPeersFamily -->
<!-- source: internal/component/bgp/reactor/session_handlers.go -- handleRouteRefresh -->
<!-- source: internal/component/bgp/reactor/selected_cleanup.go -- retireSelectedOwner -->
<!-- source: internal/component/bgp/reactor/selected_refresh_eor.go -- complete -->
<!-- test: internal/component/bgp/reactor/rib_slot_refresh_test.go TestReactorAnswersRefreshForPeerRIBDoesNotFeed -->
<!-- test: internal/component/bgp/reactor/rfc2918_rib_from_disable_test.go TestRFC2918ReactorReAdvertisesAdjRIBOutOnRefreshForRIBFromDisablePeer -->
<!-- test: internal/component/bgp/reactor/rfc2918_rib_from_disable_test.go TestRFC7313ReactorBracketsRefreshWithBoRRAndEoRRForRIBFromDisablePeer -->

Config-driven initial sync, transaction sends and API origination all establish
local ownership at the same final boundary. The old API-only post-send record
and pre-send forget bridges no longer exist.
<!-- source: internal/component/bgp/reactor/adj_rib_out.go -- adjRIBOut, announceSignature -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- beginAdjOut, allow, recordSection -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay.go -- resendGroupsWithCursor -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- sendRoutes -->

### A Withdrawal Names a Route This Connection Advertised

RFC 4271 Section 4.3 identifies a withdrawn route by its destination, "which unambiguously identifies the route in the context of the BGP speaker - BGP speaker connection to which it has been previously advertised."

A connection that has advertised nothing has no route for any withdrawal to name, so the API rail names no route to such a peer. The condition is about the CONNECTION, not about the route: once the connection has carried one UPDATE that makes any destination reachable, every later withdrawal is written, whether or not the peer holds the route named. A key-based rule would be a different rule and a wrong one, because an operator withdrawing a route the peer never received is telling a peer it must not hold it, and RFC 4271 Section 9.1.2 has the receiver ignore a withdrawal for a route it does not have.

The peer receives NOTHING, whatever the family. With the routes removed a withdrawal has nothing left to say, so no UPDATE is written, not even one carrying the path attributes a FlowSpec withdrawal would have carried. No RFC asks a speaker to send such an attributes-only message, and ExaBGP does not: at the pinned f9bfb853b, `UpdateCollection._mp_family_messages` yields nothing for a withdrawal while `include_withdraw` is False and nothing is announced, and its `qa/api/api-flow.ci` records no attributes-only frame. ExaBGP 4.2 did send one, which `test/exabgp-compat/old-4.2/api-flow.ci` carries as an allowance.

A withheld withdrawal writes nothing, so it does not arm the connection either: a second withdrawal is withheld exactly as the first was.

| Question | Answer |
|----------|--------|
| Where the state lives | `Session.advertised`, so a new connection starts unset and there is nothing to clear at teardown |
| What arms it | Any UPDATE carrying NLRI or MP_REACH_NLRI, written at any of the three points a message reaches the socket. A route the RIB forwarded arms it exactly as an API announce does |
| What does not arm it | An End-of-RIB (RFC 4724 Section 2) and a pure withdrawal: neither makes a destination reachable |
| What an operator sees | A warning on `subsystem=bgp.routes` naming the peer, the family, the count and the RFC section; the per-peer counter `ze_bgp_adj_rib_out_withheld_total{peer,network_instance}` on `/metrics`, beside the suppressed one; and `route.ErrWithdrawWithheld` on the command's answer, naming every peer it was withheld from |

The answer is a WARNING and never a failure. The command did what it asked for, so `send bgp <selector> update text ... mp <family> del <nlri>` still answers `done` with the reason in its warnings. A zero UPDATE count with a bare `done` and no reason is the silent no-op this rail exists to avoid.

A direct withdrawal on an ARMED connection whose slot is currently held by the RIB's selected route (with no standing direct route) is a separate condition: it is counted in `adjRIBOut.heldForRIB` (`HeldForRIBCount()`), published per peer as `ze_bgp_adj_rib_out_held_for_rib_total{peer,network_instance}` on `/metrics`, logged at Info via `logWithdrawHeldForRIB`, and returned as a wrapped `route.ErrWithdrawHeldForRIB` rather than `route.ErrWithdrawWithheld`.

ExaBGP has the same asymmetry, reached another way: `include_withdraw` starts False for each session and becomes True only when the first update pass exhausts, and its packing layer drops every withdrawn NLRI while it is False. `api-fast` is the recording: the withdrawal its first burst writes never reaches the wire, and the one its second burst writes does.
<!-- source: internal/component/bgp/reactor/session_write.go -- Session.advertised, noteAdvertised, bodyIsReachable -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- withdrawBatchFromPeers, logWithdrawWithheld, logWithdrawHeldForRIB -->
<!-- source: internal/component/bgp/reactor/adj_rib_out.go -- HeldForRIBCount, recordHeldForRIB -->
<!-- source: internal/component/bgp/reactor/reactor_metrics.go -- exportAdjRIBOutCounters -->
<!-- test: internal/component/bgp/reactor/adj_rib_out_metrics_test.go TestAdjRIBOutSuppressedAndWithheldScraped -->
<!-- test: internal/component/bgp/reactor/adj_rib_out_metrics_test.go TestAdjRIBOutHeldForRIBScraped -->
<!-- test: internal/component/bgp/reactor/rib_slot_refresh_test.go TestWithheldAndHeldForRIBAnswersStayDistinct -->

### What a Withdrawal Carries

RFC 4760 Section 4: "An UPDATE message that contains the MP_UNREACH_NLRI is not required to carry any other path attributes." Both shapes are conformant, so the rail that writes the withdrawal, and then the family, decide which one Ze sends.

A withdrawal is written by one of two rails. The direct rail writes a local withdrawal command as its producer wrote it. This is the rail of a producer whose bus `rib` block says `to disable`, which bypasses the RIB, such as a migrated ExaBGP script. The RIB's selected writer writes the withdrawal the RIB elects once a route has no replacement. That withdrawal belongs to the election, not to one command, so it carries no attributes. A producer that leaves `to enable` has chosen the RIB's output, and its withdrawal takes the RIB's shape.

| Family | Direct rail | RIB's selected writer |
|--------|-------------|-----------------------|
| IPv4 unicast | Withdrawn Routes field (RFC 4271 Section 4.3), no path attributes | Withdrawn Routes field, no path attributes |
| IPv6 unicast | Bare MP_UNREACH_NLRI, no other path attributes | Bare MP_UNREACH_NLRI |
| Every other family | MP_UNREACH_NLRI plus the block `planBatchAttrs` plans for an announce: the caller's own attributes, the well-known mandatory ORIGIN and AS_PATH, the RFC 4271 Section 5.1.5 LOCAL_PREF toward an internal peer. No NEXT_HOP (next section) | Bare MP_UNREACH_NLRI |

On the direct rail, unicast is bare because the Withdrawn Routes field carries no attributes, and the IPv6 unicast withdrawal is the same withdrawal in the RFC 4760 encoding: the AFI must not decide what `withdraw <prefix> next-hop X local-preference 200` means. ExaBGP splits them at the same seam.

Until 2026-09-06 every direct withdrawal took the bare shape, so `send bgp <selector> update text <attributes> nlri <family> del <nlri>` was acknowledged and the attributes never reached the wire.

The rail is chosen by the producing bus participant's compiled `rib to` setting: a producer with `rib { to disable; }` writes directly to the peer on the direct rail, while a producer with `rib { to enable; }` (the default) enters the RIB's origin intake whenever the destination peer has an ordinary owner that takes origin intake, and takes the direct rail when no such owner feeds the peer (`docs/architecture/api/architecture.md`, Design decisions). Within a `rib { to enable; }` command the rail is chosen per NLRI and per destination peer: an NLRI that carries an explicit `path-information`, 0 included, takes the direct rail toward a peer whose ADD-PATH capability offers send for its family, so RFC 7911 Section 5's prefix and Path Identifier stay the unit on the wire, while the rest of the command enters the RIB's origin intake; its withdrawal takes the same rail and leaves as that peer's direct-rail withdrawal shape (same page, the 2026-12-08 decision).
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- buildBatchWithdrawUpdate, planBatchAttrs -->
<!-- source: internal/component/bgp/reactor/origin_intake.go -- originPathRail -->
<!-- source: internal/component/bgp/reactor/origin_path_rail.go -- writePathIDAnnounce, writePathIDWithdraw -->
<!-- source: internal/component/bgp/reactor/selected_flush.go -- writeSelectedWithdrawal -->
<!-- source: internal/component/bgp/reactor/origin_intake.go -- offerOriginBatch -->

### No NEXT_HOP Beside MP_REACH_NLRI

RFC 4760 Section 3: "An UPDATE message that carries no NLRI, other than the one encoded in the MP_REACH_NLRI attribute, SHOULD NOT carry the NEXT_HOP attribute." Ze follows it for every multiprotocol family, on every rail. Only IPv4 unicast with an IPv4 next hop carries its routes in the body NLRI field, so only that UPDATE carries the RFC 4271 Section 5.1.3 NEXT_HOP (`BuildUnicast`, `packGroupedAttributes`, and the IPv4 unicast arms of `planBatchAttrs`). Every other UPDATE, announcement or withdrawal with attributes, carries its next hop in MP_REACH_NLRI alone: the message builders (`BuildVPN`, `BuildLabeledUnicast`, `BuildEVPN`), the `nlri/mvpn` and `nlri/mup` config parsers, the MUP announce encoder, and the API rail (`planBatchAttrs`).

ExaBGP 6.0 at the pin sends the same bytes: its MP messages are packed with `without_next_hop=True` (`UpdateCollection`, `pack_attribute`). Its 4.2 and 5.0 branches sent the attribute for MPLS-VPN, labeled unicast, MCAST-VPN and MUP, so the `old-*` copies of those cases carry an observed allowance.

Until 2026-10-20 Ze kept the attribute for MPLS-VPN, labeled unicast, MCAST-VPN and MUP through `family.Family.LegacyNextHop`, as a compatibility deviation pinned by the ported ExaBGP fixtures. MPLS-VPN dropped it on 2026-10-20 and the other three on 2026-10-21, by owner decision (full RFC correctness), and the declaration went with them. `BuildEVPN` had written it for any IPv4 next hop too, against the declaration that EVPN carried none; it writes none now.
<!-- source: internal/component/bgp/message/update_build_vpn.go -- BuildVPN -->
<!-- source: internal/component/bgp/message/update_build_labeled.go -- BuildLabeledUnicast -->
<!-- source: internal/component/bgp/message/update_build_evpn.go -- BuildEVPN -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- planBatchAttrs -->

### Group-Aware Forward Path (ForwardUpdate)

When forwarding a received UPDATE to multiple peers, the forward path caches the per-context body computation. For peers sharing the same destination context, the context compatibility check and any re-encoding happen once. The cached result is reused for all group members.
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- fwdBodyCache, fwdBodyCacheKey -->

### Env Var Gating

Update groups are controlled by `ze.bgp.reactor.update-groups` (boolean, default `true`). The reactor reads this at startup via `NewUpdateGroupIndexFromEnv()`. When false, the `UpdateGroupIndex` reports disabled and all group-aware code paths fall back to per-peer behavior.

ExaBGP migrated configs inject `update-groups false` in the environment reactor block to preserve ExaBGP's per-peer UPDATE semantics.
<!-- source: internal/component/bgp/reactor/update_group.go -- NewUpdateGroupIndexFromEnv, Enabled -->
<!-- source: internal/exabgp/migration/migrate.go -- injectUpdateGroupsDisabled -->

### Relationship to Route Grouping

| Concept | Scope | Config | Purpose |
|---------|-------|--------|---------|
| Route grouping | Within one UPDATE for one peer | `group-updates` per peer | Pack multiple NLRIs with identical attributes into one UPDATE |
| Update groups | Across peers | `ze.bgp.reactor.update-groups` global | Build UPDATE once, send to all peers with same encoding context |

Both optimizations can be active simultaneously and are independent.

---

## Summary

```
┌─────────────────────────────────────────────────────────────────┐
│                    BUILD PATH (Local Origination)               │
│                                                                 │
│  Config → PluginRoute → PluginParams → BuildPlugin()           │
│                ↓              ↓               ↓                 │
│        plugin-built NLRI  (pass-through)  Update{[]byte}        │
│                                                                 │
│  Volume: Low (tens of rules)                                    │
│  Optimization: Plugin pre-builds NLRI + attrs at config time    │
└─────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────┐
│                    FORWARD PATH (Route Reflection)              │
│                                                                 │
│  Receive → WireUpdate{payload, sourceCtxID} → contexts match?   │
│                        ↓                          ↓             │
│         Route stored in RIB       YES: forward the payload      │
│         (it holds no wire cache)  NO:  rebuild for destCtxID    │
│                                                                 │
│  Volume: High (millions of routes)                              │
│  Optimization: Zero-copy when contexts match                    │
└─────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────┐
│                    GROUPED SEND PATH (adj-rib-out)              │
│                                                                 │
│  Routes → GroupByAttributesTwoLevel() → BuildGrouped*WithLimit()│
│     ↓              ↓                            ↓               │
│  []*Route    []ASPathGroup              Multiple NLRIs/UPDATE   │
│                                                                 │
│  Volume: Medium (adj-rib-out replay, API announces)             │
│  Optimization: O(routes) → O(routes/capacity) UPDATEs           │
└─────────────────────────────────────────────────────────────────┘
```

---

## UPDATE Size Limiting

UPDATEs must respect max message size (4096 standard, 65535 with Extended Message). Two approaches:

### Option A: Proactive (Build Path)
```go
// Size-aware builder splits at build time
updates, err := ub.BuildGroupedUnicastWithLimit(params, maxSize)
for _, update := range updates {
    peer.SendUpdate(update)
}
```

### Option B: Reactive (Forward/Replay Path)
```go
// Split after building if oversized
update := buildRIBRouteUpdate(route, ...)
peer.sendUpdateWithSplit(update, maxSize, family)
```

> **Wire-Level Split (Implemented)**
>
> The send path uses `Splitter.Split` for oversized UPDATEs and keeps every
> chunk on the Session captured for the build. Same-context
> forwarding uses `wireu.SplitWireUpdate`. Cross-context forwarding re-encodes
> the UPDATE and uses `Splitter.SplitCompliant` to separate mixed NLRI-bearing
> fields. See `plan/learned/DESIGN-HISTORY.md`, "BGP engine: wire encoding and
> RIB" (retired summary 078).

Both forwarding splitters omit an empty MP_UNREACH field when the input also
carries a nonempty legacy withdrawal, nonempty legacy NLRI, or an MP_REACH
attribute. Emitting that empty field separately would invent an End-of-RIB
marker under RFC 4724 Section 2. Genuine standalone markers remain intact.
The parsed splitter still validates the MP envelope and its attribute budget
before deciding whether to omit the empty field.
<!-- test: internal/component/bgp/message/rfc7606_shape_test.go TestSplitCompliantEmptyMPUnreachKeepsMessageMeaning, TestSplitCompliantEmptyMPUnreachStillValidates -->

**Files involved:**
- `internal/component/bgp/message/update_split.go` - `Splitter.Split()` and `Splitter.SplitCompliant()`
- `internal/component/bgp/wireu/split.go` - `SplitWireUpdate()` for same-context forwarding
- `internal/component/bgp/message/chunk_mp_nlri.go` - `ChunkMPNLRI()` for family-aware NLRI parsing
- `internal/component/bgp/reactor/peer_send.go` - `sendUpdateWithSplit()` integration through `Splitter.Split`
- `internal/component/bgp/reactor/forward_body.go` - `buildFwdBody()` selects the forwarding split path and `fwdSplitParsedUpdate()` applies `Splitter.SplitCompliant`
<!-- source: internal/component/bgp/message/update_split.go -- Splitter.Split, Splitter.SplitCompliant -->
<!-- source: internal/component/bgp/wireu/split.go -- SplitWireUpdate -->
<!-- source: internal/component/bgp/reactor/peer_send.go -- sendUpdateWithSplit -->
<!-- source: internal/component/bgp/reactor/forward_body.go -- buildFwdBody, fwdSplitParsedUpdate -->
<!-- source: internal/component/bgp/message/chunk_mp_nlri.go -- ChunkMPNLRI -->

`ChunkMPNLRI` and `SplitMPNLRI` use the family's registered native framing
through `nlrisplit.GetWithdraw`, including negotiated ADD-PATH. The withdrawal
walker also frames announcements without treating the labeled Compatibility
field as an S-bit-terminated label stack. Unsupported families return an error;
there is no CIDR fallback or separate family-size table. Chunking returns
zero-copy slices, while splitting stops after the first complete route that
does not fit instead of rescanning the remaining tail.
See [MP-NLRI ordering](wire/mp-nlri-ordering.md#implementation-notes) and
[native NLRI framing](wire/nlri.md#add-path-decoding-for-plugin-families).
<!-- source: internal/component/bgp/message/chunk_mp_nlri.go -- ChunkMPNLRI, SplitMPNLRI -->

**MP Attribute Ordering:** See [MP-NLRI ordering](wire/mp-nlri-ordering.md) for MP_REACH/MP_UNREACH placement at the end of PathAttributes.

---

## Related Documentation

- `encoding-context.md` - Context system for capability-dependent encoding
- `pool-architecture.md` - Attribute/NLRI deduplication pools
- `message-buffer-design.md` - Passthrough message handling
- `wire/messages.md` - Wire format specification
- `wire/mp-nlri-ordering.md` - MP attribute ordering rationale

## Related Specs

Summaries 057, 059, 078 and 343 were retired on 2026-08-01. Their surviving
knowledge is in `plan/learned/DESIGN-HISTORY.md`, "BGP engine: wire encoding
and RIB".

- DESIGN-HISTORY > Load-bearing invariants - lazy-parsed wire attribute
  storage on the forward path: `AttributesWire` does not own its `packed
  []byte` (057)
- DESIGN-HISTORY > Abandoned approaches - pool handle integration was designed
  and abandoned, not shipped (059)
- DESIGN-HISTORY > Evolution and Load-bearing invariants - buffer pool
  get/return lifecycle, keyed on `cap(buf)` (343)
- DESIGN-HISTORY > Evolution and Load-bearing invariants - wire-level UPDATE
  splitting, its "accept invalid, emit valid" posture and its progress guard
  (078)

---

**Created:** 2026-01-01
**Last Updated: 2026-01-30


### Bound cache and stored replay completion

The bound variants of cached and stored replay materialize normal forward items
then consume those items through the existing synchronous Session writer. A
cached call carries the complete captured target set. Its source guard remains
enrolled until each target is answered: its final flush or cancellation joined, or
its change moved into the forward queue of that client, because the client is behind
its replay fence or slow. Only then does the caller's existing cumulative cache
acknowledgment advance. A moved change retains the cached UPDATE itself
([A live change outlives its call](forward-congestion-pool.md#a-live-change-outlives-its-call)).
The receiver checks every original owner/session even when there are no routes or IDs.
<!-- source: internal/component/bgp/reactor/relay_bound.go -- boundForwardStage.admit, boundForwardStage.join, flushPeer -->
<!-- source: internal/component/bgp/reactor/relay_bound_handover.go -- boundForwardStage.handOver -->

An owned stored withdrawal matches only the current acknowledged SENT slot's
original source owner, physical connection, receipt when supplied, native key,
received path identifier and message generation. It does not ask revoked import
policy for announce permission. Message zero is not withdrawal authority. A
newer same-connection generation, selected output and unrelated local output
remain independent. Missing receipts require explicit prefix-only NLRI framing.
The removal that a validation change relays for an ended source is the exception:
its message is an upper bound, and it is queued (`queueEndedRemoval`).
<!-- source: internal/component/bgp/reactor/relay_retire_original.go -- retireOriginalStoredRoute, originalStoredRetirement -->

## Design decisions

The two decisions of 2026-10-14 use `send-community` for the current
`session > community > send` setting. To suppress all community types, use
`session { community { send [ none ]; } }`. Both decisions hold then too.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- session community send -->

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in (`session { flowspec-redirect-next-hop true; }`, default `false`), written automatically by `ze exabgp migrate` when a migrated neighbor uses Simpson actions or serves an API process on a FlowSpec family | Emitting a non-zero FlowSpec MP_REACH_NLRI next-hop length on the default configuration path, or breaking ExaBGP `redirect-simpson` / `copy-simpson` compatibility for migrated peers | ai/META-DECISIONS.md "Protocol and RFC scope", rfc/corrections/rfc8955.md | 2026-11-23 |
| A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write that carries the stored sent receipt and no replay marker: the RIB applies its sent event, and the final writer sets the path's revision to the rebuild's own receipt while it keeps the owner. A replay (the resend of `clear bgp rib out`, the answer to a ROUTE-REFRESH, the Configured phase of the selected refresh) of a route its current export policy still permits keeps the owner and the revision; when the current export policy denies a held route, the replay withdraws it and ends its sent receipt, and a later replay that the policy permits advertises it again under a fresh receipt so its revision advances, with the owner that authorized the restore (the same source while the output cut recorded with the withdrawal still holds, or, after the cut moved, the current owner through its own fresh offer). Thomas chose that the rebuild advances the revision (answered "a", voice-transcribed) | Keeping the old revision for a rebuilt body, or a third kind of sent feedback that updates the body and next hop but not the receipt | 1aa3014b9a, 5ed2251524 | 2026-11-30 |
| Preserve LLGR_STALE on every further advertisement of a route whose received COMMUNITIES carries it, whatever `send-community`, `community-remove`, a `filter_community` `community { strip }`, a policy Set/Suppress or a raw-override policy response says: yes, unconditional on presence. A `send-community none` destination then receives COMMUNITIES holding LLGR_STALE alone. No config refusal for `community-remove ffff0006`: the runtime exemption makes it inert. | Removing LLGR_STALE from a further-advertised route whose received COMMUNITIES carries it, through `send-community`, `community-remove`, a `community { strip }`, a policy Set or Suppress, or a raw-override policy response; preserving it only for routes Ze holds as LLGR-stale; refusing `community-remove ffff0006` at config load | plan/records/ruling-llgr-stale-preserved-unconditionally.md, 3a51a0d55e | 2026-10-14 |
| Toward an IBGP neighbour without LLGR whose `send-community` suppresses standard communities, the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress: the fix is folded into D5 of the graceful-restart RFC defects work, as "the Section 4.6 MUST on the very routes D4 starts sending". | Sending such a route to that neighbour without NO_EXPORT because its `send-community` suppresses standard communities; recording the defect as a journal row in place of the fix | plan/records/ruling-llgr-no-export-survives-send-community.md, 3a51a0d55e | 2026-10-14 |
