# OSPF debug and introspection

Deep LSDB decode, a shortest-path compute explanation, neighbor and interface
deep dumps, address-family-aware instance listing, an offline decode helper, and
gated crafted-LSA injection. This surface is a pure consumer of existing engine
snapshots plus ONE gated write. It adds no wire format, no LSA type and no
change to the computation.

## Decisions

- **A per-family decoder registry, keyed by Opaque Type for IPv4 and by the
  neutral LS type for IPv6.** Each consumer registers its typed decoder from its
  OWN file. Generic code spells NO consumer body format. The fallback is the
  generic opaque TLV and hex iterator for IPv4, and a scope-aware header with
  body hex for IPv6. An optional decoder resolves at runtime, so the surface
  ships before or without a consumer. `show ospf ipv6 database` answers each
  LSA's header bare and adds the decoded body only under `| recursive` or
  `| depth 2` and deeper, so `| limit type extended`, which narrows to the
  RFC 8362 extended LSAs, shows their decoded TLVs only with one of those pipes.
  <!-- source: internal/plugins/ospf/decode_view.go -- registerOpaqueDetailDecoder, lookupOpaqueDetailDecoder -->
  <!-- source: internal/plugins/ospf/decode_view_v3.go -- registerV3DetailDecoder, registerV3BaseDecoders -->
  <!-- source: internal/plugins/ospf/debug_wiring.go -- v3DatabaseView, v6DatabaseDetail -->
- **The IPv6 deep views read every running address family.** The database,
  neighbor detail, interface detail and SPF-explain views answer one record or
  row per AF instance, each led by its `address-family` and `instance-id`, and
  take `| limit address-family <af>` to read one (`ospf-ext-15-multi-af.md`). With no
  OSPFv3 AF configured, a database view answers the empty `ipv6-unicast` record.
  Both Router Information views (`show ospf database router-information` and
  `show ospf ipv6 database router-information`) read every running AF the same
  way: each OSPFv3 entry carries its `address-family` and `instance-id` after
  `af`, and the same router's RI LSA in two AF instances stays two entries. On
  the shared view the keyword narrows only the OSPFv3 part; the OSPFv2 entries
  stay whole and carry neither key. The entry's `instance-id` is the RFC 5838
  OSPFv3 Instance ID, not the RFC 7770 RI LSA instance, which stays
  `effective-instance` and `instances`.
  <!-- source: internal/plugins/ospf/debug_wiring.go -- v3Views -->
  <!-- source: internal/plugins/ospf/ri_show.go -- routerInformationView, v3RouterInformationView, riDatabaseSnapshot, riOSPFv3Instance -->
- **Injection is DOUBLE-GATED and fails closed.** The authorization profile
  denies the `debug` prefix, and an engine enablement flag defaults to off and
  is not persisted. Both are required. The enable toggle is itself
  `debug`-prefixed, so a read-only user cannot flip it. Injection is LOCAL only,
  through the EXISTING origination seams, and is never exposed on the web or SSE
  surface.
  <!-- source: internal/plugins/ospf/debug_enable.go -- setDebugInjectEnabled, debugInjectIsEnabled -->
  <!-- source: internal/plugins/ospf/inject.go -- debugInjectOpaque, parseOpaqueInject -->
  <!-- source: internal/plugins/ospf/inject_v3.go -- debugInjectV3, parseV3Inject -->
- **The IPv6 inject chooses its address family after the enablement.**
  `debug ipv6 ospf inject lsa` takes an optional `address-family <af>` among
  its keywords and injects into that AF's LSDB, or the `ipv6-unicast` one when
  the keyword is absent. The registry does not check the value of this
  modifier, so the plugin refuses an unknown word (naming the four families), a
  family that is not running (naming the running ones and `show ospf ipv6
  instance`), a repeated keyword and a missing value. The enablement is checked
  first: a disarmed router refuses the command whatever family it names, an
  unknown or idle one included, so the keyword adds no path around the gate.
  <!-- source: internal/plugins/ospf/inject_v3.go -- debugInjectIntoAF, splitInjectAddressFamily -->
  <!-- source: internal/plugins/ospf/doctor_debug.go -- checkOSPFDebugEnabled -->
- **A link-scope injection chooses its link, and a withdrawal finds it.** An
  injection goes out on the first configured interface, in name order, whose state
  is neither Down nor Loopback, in both versions. A link that is down keeps its
  stopped runtime in the engine's interface map, so the state decides and not the
  map. The LSA leaves in the area of that interface. With no such interface the command is
  refused, also when a reload removes the interface during the command. A withdrawal never repeats
  that choice, because a link can come up or go down in between: it flushes the
  LSA by its key on every link where it was injected.
  <!-- source: internal/plugins/ospf/inject.go -- injectionLink, keepsInjectionLink, noInjectionLinkError -->
  <!-- source: internal/plugins/ospf/lsdb/injected.go -- WithdrawInjected -->
  <!-- test: internal/plugins/ospf/inject_link_scope_test.go TestLinkScopeInjectionUsesTheFirstRunningInterface, TestLinkScopeWithdrawalFindsTheLink -->
- **The LSDB records each injected LSA, and no pass touches a recorded one.** It is
  neither flushed as stale nor replaced by the LSA Ze builds under the same key.
  The record ends when the operator withdraws the LSA, when its link is released,
  when the Router ID changes, when the engine stops, and when the LSA leaves the database by
  itself, at MaxSequenceNumber or at MaxAge. After a withdrawal the next
  pass originates Ze's own LSA again, if it has one. The LSDB holds the record, and
  not each pass's set of keys to keep, because several passes sweep and one that
  forgets the injections flushes them.
  <!-- source: internal/plugins/ospf/lsdb/injected.go -- InjectSelf, InjectLinkSelf, WithdrawInjected, EndInjections, endInjectionLocked -->
  <!-- source: internal/plugins/ospf/lsdb/origination.go -- OriginateSelf, nextOwnSequenceForce -->
  <!-- test: internal/plugins/ospf/inject_lifetime_test.go TestInjectedLSAStaysUntilItIsWithdrawn, TestWithdrawnInjectionGivesTheKeyBack -->
- **A withdrawal takes recorded LSAs only.** Any other key is refused, because the
  command would otherwise flush an LSA of Ze's own, its Router-LSA included.
  <!-- source: internal/plugins/ospf/inject.go -- notInjectedError -->
  <!-- test: internal/plugins/ospf/inject_lifetime_test.go TestWithdrawalRefusesAnLSANobodyInjected -->
- **The injected-LSA gauge follows the record.** The LSDB reports each LSA that enters
  or leaves the record, so a second injection under one key counts once. The gauge is
  moved and never set, because the OSPFv3 address-family engines share it.
  <!-- source: internal/plugins/ospf/inject.go -- countInjectedLSA -->
  <!-- test: internal/plugins/ospf/inject_lifetime_test.go TestInjectedGaugeCountsTheRecord -->
- **A Grace-LSA is not injectable.** An injected one can hold the key of Ze's own on
  that link (RFC 5187 Section 2.1), and Ze's graceful restart would then fail there.
  <!-- source: internal/plugins/ospf/inject_v3.go -- errGraceInjection -->
- **The compute explanation is READ-ONLY.** The computer retains its last
  candidate set and a run counter, both set only in the compute path. The
  snapshot copies under the lock, never recomputes, and leaves the route table
  and the run count unchanged.
  <!-- source: internal/plugins/ospf/spf/explain.go -- ExplainSnapshot -->
  <!-- source: internal/plugins/ospf/spf_explain_view.go -- spfExplainSnapshot -->
- **The IPv6 scope filter keys on the LS-type scope bits, not a flat OSPFv2
  numeric type.** The reserved scope value is rejected, and the link-local scope
  includes the per-interface Link-LSA store.
  <!-- source: internal/plugins/ospf/lsdb/native_view.go -- NativeLSAView, LSAViewsByType -->
- **The debug metric series register through a separate one-time path**, because
  the v6 series cannot sit under a v4-only namespace guard. No existing series
  was renamed.
  <!-- source: internal/plugins/ospf/debug_metrics.go -- setDebugMetrics -->
- **Existing nouns were reused rather than duplicated.** The tree already ships
  a TE database view and a segment-routing view, so their typed decoders were
  wired into the opaque-detail registry instead of adding parallel database
  nouns.
  <!-- source: internal/plugins/ospf/instance_view.go -- instanceListing -->
  <!-- source: internal/plugins/ospf/interface_detail.go -- interfaceDetailRows -->
  <!-- source: internal/plugins/ospf/neighbor_detail.go -- wrapNeighborDetail -->

## Traps

- **A security test can assert the wrong denial.** In production the inject
  command dispatches as a WRITE, so the denial that fires is the edit default,
  not the read-path deny rule. There is no bypass, because the deny rule, the
  enablement gate and the edit default each deny independently. A test that only
  exercises the read path stays green while a change to the edit default opens
  the write path. Assert both.
- **An OSPFv3 origination pass sees an injected LSA as a stale one of its own.**
  The self-origination pass runs every second and flushes every own link-scope LSA
  it did not regenerate, except a Grace-LSA. It, the summary pass and the external
  passes do the same for the area and AS types each one manages. Code that flushes or replaces an
  own LSA MUST go through the LSDB functions that read the injected record.
  <!-- source: internal/plugins/ospf/origination_v6.go -- v6OriginateSelf, v6ManagedSelfTypes -->
  <!-- source: internal/plugins/ospf/lsdb/injected.go -- isInjected, isInjectedLocked -->
- **A hand-listed set of handlers does not stay complete.** The assertion that
  no web handler dispatches injection lists handlers by hand, so a new handler
  is not caught. Reflect over the handler methods instead.
- Injection input is validated: the v4 scope is 9, 10 or 11, the opaque id fits
  24 bits, the opaque type is in the private-use range, and the body fits the
  maximum LSA body. For v6 the reserved scope is rejected and the body is
  bounded. A malformed inject or decode is counted and never panics, and never
  wedges the LSDB lock.
- The plugin's own command switch is internal dispatch and disappears with the
  plugin. The central registry is the RPC registration. The v4 and v6 wire
  method names must not collide.
