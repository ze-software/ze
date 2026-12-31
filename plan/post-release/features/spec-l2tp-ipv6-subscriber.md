# Spec: l2tp-ipv6-subscriber

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P3 |
| Subsystem | subscriber |
| Release reason | Subscriber IPv6 is an explicit post-release extension; the first release is IPv4-only (owner ruling, 2026-08-30). |
| RFC gaps | RFC5072-2-2, RFC5072-4.1-8 |
| Depends | - |
| Phase | design |
| Handoff | - |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Ze accepts no IPv6 address request from an L2TP or PPPoE subscriber, so
IPv6CP never opens and no IPv6 service starts on a subscriber session.**

### Why this spec is in `plan/post-release/features/`

`plan/README.md`, "Start here", puts incorrect shipped behavior in
`release/fixes/` and additional capabilities in `post-release/features/`. This
is not a defect: it is a feature slice that was never wired, and Ze does not
claim to carry it.

**Owner ruling, 2026-08-30: the first release ships L2TP and PPPoE subscribers
IPv4-only.** Deferring subscriber IPv6 to post-release is the owner's scope
decision.

### Goal

Enable server-side IPv6 for both L2TP (LNS) and PPPoE (access concentrator)
subscribers when an IPv6 prefix-delegation pool (`ipv6-pd` or
`named-ipv6-pool`) is configured, without changing IPv4-only deployments when
none is configured:

1. Accept IPv6 address requests in the static pool plugin only when a matching
   IPv6 prefix-delegation pool (or RADIUS delegated prefix) applies, returning
   per-session prefix allocate and release closures across the `ppp` leaf
   boundary for both L2TP and PPPoE.
2. Separate per-lifetime pool decline (`ipv6cpDeclined`) from configured
   `disableIPv6CP` in the PPP NCP driver so LCP restarts re-query the pool
   (`plan/journal/field-carries-two-meanings.md`, `disableIPv6CP`).
3. Wire non-nil prefix allocator and releaser closures into `startIPv6Service`,
   fix the two live DHCPv6-PD server wire defects (`NoPrefixAvail` returned as
   `Advertise` with `IA_PD`-encapsulated status code per RFC 9915 Section
   18.3.9; `Rebind` handled per RFC 9915 Section 18.3.5), and publish delegated
   prefixes to `subscriber.DefaultRegistry` (`Session.IPv6Prefix`, resolving
   `plan/journal/unwired-feature.md`, `subscriber.Session.IPv6Prefix`) and
   `subscriberRouteObserver`.
4. Close the two remaining RFC 5072 MUST gaps on this path: server-side
   oscillation-breaking in `absorbIPv6CPNak` (`RFC5072-4.1-8`) and tagged
   discrimination proof for the 1280-octet IPv6 MTU floor (`RFC5072-2-2`).
5. Deliver and verify all seven end-to-end tests: two QEMU functional `.ci`
   tests (`ppp-ipv6cp-negotiation`, `ppp-ipv6-cease-ra`), two unblocked PPPoE
   interop scenarios (`ipv6cp-zero-identifier`, `ipv6cp-missing-option`), and
   three L2TP interop scenarios (`l2tp-lns-ipv4-only-pppd-rejects-ipv6cp`,
   `l2tp-lns-pppd-ipv6cp-terminate-after-up`,
   `l2tp-lns-pppd-ra-cease-drops-default-route`).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - system-wide platform boundaries, registration over enumeration, process boundary
  → Constraint: every new event or handler uses existing registries and preserves external/internal plugin boundaries.
- [ ] `ai/doors/access-security.md` - L2TP, PPPoE, PPP leaf package boundary, subscriber registries
  → Constraint: `internal/component/l2tp/ppp` is a leaf package and MUST NOT import `l2tp` or `subscriber`; pool callbacks cross via `ppp.IPResponseArgs`.
- [ ] `ai/doors/le-tooling.md` - `.ci` functional runner, interop labs, test build tags
  → Constraint: product code MUST NOT import `internal/le` or `internal/test/fixture`; Linux kernel `.ci` files carry `option=needs-linux:caps=net-admin`.
- [ ] `docs/architecture/l2tp/subscriber-session-model.md` - unified session model, canonical `SubscriberID`, L2TP tunnel notice-order tickets, `ClearReleasedFamily`
  → Decision: prefix delegation handlers already key on canonical `SubscriberID`, so this spec updates the page's "Prefix handlers stay L2TP-scoped" paragraph to generalize across L2TP and PPPoE.
  → Constraint: every L2TP lifecycle notification (including delegated prefix assign/release) MUST take the tunnel's notice-order ticket under `tunnelsMu` and deliver after unlock.
- [ ] `docs/architecture/l2tp/bng-1-radius-attributes.md` - `AuthMetadata`, RFC 2865 §5.8 `IPResponseArgs` callback pattern, teardown causes
  → Decision: follow the `CheckPeerIPv4`/`AdmitPeerIPv4`/`ReleasePeerIPv4` closure pattern on `ppp.IPResponseArgs` for `AllocPrefix` and `ReleasePrefix`.
- [ ] `docs/architecture/l2tp/cpe-1-pppoe-client.md`, "IPv6CP" - client-side IPv6CP automaton (`clientIPv6CP`)
  → Decision: mirror `clientIPv6CP`'s `nakSent`/`hasNakSent` oscillation-breaking check in server-side `ppp/ncp.go::absorbIPv6CPNak`.
- [ ] `docs/architecture/testing/interop.md` - L2TP and PPPoE suites, scenario discovery, kernel capability scoping, vacuity traps
  → Constraint: every interop scenario MUST carry a recorded forced-RED discrimination run and check only the kernel capabilities it requires (`l2tp`, `l2tp-ppp`, or `pppoe`).
- [ ] `docs/research/l2tpv2-ze-integration.md` - PPP driver, IPv6 service, and redistribution integration
  → Constraint: section 9.5 promises delegated prefixes reach redistribution; wiring `EventSessionPrefixAssigned`/`Released` into `subscriberRouteObserver` makes the code match that contract.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc5072.md` - IPv6 over PPP (IPv6CP)
  → Constraint: Section 2 requires minimum link MTU 1280 (`RFC5072-2-2`); Section 4.1 requires choosing a fresh IID if a peer Configure-Nak echoes Ze's last sent Configure-Nak IID (`RFC5072-4.1-8`), Naking zero or colliding IIDs with a non-zero u-bit-cleared IID, and not double-Naking a missing option.
- [ ] `standards/rfc/short/rfc4861.md` - Neighbor Discovery / Router Advertisements
  → Constraint: Section 4.2 requires link-local source address (`installLinkLocal` already provides it); Section 6.2.5 recommends final Router Lifetime 0 RA on cease (`stopRASender` already sends it, awaiting end-to-end proof).
- [ ] `standards/rfc/short/rfc1661.md` - PPP LCP and independent NCP lifetime
  → Constraint: Section 3.6/3.7 keep NCPs independent; Section 5.7 Protocol-Reject stops only the rejected NCP (`stopRejectedNCP`).
- [ ] `standards/rfc/short/rfc9915.md` (and `standards/rfc/full/rfc9915.txt` Sections 18.3.1, 18.3.5, 18.3.9) - DHCPv6
  → Constraint: Section 18.3.9 requires `Advertise` (type 2) with `IA_PD` encapsulating `StatusCode=NoPrefixAvail` when Solicit cannot allocate a prefix; Section 18.3.5 requires `Reply` with refreshed lifetimes on valid `Rebind` or `IA_PD` encapsulating `NoBinding` when unbound.

**Key insights:**
- `internal/component/l2tp/ppp` is a leaf package; `ppp.IPResponseArgs` already carries per-session pool closures (`CheckPeerIPv4`/`AdmitPeerIPv4`/`ReleasePeerIPv4`) through both `l2tp/drain.go` and `pppoe/drain.go`, making it the natural carrier for `AllocPrefix` and `ReleasePrefix`.
- `installLinkLocal` (`ipv6_service.go`), `raSchedule` (`ra_schedule.go`), `stopRASender` (`ra_send.go`), `ipv6PrefixPool` (`pool_v6.go`), `handlePrefix` / `releasePrefixBySubscriberID` / `onSessionDown` (`plugins/pool/register.go`) already exist and MUST be extended rather than rebuilt.
- `pppoe/drain.go::startPPPoEPoolDrain` currently captures the pool handler once at start instead of resolving per request like `l2tp/drain.go::startPoolDrain`.
- `internal/le/interoplab/pppoe/check_ipv6cp.go` and `scenarios.go` have three latent harness bugs that surface as soon as Ze enables IPv6CP (missing `ipv6-session` sysctl on Ze AC containers, `firstClientRequest` assuming Ze never speaks first, and unattributed `hasCode` in the missing-option checker).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/l2tp/plugins/pool/register.go` - `poolPlugin.handle` unconditionally returns `Accept: false` (`IPv6 not supported by static pool`) for `req.Family != ppp.AddressFamilyIPv4`; `handlePrefix` and `releasePrefixBySubscriberID` already allocate/release IPv6 prefixes keyed by canonical `SubscriberID`, and `onSessionDown` already calls `releasePrefixBySubscriberID` on `subevents.SessionDown`.
- [ ] `internal/component/l2tp/ppp/ncp.go` - `runNCPPhase` reads the pool refusal as `declined`, mutates `s.disableIPv6CP = true` (which `resetNCP` and `renegotiateNCP` never reset), and skips `startNCP(AddressFamilyIPv6)`; `absorbIPv6CPNak` adopts any valid peer-suggested IID without checking against Ze's last sent Configure-Nak IID.
- [ ] `internal/component/l2tp/ppp/session_run.go` - `afterLCPOpenIPv6Service` calls `startIPv6Service` with `allocPrefix = nil` and `iPv6ServiceConfig.ReleasePrefix = nil`; `handleFrame` and `supportsProtocol` check `s.disableIPv6CP` directly.
- [ ] `internal/component/l2tp/ppp/ipv6_service_start.go` - `startIPv6Service` calls `installLinkLocal` and `installFramedRoutes`, connects the dataplane, opens the IPv6 carrier, starts `startRASender` and `startDHCPv6Server`.
- [ ] `internal/component/l2tp/ppp/ipv6_service.go` - `installLinkLocal` already installs `fe80::<localID>/64` and `fe80::<peerID>/64` on `pppN`; `handleDHCPv6` dispatches Solicit/Request/Renew/Release and drops Rebind; `noPrefixAvailReply` emits `DHCPv6Reply` (type 7) with a top-level status code instead of `DHCPv6Advertise` (type 2) with `IA_PD`-encapsulated status; `installRoute` installs only a dataplane route and emits no registry/observer event.
- [ ] `internal/component/l2tp/ppp/dhcpv6.go` - `buildDHCPv6StatusReply` hardcodes `buf[0] = DHCPv6Reply`; `D6StatusNoBinding` is not defined yet.
- [ ] `internal/component/l2tp/pppoeclient/ipv6cp_client.go` - `clientIPv6CP` implements the client-side IPv6CP automaton including `nakSent`/`hasNakSent` oscillation breaking.
- [ ] `internal/component/l2tp/route_observer.go` - `subscriberRouteObserver` tracks `v4`, `v6` host routes, and per-family `framedRoutes`; has no `delegatedPrefix` field or prefix event subscription.
- [ ] `internal/component/l2tp/subscriber/events/events.go` - defines `SessionUp`/`Down`/`IPAssigned`/`IPReleased`/`RateChange`/`CoSChange`/`AuthResult` and `ClearReleasedFamily` (which clears `IPv6InterfaceID` only, leaving `IPv6Prefix` untouched).
- [ ] `internal/component/l2tp/ppp/events.go` - sealed `Event` sum and `bindEventControl` for PPP-to-transport notifications.
- [ ] `internal/component/l2tp/ppp/manager.go` - `Driver` and `IPResponseArgs` (already carrying `CheckPeerIPv4`, `AdmitPeerIPv4`, `ReleasePeerIPv4` closures).
- [ ] `internal/le/interoplab/pppoe/check_ipv6cp.go` - blocked PPPoE IPv6CP checkers failing with `errIPv6CPNeverEngaged`, carrying the `firstClientRequest` MAC assumption and `hasCode` bug.
- [ ] `internal/le/interoplab/pppoe/awaiting.go` - `awaitingSpec` names `ipv6cp-zero-identifier` and `ipv6cp-missing-option` with this spec, and `withoutAwaiting` leaves both out of a run with no selector, printing one `LEFT OUT` line for each. Commit 0b195892f1 (2026-12-18) took them out of the whole-lab nightly with Thomas's approval: they prove a feature Ze does not have yet, so they could only fail, and they kept every nightly red. Each still runs when selected by name. They return to the nightly when the feature works (AC-7), and `TestWholeSuiteLeavesOutScenariosThatAwaitASpec` goes red if this spec is removed while either name is still in the map.

**Behavior to preserve:**
- When no `ipv6-pd` or matching `named-ipv6-pool` (and no RADIUS `DelegatedIPv6Prefix`) is configured, `poolPlugin.handle` continues to return `Accept: false` for IPv6 so IPv4-only deployments behave identically to today.
- All existing IPv4 pool allocation, `Framed-Pool`, `Framed-IP-Address` (`0xFFFFFFFE`, `0xFFFFFFFF`, unicast), `dns-source`, reload carry-over, and `show l2tp pool` output remain unchanged.
- Existing `raSchedule`, `stopRASender`, `installLinkLocal`, `installFramedRoutes`, independent NCP lifetimes, no-NCP idle bound, proxy-LCP, and PPPoE client IPv6CP behavior remain intact.
- `l2tp.RegisterPrefixHandler` / `GetPrefixHandler` / `RegisterPrefixReleaser` / `GetPrefixReleaser` remain intact for existing callers (`fakel2tp` test plugin).

**Behavior to change:**
- `poolPlugin.handle` accepts `AddressFamilyIPv6` when a matching IPv6 prefix-delegation pool applies and attaches per-session `AllocPrefix`/`ReleasePrefix` closures.
- `pppSession` splits per-lifetime `ipv6cpDeclined` from immutable `disableIPv6CP`, wires `AllocPrefix`/`ReleasePrefix` and prefix lifecycle event callbacks into `startIPv6Service`, and adds RFC 5072 §4.1 oscillation breaking in `absorbIPv6CPNak`.
- `IPv6Service` and `dhcpv6.go` encode `NoPrefixAvail` on Solicit as RFC 9915 §18.3.9 `Advertise` + `IA_PD(StatusCode)` and handle `DHCPv6Rebind` per RFC 9915 §18.3.5.
- `l2tp`, `l2tp/pppoe`, `l2tp/subscriber/events`, and `route_observer.go` propagate delegated prefixes into `subscriber.DefaultRegistry` (`Session.IPv6Prefix`) and the redistribution feed, and `startPPPoEPoolDrain` resolves the registered pool handler per request.
- Functional and interop harnesses add the two QEMU `.ci` tests, unblock and fix the two PPPoE IPv6CP scenarios, and add the three L2TP IPv6 interop scenarios.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Static pool IPv6 prefix-delegation pools and YANG | `internal/component/l2tp/plugins/pool/yang/ze-l2tp-pool-conf.yang`, `pool_v6.go` (`ipv6PrefixPool`), `register.go` (`handlePrefix`, `releasePrefixBySubscriberID`, `onSessionDown`) | Parses `ipv6-pd` and `named-ipv6-pool`, validates non-overlap, allocates and releases prefixes keyed by canonical `SubscriberID`, carries live leases across reloads, and releases on `subevents.SessionDown` | Extends: `poolPlugin.handle` checks the configured IPv6 prefix pools and accepts `AddressFamilyIPv6` with prefix allocator/releaser callbacks only when an IPv6 pool applies |
| Per-session pool callback delivery across the `ppp` leaf boundary | `internal/component/l2tp/ppp/manager.go` (`IPResponseArgs` carrying `CheckPeerIPv4`/`AdmitPeerIPv4`/`ReleasePeerIPv4`), `l2tp/drain.go` (`startPoolDrain`), `pppoe/drain.go` (`startPPPoEPoolDrain`) | Delivers pool-owned closures from `l2tp-pool` to `pppSession` without `ppp` importing `l2tp` or `subscriber` | Extends: adds `AllocPrefix` and `ReleasePrefix` callbacks on `IPResponseArgs` for `AddressFamilyIPv6`, and updates `startPPPoEPoolDrain` to resolve `subscriber.GetPoolHandler` per request |
| PPP IPv6CP FSM and NCP lifecycle | `internal/component/l2tp/ppp/ncp.go` (`runNCPPhase`, `requestIPv6CPInterfaceID`, `onNCPOpened`, `resetNCP`, `renegotiateNCP`, `withdrawNCPFamily`), `session_run.go` (`handleFrame`, `supportsProtocol`) | Drives IPv6CP independently of IPCP, enforces 1280 MTU floor, handles Protocol-Reject and Terminate-Request; mutates `disableIPv6CP` on decline without resetting it across LCP lifetimes | Extends: separates per-lifetime `ipv6cpDeclined` from configured `disableIPv6CP`, wires prefix callbacks into `afterLCPOpenIPv6Service`, and adds RFC 5072 §4.1 oscillation breaking in `absorbIPv6CPNak` |
| PPP IPv6 service (link-local, framed routes, RA schedule/cease, DHCPv6-PD server) | `internal/component/l2tp/ppp/ipv6_service_start.go` (`startIPv6Service`), `ipv6_service.go` (`IPv6Service`), `ra_send.go` (`stopRASender`), `ra_schedule.go` (`raSchedule`), `dhcpv6.go` | Installs link-local pair (`installLinkLocal`) and `Framed-IPv6-Route` entries, runs RFC 4861 RA schedule and zero-lifetime cease RA on `Stop()`, serves DHCPv6-PD Solicit/Request/Renew/Release (currently passed nil `allocPrefix` and nil `ReleasePrefix`) | Extends: passes non-nil `allocPrefix`, `ReleasePrefix`, and prefix lifecycle callbacks; fixes `NoPrefixAvail` Advertise encoding and adds `Rebind` handling |
| Subscriber registry, event namespace, and route observer | `internal/component/l2tp/subscriber/registry.go`, `subscriber/events/events.go` (`ClearReleasedFamily`), `l2tp/subscriber_bridge.go`, `l2tp/route_observer.go`, `pppoe/subsystem.go` | Publishes session up/down and per-family IP assign/release under L2TP tunnel notice-order tickets and PPPoE event consumer, driving `show subscriber` and route redistribution | Extends: adds `SessionPrefixAssigned`/`SessionPrefixReleased` events across both transports, populates/clears `Session.IPv6Prefix`, and tracks `delegatedPrefix` in `subscriberRouteObserver` |
| L2TP and PPPoE functional and interop harnesses | `internal/test/fixture/tunnel_fixture_l2tp_ppp.go`, `internal/le/interoplab/pppoe/check_ipv6cp.go`, `internal/le/interoplab/l2tp/avprelay/pppinject.go` | Drives real kernel PPPoL2TP sessions in QEMU and real `pppd 2.5.5` / `xl2tpd` / FreeRADIUS Docker labs | Extends: adds IPv6CP and `0x0057` RA capture to the L2TP wire fixture, repairs the three latent bugs in the blocked PPPoE IPv6CP checkers, and adds IPv6 sysctl, `/run/ipv6cp-terminate` relay marker, and the three L2TP interop scenarios |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/l2tp/subscriber-session-model.md` | Decisions | anchored to `internal/component/l2tp/...` | "The prefix request and result types carry a tunnel-id and session-id tuple that is specific to L2TP. Generalization waits until PPPoE needs DHCPv6 prefix delegation." | departs | This spec delivers IPv6 subscriber sessions and DHCPv6-PD across both L2TP and PPPoE. `poolPlugin.handlePrefix` and `releasePrefixBySubscriberID` already key strictly on canonical `SubscriberID` (treating `TunnelID`/`SessionID` as log labels), and passing `AllocPrefix`/`ReleasePrefix` closures on `ppp.IPResponseArgs` serves both transports uniformly; the page is updated in the same work. |
| `docs/architecture/l2tp/subscriber-session-model.md` | The order of one L2TP session's notifications | anchored to `internal/component/l2tp/...` | "A path that changes a session and has a notification to deliver takes the tunnel's next order ticket while it still holds `tunnelsMu`." | agrees | `handleSessionPrefixAssigned` and `handleSessionPrefixReleased` in `internal/component/l2tp` take the tunnel's order ticket under `tunnelsMu` and deliver through `subscriberBridge` after unlock, preserving state-change ordering against `SessionDown`. |
| `docs/architecture/l2tp/bng-1-radius-attributes.md` | Decisions | anchored to `internal/component/l2tp/plugins/pool/` | "for `FramedIPNegotiated` skips pool allocation while supplying the selected pool's gateway, DNS, and `CheckPeerIPv4`/`AdmitPeerIPv4`/`ReleasePeerIPv4` callbacks" | agrees | Reuses this exact callback-delivery mechanism on `ppp.IPResponseArgs` to carry `AllocPrefix` and `ReleasePrefix` closures for IPv6 without introducing a second cross-package channel. |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` of `internal/le/interoplab/...` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Every new or unblocked scenario declares only the kernel capabilities its transport uses (`l2tp`, `l2tp-ppp` for L2TP; `pppoe` for PPPoE), adding no unrelated capability check. |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` of `internal/le/interoplab/...` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | Unrelated ExaBGP 4.2 BGP historical comparison; this spec touches no ExaBGP or BGP interop code. |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` of `internal/le/interoplab/...` | "Repair the scoped VPN helper startup race in spec #4" | agrees | Unrelated BGP VPN interop helper; untouched by this spec. |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `// Design:` of `internal/component/l2tp/pppoe/` | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules" | agrees | Touches no VPP lifecycle or adoption path; PPPoE kernel/PPP changes leave VPP API loss recovery untouched. |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `// Design:` of `internal/component/l2tp/pppoe/` | "When Ze adopts the VPP, retained owners are read back by exact identity over the new connection of the same pidfd-proven process" | agrees | Untouched; this spec changes no VPP owner adoption or readback logic. |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `// Design:` of `internal/component/l2tp/pppoe/` | "Adoption happens only inside the single VPP loss timer: a reconnect to the same pidfd-proven process" | agrees | Superseded VPP adoption row; untouched by this spec. |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `// Design:` of `internal/component/l2tp/pppoe/` | "D-1 (a VPP API loss with the process alive) resolves on the VPP lifecycle's two recovery forms" | agrees | Untouched; PPPoE session IPv6CP and prefix lifecycle operate above the dataplane backend. |
| `docs/architecture/fleet-config.md` | Design decisions | `// Design:` of `internal/component/l2tp/cmd/fleet_samples.go` | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload" | agrees | Untouched; this spec changes no managed listener or PKI certificate reload behavior. |
| `docs/architecture/fleet-config.md` | Design decisions | `// Design:` of `internal/component/l2tp/cmd/fleet_samples.go` | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | Untouched; this spec changes no fleet web provisioning behavior. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | `l2tp-pool` keeps its declared internal-only registration and bus sends unchanged; no undeclared engine operation is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Prefix lifecycle events use the existing lossless EventBus and PPP driver delivery without introducing any drop-on-full policy on engine-to-plugin queues. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | Untouched; this spec changes no plugin startup dependency or boot-failure policy. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant" | agrees | Untouched; this spec changes no ExaBGP process grant or AS_SET origination path. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP" | agrees | Untouched; this spec introduces no kernel-only VPP mismatch bypass. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`" | agrees | Untouched; this spec changes no data-plane mismatch validation. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP" | agrees | Untouched; no firewall or VPP YANG changes. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Untouched; no data-plane selector values are added or renamed. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Untouched; this spec changes no BGP export chain or next-hop logic. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Untouched; no BGP policy chain changes. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Untouched; no BGP policy chain changes. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Untouched; no BGP export chain changes. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Untouched; no BGP policy statement changes. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Untouched; no BGP next-hop rewriting changes. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head)" | agrees | Untouched; no BGP filter-chain insertion changes. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Untouched; an unconfigured IPv6 pool simply declines IPv6CP at session time and never stops `ze start`. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Untouched; no data-plane mismatch startup change. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services" | agrees | Untouched; no essential-service boot policy change. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Untouched; no boot management-plane policy change. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`" | agrees | Untouched; no BGP reactor lock changes. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | Untouched; no BGP peer startup changes. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Untouched; no BGP reload changes. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Untouched; no firewall YANG changes. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Untouched; subscriber delegated prefixes flow through the existing `subscriberRouteObserver` redistribute feed, not `(mpls-fib, entry)`. |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it" | agrees | No CLI commands or subcommands are added; existing `show subscriber` and `show l2tp pool` preserve the pipe contract. |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it" | agrees | Untouched; no pipe operation behavior is changed. |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed" | agrees | Untouched; no BGP graceful-restart marker changes. |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/l2tp/...` | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Untouched; `show subscriber id <id> detail` populates its existing scalar `"ipv6-prefix"` JSON/text field without altering structured or table layouts. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/plugins/shaper/yang/model_test.go` | "we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache" | agrees | Editing description text in `ze-l2tp-pool-conf.yang` respects the existing YANG precompilation hash check without bypassing it. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/plugins/shaper/yang/model_test.go` | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator." | agrees | No generated YANG cache artifacts are committed to Git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` of `internal/component/l2tp/plugins/shaper/yang/model_test.go` | "The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active overlays" | agrees | Untouched; no interactive CLI keybinding changes. |
| `standards/rfc/short/rfc5072.md` | Compliance Checklist | RFC 5072 IPv6CP obligations | "[RFC5072-4.1-8] [MUST] But if the received interface identifier is equal to the one sent in the last Configure-Nak, a new interface identifier MUST be chosen. (§4.1)" | agrees | Implemented in server-side `ppp/ncp.go::absorbIPv6CPNak` by tracking the last sent Configure-Nak IID per LCP lifetime and generating a fresh IID on match, closing this gap with a tagged discrimination record. |
| `standards/rfc/short/rfc5072.md` | Compliance Checklist | RFC 5072 IPv6CP obligations | "[RFC5072-2-2] [MUST] PPP links supporting IPv6 MUST allow the information field to be at least as large as the minimum link MTU size required for IPv6 (§2)" | agrees | Existing `ValidateNetworkMRU` and `ipv6MRUSupported` guards are preserved and backed by a tagged discrimination record closing the testing gap. |
| `docs/architecture/l2tp/subscriber-session-model.md` | Facts | anchored to `internal/component/l2tp/...` | "RFC 9915 Section 18.3.9 requires a DHCPv6 server that cannot assign any prefixes to an IA_PD in a Solicit message to send an Advertise message (msg-type 2) containing the IA_PD option with no IA_Prefix options and an encapsulated Status Code option carrying NoPrefixAvail (6)." | agrees | `noPrefixAvailReply` (`ipv6_service.go`, `dhcpv6.go`) is fixed to emit `DHCPv6Advertise` (type 2) carrying `IA_PD` with encapsulated `D6OptStatusCode(D6StatusNoPrefixAvail)` per this contract. |
| `docs/architecture/l2tp/subscriber-session-model.md` | Facts | anchored to `internal/component/l2tp/...` | "RFC 9915 Section 18.3.5 requires a DHCPv6 server receiving a Rebind message (msg-type 6, with no Server Identifier) to return a Reply message (msg-type 7) refreshing the client's IA_PD lifetimes when a matching binding exists, or returning the IA_PD option containing a Status Code option with NoBinding (3) when no binding exists and new bindings on Rebind are disabled." | agrees | `IPv6Service.handleDHCPv6` adds `handleRebind` matching this exact bound-refresh and unbound-`NoBinding` behavior. |
| `docs/architecture/l2tp/subscriber-session-model.md` | Facts | anchored to `internal/component/l2tp/...` | "pppd 2.5.5 run with noipv6 clears ipv6cp_protent.enabled_flag, so main.c get_input matches no enabled protent for an incoming IPv6CP packet (0x8057) and transmits an LCP Protocol-Reject carrying the packet while leaving IPCP and LCP running." | agrees | `l2tp-lns-ipv4-only-pppd-rejects-ipv6cp` relies on this `pppd 2.5.5` behavior to exercise Ze's `stopRejectedNCP(AddressFamilyIPv6)` path live. |
| `docs/architecture/l2tp/subscriber-session-model.md` | Facts | anchored to `internal/component/l2tp/...` | "In pppd 2.5.5, fsm.c fsm_rtermack (shared by IPCP and IPv6CP) answers an unsolicited Terminate-Ack received in Opened by calling the protocol's down callback, transmitting a fresh Configure-Request via fsm_sconfreq, and entering Req-Sent to renegotiate the NCP." | agrees | `l2tp-lns-pppd-ipv6cp-terminate-after-up` relies on this `pppd 2.5.5` behavior so the injected IPv6CP Terminate-Request draws Ze's Terminate-Ack and triggers client renegotiation. |
| `docs/architecture/l2tp/subscriber-session-model.md` | Facts | anchored to `internal/component/l2tp/...` | "On Linux, net/ipv6/ndisc.c ndisc_router_discovery deletes a router's installed default IPv6 route (ip6_del_rt / ip6_del_rt_reason) when it receives an ICMPv6 Router Advertisement with Router Lifetime 0, whereas tearing down a PPP link deletes the pppN device and flushes all routes on it regardless of whether a cease RA was transmitted." | agrees | `l2tp-lns-pppd-ra-cease-drops-default-route` holds teardown control frames at `avprelay` so `ppp0` stays UP and the kernel deletes `default proto ra` solely from Ze's `RouterLifetime=0` RA. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A subscriber's PPP client (behind an L2TP LAC or as a PPPoE host) reaching the NCP phase of a session where Ze is the LNS or PPPoE access concentrator, followed by Router Solicitation (`ICMPv6 133`) and DHCPv6-PD (`UDP/547`) over the established `pppN` interface.

### Transformation Path
1. `runNCPPhase` (`internal/component/l2tp/ppp/ncp.go`) checks `!s.disableIPv6CP && !s.ipv6cpDeclined`, checks the 1280-octet MTU/MRU floor, and calls `requestIPv6CPInterfaceID`.
2. `EventIPRequest{Family: AddressFamilyIPv6}` travels through `l2tp/drain.go::startPoolDrain` or `pppoe/drain.go::startPPPoEPoolDrain` to `poolPlugin.handle` (`internal/component/l2tp/plugins/pool/register.go`).
3. `poolPlugin.handle` checks `p.v6pool`, `p.v6namedPools`, and `meta.DelegatedIPv6Prefix` under `p.v6mu.RLock()`. If none applies, it returns `Accept: false` (`no IPv6 prefix pool configured`), `runNCPPhase` sets per-lifetime `s.ipv6cpDeclined = true`, and the session stays IPv4-only (Protocol-Rejecting `0x8057` per RFC 1661 §5.7). If a pool applies, it returns `Accept: true` with `AllocPrefix` and `ReleasePrefix` closures bound to canonical `req.SubscriberID`.
4. `startNCP(AddressFamilyIPv6)` drives IPv6CP (including RFC 5072 §4.1 oscillation breaking in `absorbIPv6CPNak`). On `Opened`, `onNCPOpened` publishes `EventSessionIPAssigned{Family: AddressFamilyIPv6, InterfaceID: s.peerInterfaceID}`, awaits transport acknowledgment, and `afterLCPOpenIPv6Service` starts `startIPv6Service` with the saved `allocPrefix`, `releasePrefix`, and cancellation-aware `OnPrefixAssigned` / `OnPrefixReleased` emitters.
5. `startIPv6Service` installs the RFC 5072 Section 5 link-local pair (`installLinkLocal`) and any `Framed-IPv6-Route` entries (`installFramedRoutes`), connects the dataplane, opens the IPv6 carrier, starts `raSenderLoop` (RFC 4861 schedule) and `dhcpv6ServerLoop`.
6. On DHCPv6 `Solicit`, `handleSolicit` allocates a prefix via `allocPrefix()` (`poolPlugin.handlePrefix`) and replies `Advertise` (or RFC 9915 §18.3.9 `Advertise` with `IA_PD(NoPrefixAvail)` on exhaustion). On `Request`, `handleRequest` installs the prefix route on `pppN` via `installRoute` and invokes `OnPrefixAssigned(prefix)`, emitting `EventSessionPrefixAssigned`. On `Rebind`, `handleRebind` returns `Reply` with refreshed lifetimes or `IA_PD(NoBinding)`.
7. L2TP (`reactor_kernel.go`, taking the tunnel order ticket -> `subscriberBridge`) and PPPoE (`pppoe/subsystem.go`) write `Session.IPv6Prefix` into `subscriber.DefaultRegistry` (shown by `show subscriber id <id> detail`) and emit `subevents.SessionPrefixAssigned`, which `subscriberRouteObserver` (`route_observer.go`) announces on the redistribution feed under the session's route instance.
8. On DHCPv6 `Release`, IPv6CP TLD (`Terminate-Request` / `Protocol-Reject`), LCP renegotiation, or session teardown: `stopRASender` emits the final `RouterLifetime=0` RA over PPP `0x0057`; `cleanupPrefix` withdraws the kernel route, calls `ReleasePrefix` (`releasePrefixBySubscriberID`), and emits `EventSessionPrefixReleased`, clearing `Session.IPv6Prefix` and withdrawing the redistributed prefix; `poolPlugin.onSessionDown` provides idempotent fallback release on `subevents.SessionDown`.

### Boundaries Crossed

| Boundary | How | Verified |
|----------|-----|----------|
| PPP session ↔ `l2tp-pool` plugin | `ppp.EventIPRequest` / `ppp.IPResponseArgs` via `l2tp/drain.go` and `pppoe/drain.go` (carrying `AllocPrefix`/`ReleasePrefix` closures) | No |
| PPP session ↔ L2TP / PPPoE transport | Sealed `ppp.Event` (`EventSessionIPAssigned`, `EventSessionIPReleased`, `EventSessionPrefixAssigned`, `EventSessionPrefixReleased`) on `Driver.EventsOut()` | No |
| Transport ↔ Subscriber Registry & Route Observer | `subscriber.DefaultRegistry` + `subevents.SessionPrefixAssigned` / `SessionPrefixReleased` (under L2TP tunnel notice-order ticket for L2TP) | No |
| Ze BNG ↔ Subscriber peer | Wire PPP `0x8057` (IPv6CP), `0x0057` ICMPv6 RA (Type 134), `0x0057` UDP/547 DHCPv6-PD | No |

### Changed-Wire Census

**Search evidence:** Searched across Go, YANG, shell, and test fixtures under `internal/component/l2tp/`, `internal/test/fixture/`, `internal/le/interoplab/`, and `test/` for `ProtoIPv6CP` (`0x8057`), `DHCPv6Solicit`, `DHCPv6Advertise`, `DHCPv6Rebind`, `noPrefixAvailReply`, `buildDHCPv6StatusReply`, `D6StatusNoPrefixAvail`, `ipv6-prefix`, `IPv6Prefix`, and `SessionIPAssigned`. Positive controls confirmed: `internal/component/l2tp/ppp/ipv6_service.go` (`handleSolicit`, `noPrefixAvailReply`, `handleDHCPv6`), `internal/component/l2tp/ppp/dhcpv6.go` (`buildDHCPv6StatusReply`), `internal/component/l2tp/ppp/ncp.go` (`absorbIPv6CPNak`, `sendNCPConfigureRequest`), `internal/component/l2tp/subscriber/cmd/subscriber.go` (`sessionFull` printing `"ipv6-prefix"`), `internal/component/l2tp/pppoeclient/ipv6cp_client.go` (client IPv6CP peer), and `internal/le/interoplab/pppoe/check_ipv6cp.go` (PPPoE interop capture/replay). No Python or shell scripts encode or decode `0x8057` or DHCPv6-PD frames in this repository.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| PPP IPv6CP (`0x8057`) | writer | `internal/component/l2tp/ppp/ncp.go` (`sendNCPConfigureRequest`, `sendNCPConfigureNakOrReject`, `sendNCPConfigureAck`, `absorbIPv6CPNak`) | Direct read of `ncp.go`: `absorbIPv6CPNak` never tracked last sent Nak IID; `runNCPPhase` declined before starting | Change: enable when IPv6 pool configured; break oscillation in `absorbIPv6CPNak` per RFC 5072 §4.1 |
| PPP IPv6CP (`0x8057`) | reader | External PPP peers (`pppd 2.5.5` in `test/interop-l2tp/` and `test/interop-pppoe/`), `internal/component/l2tp/pppoeclient/ipv6cp_client.go` (`clientIPv6CP.handle`), `internal/test/fixture/tunnel_fixture_l2tp_ppp.go`, `internal/le/interoplab/pppoe/check_ipv6cp.go` (`parseIPv6CPFrames`) | Direct read of `ipv6cp_client.go`, `check_ipv6cp.go`, and `tunnel_fixture_l2tp_ppp.go` | Preserve external peers and `pppoeclient`; fix `check_ipv6cp.go` MAC/attribution checks; extend `tunnel_fixture_l2tp_ppp.go` to speak `0x8057` |
| DHCPv6-PD (`UDP/547`) | writer | `internal/component/l2tp/ppp/ipv6_service.go` (`noPrefixAvailReply`, `handleDHCPv6`, `handleRebind`), `internal/component/l2tp/ppp/dhcpv6.go` (`buildDHCPv6StatusReply`, new IA_PD status builder) | Direct read of `ipv6_service.go` and `dhcpv6.go`: `noPrefixAvailReply` sent type 7 `Reply` with top-level status; `DHCPv6Rebind` dropped | Change: emit RFC 9915 §18.3.9 `Advertise` (type 2) with `IA_PD(NoPrefixAvail)`; handle `Rebind` (type 6) with `Reply` (refreshed lifetimes or `IA_PD(NoBinding)`); preserve `Release` `Reply(Success)` |
| DHCPv6-PD (`UDP/547`) | reader | External DHCPv6-PD clients (subscriber CPEs, `internal/plugins/iface/dhcp/` client, `internal/component/l2tp/ppp/ipv6_service_test.go`, L2TP wire fixture) | Direct read of `ipv6_service.go` and `standards/rfc/full/rfc9915.txt` §§18.3.5, 18.3.9 | Change unit test expectations where an old test asserted the buggy top-level `Reply` (subject to `ze-test-judge` approval per `ai/META-DECISIONS.md`); external RFC 9915 clients gain conformant interop |
| PPP ICMPv6 RA (`Type 134`) | writer | `internal/component/l2tp/ppp/ra_send.go` (`raSender.send`, `stopRASender`), `internal/core/ndp/` (`BuildRA`) | Direct read of `ra_send.go` and `ipv6_service_start.go`: already implemented, unreachable until IPv6CP opens | Preserve wire format unchanged; newly exercised end to end |
| PPP ICMPv6 RA (`Type 134`) | reader | Linux kernel IPv6 stack on subscriber `pppN` (`test/interop-l2tp/`), `internal/test/fixture/tunnel_fixture_l2tp_ppp.go` | Direct read of `tunnel_fixture_l2tp_ppp.go` (`tunnelL2TPPPPData`) | Preserve kernel reader; extend `tunnel_fixture_l2tp_ppp.go` to inspect `0x0057` before `silent` drop |
| CLI JSON `show subscriber` (`ipv6-prefix`) | writer | `internal/component/l2tp/subscriber_bridge.go` and `internal/component/l2tp/pppoe/subsystem.go` -> `subscriber.DefaultRegistry` (`Session.IPv6Prefix`) | Direct read of `subscriber/events/events.go` and `plan/journal/unwired-feature.md` (`subscriber.Session.IPv6Prefix`) | Change: populate `Session.IPv6Prefix` on `EventSessionPrefixAssigned` and clear on `EventSessionPrefixReleased` / `ClearReleasedFamily` |
| CLI JSON `show subscriber` (`ipv6-prefix`) | reader | `internal/component/l2tp/subscriber/cmd/subscriber.go` (`sessionFull` printing `"ipv6-prefix"`) and external REST/gRPC/CLI callers | Direct read of `subscriber/cmd/subscriber.go` | Preserve existing JSON key name `"ipv6-prefix"` (omitted when zero); newly populated when DHCPv6-PD delegates a prefix |

### Integration Points
- `poolPlugin.handle`, `handlePrefix`, `releasePrefixBySubscriberID`, `onSessionDown` (`internal/component/l2tp/plugins/pool/register.go`)
- `ppp.IPResponseArgs` (`internal/component/l2tp/ppp/manager.go`) and `pppSession.requestIPv6CPInterfaceID` / `afterLCPOpenIPv6Service` (`ncp.go`, `session_run.go`)
- `startIPv6Service` (`internal/component/l2tp/ppp/ipv6_service_start.go`) and `IPv6Service` (`ipv6_service.go`)
- `pppoe/drain.go::startPPPoEPoolDrain`, `pppoe/subsystem.go`, `l2tp/reactor_kernel.go`, `l2tp/subscriber_bridge.go`, `l2tp/route_observer.go`, `subscriber/events/events.go`

### Architectural Verification

| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Pool -> `IPResponseArgs` -> `pppSession` -> `startIPv6Service` -> `ppp.Event` -> transport (with L2TP notice ticket) -> `subscriber.DefaultRegistry` & `subevents` -> `subscriberRouteObserver`. |
| No unintended coupling (components stay isolated) | Yes | `internal/component/l2tp/ppp` remains a pure leaf package with zero imports of `l2tp`, `pppoe`, `subscriber`, or `plugins/pool`. |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `ipv6PrefixPool`, `handlePrefix`, `releasePrefixBySubscriberID`, `IPResponseArgs` closure pattern, `installLinkLocal`, `raSchedule`, `stopRASender`, and `subscriberRouteObserver`. |
| Zero-copy preserved where applicable (refs, not copies) | Yes | DHCPv6 replies encode directly into stack `[512]byte` buffers (`checkedBuildDHCPv6Reply`); PPP frames continue using `frameBufPool`. |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | Uses existing `l2tp.RegisterPoolHandler`, `subscriber.EventBus` event registrations, and existing `show subscriber` / `show l2tp pool` commands; no core package edited. |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `internal/component/l2tp/events/events.go`, `internal/component/l2tp/subscriber/events/events.go`, `internal/component/l2tp/ppp/events.go`, and `internal/le/interoplab/l2tp/scenarios.go`: both L2TP (`l2tpevents`) and subscriber (`subevents`) bus events register via `events.Register`, and new L2TP interop scenarios register via `registerStandardScenario` in `init()`. |

## Risks & Assumptions

### Assumptions

| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|------------|---------------------------------|----------|--------------|--------|
| A-1 | Configuring an IPv6 prefix-delegation pool (`ipv6-pd` or `named-ipv6-pool`) is the sole operator opt-in that causes the static pool plugin to accept IPv6CP requests; sessions without a matching IPv6 pool continue to decline cleanly | Spec Task + Owner confirmation at Research Gate + `internal/component/l2tp/plugins/pool/register.go` (`handlePrefix` pool selection) | Existing IPv4-only deployments would start offering IPv6CP unexpectedly | Unit tests of unconfigured vs default vs named IPv6 pools + existing IPv4-only `.ci` and interop suites | unvalidated |
| A-2 | Passing `AllocPrefix` and `ReleasePrefix` closures on `ppp.IPResponseArgs` works cleanly for both L2TP and PPPoE without breaking the `ppp` leaf-package boundary | `internal/component/l2tp/ppp/manager.go` (`IPResponseArgs`), `internal/component/l2tp/plugins/pool/radius.go` (`peerNegotiatedAnswer`), `ai/doors/access-security.md` | Would violate `core-design.md` §19 or fail `./le arch tier check` | `./le arch tier check` + unit tests for L2TP and PPPoE paths | unvalidated |
| A-3 | Fixing the two live DHCPv6-PD server wire bugs (`NoPrefixAvail` sent as `DHCPv6Advertise` with `IA_PD`-encapsulated status per RFC 9915 §18.3.9, and `DHCPv6Rebind` per §18.3.5) is required before enabling the server path | `standards/rfc/full/rfc9915.txt` §§18.3.5, 18.3.9 + direct read of `ipv6_service.go` and `dhcpv6.go` | A live subscriber hitting pool exhaustion or Rebind would fail RFC 9915 conformance | Unit tests for `handleSolicit` exhaustion and `handleRebind` (bound and unbound) | unvalidated |
| A-4 | `installLinkLocal` in `internal/component/l2tp/ppp/ipv6_service.go` already assigns the RFC 5072 Section 5 link-local pair on `pppN` before RA and DHCPv6 start | Direct source read of `ipv6_service.go` (`installLinkLocal`) and `ipv6_service_start.go` (`startIPv6Service`) | RA packets would lack a valid link-local source address in QEMU and Docker labs | Verified in `ppp-ipv6cp-negotiation` QEMU `.ci` and L2TP/PPPoE interop labs | unvalidated |
| A-5 | The real-kernel RA zero-lifetime default-route drop interop scenario must keep the client's `ppp0` interface up (dropping Ze's Terminate-Ack/CDN at the relay) so `ip -6 route show default` empties solely because of Ze's `RouterLifetime=0` RA rather than interface deletion | `internal/le/interoplab/l2tp/avprelay/pppinject.go` + Linux kernel route lifecycle | Scenario would be vacuous and pass even if Ze sent no cease RA | Forced-RED discrimination run (removing `sender.send(raCeaseLifetime)` causes the scenario to fail) | unvalidated |
| A-6 | The three latent bugs in `internal/le/interoplab/pppoe/check_ipv6cp.go` and `scenarios.go` (missing `ipv6-session` sysctl on Ze AC containers, `firstClientRequest` assuming Ze never sends IPv6CP Configure-Request first, and `hasCode` instead of `zeAnswer` in the missing-option checker) must be fixed to unblock the two PPPoE interop scenarios honestly | Direct source read of `check_ipv6cp.go` and `ncp.go` (`runNCPPhase` sends Ze's Configure-Request immediately on pool accept) | Both PPPoE scenarios would flake or pass vacuously once IPv6CP is enabled | Running both scenarios live with forced-RED discrimination | unvalidated |

### Risks

| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Unconfigured IPv4-only deployment starts accepting IPv6CP and disrupts IPv4-only peers | Existing IPv4-only L2TP/PPPoE `.ci` or interop tests see unexpected `0x8057` frames | Default `handleIPv6` refuses whenever `v6pool == nil` and no matching `v6namedPools` or valid `DelegatedIPv6Prefix` exists; dedicated unit test verifies refusal |
| R-2 | Pool config reload between IPv6CP accept and DHCPv6 Solicit allocates from a retired pool | Stale bitmap usage or leaked prefix across reload | `AllocPrefix` closure calls `p.handlePrefix` under `p.v6mu.Lock()`, reading the live pool on demand rather than capturing a `*ipv6PrefixPool` pointer |
| R-3 | Prefix leaked or double-allocated across DHCPv6 Solicit retries, IPv6CP TLD/reopen, LCP renegotiation, or abrupt teardown | `show l2tp pool` shows non-zero `allocated` after session closes, or reopen fails with `"prefix already allocated"` | `handleSolicit` reuses `s.delegatedPrefix` on retry; `IPv6Service.Stop()` releases via `cleanupPrefix` -> `ReleasePrefix` -> `releasePrefixBySubscriberID` on TLD and renegotiation; `poolPlugin.onSessionDown` performs idempotent `LoadAndDelete` fallback; `renegotiateNCP` retains `allocPrefix`/`releasePrefix` closures |
| R-4 | Deadlock during teardown if `dhcpv6ServerLoop` blocks in `OnPrefixAssigned`/`OnPrefixReleased` sending onto `Driver.EventsOut()` while `IPv6Service.Stop()` waits for `dhcpStop()` | Test timeout or goroutine dump stuck in `dhcpStop()` / `sendEvent` | `OnPrefixAssigned`/`OnPrefixReleased` select on `s.stopCh`, `s.sessStop`, and service context cancellation so they never block shutdown |
| R-5 | L2TP prefix assign/release event overtakes `SessionDown` and leaves a zombie route in `subscriberRouteObserver` | Route remains in redistribute table after teardown under churn | `handleSessionPrefixAssigned` / `handleSessionPrefixReleased` take the tunnel's notice-order ticket under `tunnelsMu` and deliver after unlock, matching `handleSessionIPAssigned` / `handleSessionIPReleased` |
| R-6 | Pool exhausts between IPv6CP accept and DHCPv6 Solicit | Subscriber receives malformed reply or session drops | `handleSolicit` sends RFC 9915 §18.3.9 `Advertise` carrying `IA_PD(NoPrefixAvail)`, leaving IPv6CP and IPv4 intact |
| R-7 | Existing `ipv6_service_test.go` unit test asserts the pre-fix top-level `DHCPv6Reply` `NoPrefixAvail` encoding | Unit test fails after fixing `noPrefixAvailReply` to RFC 9915 §18.3.9 | Route the test expectation change through independent `ze-test-judge` approval citing `standards/rfc/full/rfc9915.txt` Section 18.3.9 |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | IPv4-only subscriber sessions could receive unexpected IPv6CP frames (if opt-in guard fails), IPv6 subscribers could leak pool prefixes or stall teardown (if `EventsOut` blocks), or delegated prefixes could linger in redistribution after teardown. |
| How is it reverted? | Single clean commit revert; no config schema migration, no persisted state format change, and IPv4-only configs remain unchanged. |
| Who else touches this path? | `plan/post-release/features/spec-l2tp-ipv6-subscriber-dns.md` (depends on this spec for RDNSS and DHCPv6 option 23), `plan/post-release/features/spec-radius-rfc3162-ipv6-attributes.md` (adds RADIUS attr 100/123 extraction; currently lists the `unwired-feature.md` `Session.IPv6Prefix` row which this spec resolves). |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Subscriber IPv6CP with `ipv6-pd` configured in QEMU guest | → | `poolPlugin.handle` accepts IPv6 -> `runNCPPhase` -> `afterLCPOpenIPv6Service` -> `startIPv6Service` (link-local + DHCPv6-PD) | `test/l2tp/ppp-ipv6cp-negotiation.ci` |
| Subscriber session teardown in QEMU guest | → | `stopRASender` emits `RouterLifetime=0` RA on PPP `0x0057` before CDN | `test/l2tp/ppp-ipv6-cease-ra.ci` |
| Real `pppd 2.5.5` PPPoE host sending zero / missing IID | → | `poolPlugin.handle` + `evalIPv6CPRequest` on PPPoE access concentrator | `ipv6cp-zero-identifier`, `ipv6cp-missing-option` (`test/interop-pppoe/scenarios/`) |
| Real `xl2tpd` + `pppd 2.5.5` IPv4-only (`noipv6`) client on dual-stack LNS | → | `stopRejectedNCP(AddressFamilyIPv6)` stops IPv6CP and preserves IPv4 | `l2tp-lns-ipv4-only-pppd-rejects-ipv6cp` (`test/interop-l2tp/scenarios/`) |
| Real `xl2tpd` + `pppd 2.5.5` dual-stack client receiving IPv6CP Terminate-Request | → | `withdrawNCPFamily(AddressFamilyIPv6)` -> `stopIPv6Service` -> `EventSessionIPReleased` -> reopen | `l2tp-lns-pppd-ipv6cp-terminate-after-up` (`test/interop-l2tp/scenarios/`) |
| Real `xl2tpd` + `pppd 2.5.5` client receiving zero-lifetime RA with `ppp0` held up | → | `stopRASender` -> client kernel removes `default proto ra` | `l2tp-lns-pppd-ra-cease-drops-default-route` (`test/interop-l2tp/scenarios/`) |
| Delegated prefix assigned via DHCPv6-PD Request | → | `IPv6Service.handleRequest` -> `EventSessionPrefixAssigned` -> `subscriber.DefaultRegistry` + `subscriberRouteObserver` | `TestSessionPrefixAssignedPublishesRegistryAndRouteObserver` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `poolPlugin.handle` receives `EventIPRequest{Family: AddressFamilyIPv6}` with `ipv6-pd` configured, with matching `named-ipv6-pool` selected by `FramedIPv6Pool`, or with valid `DelegatedIPv6Prefix` | Returns `Accept: true` with non-nil `AllocPrefix` and `ReleasePrefix` closures bound to `req.SubscriberID` that allocate from and release back to the live IPv6 prefix pool on both L2TP and PPPoE; `startPPPoEPoolDrain` resolves the current pool handler per request | Unconfigured IPv6 deployments (no `ipv6-pd`, no matching `named-ipv6-pool`, no valid `DelegatedIPv6Prefix`) and requests referencing an unknown `FramedIPv6Pool` name MUST still return `Accept: false` so IPv4-only deployments remain unaffected |
| AC-2 | A session receives a pool IPv6 decline on LCP lifetime 1, then a pool reload configures `ipv6-pd`, and LCP restarts into lifetime 2 | Lifetime 1 sets per-lifetime `ipv6cpDeclined` (Protocol-Rejecting `0x8057` while keeping IPv4 up) without mutating `disableIPv6CP`; `resetNCP` clears `ipv6cpDeclined`, and lifetime 2 re-queries the pool handler and opens IPv6CP | Sessions whose operator configuration explicitly sets `disable-ipv6cp` (`StartSession.DisableIPv6CP == true`) keep `disableIPv6CP == true` across LCP lifetimes because that reflects operator policy, not a transient pool state |
| AC-3 | Live `IPv6Service` receives DHCPv6 `Solicit`, `Request`, `Renew`, `Rebind`, and `Release` (plus `Solicit` against an exhausted pool) | `Solicit` delegates a prefix from `allocPrefix` in `Advertise`; `Request` installs the route on `pppN` and returns `Reply`; `Renew` and bound `Rebind` return `Reply` with refreshed lifetimes; unbound `Rebind` returns `Reply` with `IA_PD(NoBinding)`; `Solicit` when exhausted returns `Advertise` (type 2) carrying `IA_PD(NoPrefixAvail)` per RFC 9915 §18.3.9; `Release` and `Stop()` remove the dataplane route and release the pool slot via `ReleasePrefix` | DHCPv6 `Information-Request` (type 11) and `DNS_SERVERS` (option 23) remain unimplemented here because IPv6 subscriber DNS is scoped to `plan/post-release/features/spec-l2tp-ipv6-subscriber-dns.md` |
| AC-4 | A subscriber session (L2TP or PPPoE) completes DHCPv6-PD `Request`, then later receives DHCPv6 `Release`, IPv6CP `Terminate-Request`, or session teardown | `show subscriber id <id> detail` prints `"ipv6-prefix"` with the delegated prefix while active and omits it after release/teardown; `subscriberRouteObserver` emits an Add for the delegated prefix on assignment (and replays it on `ReplayRequestEvent`) and a Remove on release, IPv6CP TLD, or session teardown, under the L2TP tunnel notice-order ticket for L2TP | Sessions that open IPv6CP without completing DHCPv6-PD `Request` keep `"ipv6-prefix"` omitted and emit no delegated-prefix route because no prefix has been committed to the subscriber |
| AC-5 | Server-side IPv6CP receives a peer `Configure-Nak` echoing the IID Ze sent in its own last `Configure-Nak` (`RFC5072-4.1-8`), and IPv6CP runs with negotiated MRU/MTU at 1280 vs below 1280 (`RFC5072-2-2`) | `absorbIPv6CPNak` draws a fresh valid IID distinct from the echoed Nak IID (`RFC5072-4.1-8`) and sends a new `Configure-Request` with it; IPv6CP starts at 1280 and is disabled/refused below 1280 with tagged tests and recorded discrimination proofs for both `RFC5072-4.1-8` and `RFC5072-2-2` | Peer `Configure-Nak` suggestions that differ from Ze's last sent Nak IID continue to be adopted verbatim per RFC 5072 §4.1 (`RFC5072-4.1-7`) |
| AC-6 | QEMU guest runs `test/l2tp/ppp-ipv6cp-negotiation.ci` and `test/l2tp/ppp-ipv6-cease-ra.ci` against real kernel `l2tp_ppp` + `ppp_generic` | `ppp-ipv6cp-negotiation.ci` reaches IPv6CP Opened, verifies the negotiated link-local on `pppN`, completes DHCPv6-PD prefix delegation, and confirms the kernel holds zero routes with next hop `fe80::`; `ppp-ipv6-cease-ra.ci` confirms an initial `RouterLifetime=1800` RA arrives on PPP `0x0057` and teardown delivers a final `RouterLifetime=0` RA on `0x0057` before CDN | None — both functional tests must pass green on Ze's Linux kernel with no skipped assertions |
| AC-7 | PPPoE interop lab runs `ipv6cp-zero-identifier` and `ipv6cp-missing-option` against `pppd 2.5.5` | Both scenarios run with `ipv6-pd` configured and IPv6 enabled on both containers, match client frames by MAC and Ze answers via `zeAnswer`, pass live (zero IID Naked with usable suggestion then Acked; missing IID option Naked once then Acked), and each has a recorded forced-RED run; the same work removes both names from `awaitingSpec` (`internal/le/interoplab/pppoe/awaiting.go`), so a run with no selector, which is what the nightly starts, holds both scenarios again and prints no `LEFT OUT` line for either | None — `errIPv6CPNeverEngaged` is no longer hit when `ipv6-pd` is configured; an unconfigured IPv4-only scenario continues to decline IPv6CP |
| AC-8 | L2TP interop lab runs `l2tp-lns-ipv4-only-pppd-rejects-ipv6cp`, `l2tp-lns-pppd-ipv6cp-terminate-after-up`, and `l2tp-lns-pppd-ra-cease-drops-default-route` against `xl2tpd` + `pppd 2.5.5` (and FreeRADIUS for `Framed-IPv6-Route`) | `l2tp-lns-ipv4-only-pppd-rejects-ipv6cp` proves Ze stops sending `0x8057` after `noipv6` Protocol-Reject and keeps IPv4 up past `ncp timeout`; `l2tp-lns-pppd-ipv6cp-terminate-after-up` proves injected IPv6CP `Terminate-Request` draws `Terminate-Ack`, withdraws IPv6 link-local, `Framed-IPv6-Route`, and `show subscriber` `ipv6-interface-id` while IPv4 stays up, and all three return on renegotiation; `l2tp-lns-pppd-ra-cease-drops-default-route` proves the real client kernel installs `default proto ra` from Ze's initial RA and drops it on Ze's `RouterLifetime=0` RA while `ppp0` remains UP; all three carry recorded forced-RED runs | None — every scenario must fail under its corresponding reverted behavior and pass live on a kernel carrying `l2tp` + `l2tp-ppp` |
| AC-9 | L2TP interop lab runs `l2tp-lns-dhcpv6-pd-delegates-prefix`: `ipv6-pd` configured on Ze, `xl2tpd` + `pppd 2.5.5` on the subscriber side, and a DHCPv6 client of another implementation asking for `IA_PD` on `ppp0` | The client's Solicit and Request are answered and it holds the prefix Ze delegated; Ze has the route to that prefix on `pppN` and prints it as `ipv6-prefix` in `show subscriber`; a Renew keeps the same prefix; the client's Release removes the route and returns the prefix to the pool; the scenario carries a recorded forced-RED run | None: the unit tests and the QEMU tests build the client's messages from Ze's own reading of RFC 9915, so only this scenario proves the exchange with another implementation |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|---------------------|-----------------------|
| 1 | Operator configures `l2tp pool ipv6-pd` and a dual-stack L2TP subscriber dials in | `ze.conf` -> `l2tp-pool` -> `poolPlugin.handle` accepts IPv6 -> `runNCPPhase` -> IPv6CP Opened -> `startIPv6Service` (`installLinkLocal`, RA, DHCPv6-PD) -> `EventSessionPrefixAssigned` -> `subscriber.DefaultRegistry` & `subscriberRouteObserver` | `test/l2tp/ppp-ipv6cp-negotiation.ci`, `TestSessionPrefixAssignedPublishesRegistryAndRouteObserver` |
| 2 | Dual-stack subscriber tears down its session | PPP teardown -> `stopRASender` sends `RouterLifetime=0` RA over `0x0057` -> `cleanupPrefix` removes route & calls `ReleasePrefix` -> `EventSessionPrefixReleased` withdraws registry & redistributed route -> client kernel drops `default proto ra` | `test/l2tp/ppp-ipv6-cease-ra.ci`, `l2tp-lns-pppd-ra-cease-drops-default-route` |
| 3 | IPv4-only subscriber (`noipv6`) dials a dual-stack LNS | Ze offers IPv6CP -> `pppd` sends LCP Protocol-Reject (`0x8057`) -> `stopRejectedNCP` stops IPv6CP -> IPv4 stays up past `ncp timeout` | `l2tp-lns-ipv4-only-pppd-rejects-ipv6cp` |
| 4 | Dual-stack L2TP subscriber closes and reopens IPv6CP while IPv4 stays up | Relay injects IPv6CP `Terminate-Request` -> Ze `Terminate-Ack` + withdraws IPv6 link-local, `Framed-IPv6-Route`, and `ipv6-interface-id` -> IPv4 traffic continues -> `pppd` renegotiates IPv6CP and all three return | `l2tp-lns-pppd-ipv6cp-terminate-after-up` |
| 5 | PPPoE host offers zero or missing IPv6CP Interface-Identifier to Ze access concentrator | `pppoe/drain.go` -> `poolPlugin.handle` accepts IPv6 -> `evalIPv6CPRequest` Naks zero IID with usable suggestion and Naks missing IID once then Acks | `ipv6cp-zero-identifier`, `ipv6cp-missing-option` |

## 🧪 TDD Test Plan

### Unit Tests

| Test | Validates | Status |
|------|-----------|--------|
| `TestPoolHandleIPv6DeclinesWhenUnconfigured` (`internal/component/l2tp/plugins/pool/`) | AC-1: returns `Accept: false` when no `ipv6-pd`, `named-ipv6-pool`, or RADIUS prefix exists | |
| `TestPoolHandleIPv6AcceptsWithDefaultAndNamedPools` (`internal/component/l2tp/plugins/pool/`) | AC-1: accepts with working `AllocPrefix`/`ReleasePrefix` closures for default pool, matching named pool, and RADIUS delegated prefix; declines unknown named pool; reload-safe allocation | |
| `TestPPPoEPoolDrainResolvesHandlerPerRequest` (`internal/component/l2tp/pppoe/`) | AC-1: `startPPPoEPoolDrain` picks up a newly registered pool handler without restarting PPPoE | |
| `TestNCPDeclinedIPv6CPResetsOnLCPRestart` (`internal/component/l2tp/ppp/`) | AC-2: transient pool decline sets `ipv6cpDeclined` and clears in `resetNCP`, while operator `DisableIPv6CP` stays true across restarts | |
| `TestHandleSolicitNoPrefixAvailSendsAdvertiseWithIAPDStatus` (`internal/component/l2tp/ppp/`) | AC-3: RFC 9915 §18.3.9 `Advertise` (type 2) with `IA_PD` encapsulating `NoPrefixAvail` | |
| `TestHandleRebindRefreshesBoundAndRejectsUnbound` (`internal/component/l2tp/ppp/`) | AC-3: RFC 9915 §18.3.5 `Rebind` returns `Reply` with lifetimes when bound and `IA_PD(NoBinding)` when unbound | |
| `TestIPv6ServiceStopDoesNotDeadlockWhenEventsOutFull` (`internal/component/l2tp/ppp/`) | R-4 / AC-3: `OnPrefixAssigned`/`OnPrefixReleased` unblock on `stopCh`/`sessStop` so `Stop()` joins cleanly | |
| `TestSessionPrefixAssignedPublishesRegistryAndRouteObserver` (`internal/component/l2tp/` and `internal/component/l2tp/pppoe/`) | AC-4: L2TP (in tunnel ticket order) and PPPoE populate/clear `Session.IPv6Prefix`, `ClearReleasedFamily` clears `IPv6Prefix`, and `subscriberRouteObserver` emits Add, Replay, and Remove | |
| `TestRFC5072OscillationBreakDrawsFreshIID` (`internal/component/l2tp/ppp/`) | AC-5 / `RFC5072-4.1-8`: tagged unit + discrimination record proving `absorbIPv6CPNak` draws a fresh IID when peer Nak matches Ze's last sent Nak IID | |
| `TestRFC5072MinimumIPv6MTUFloor` (`internal/component/l2tp/ppp/`) | AC-5 / `RFC5072-2-2`: tagged unit + discrimination record proving 1280 MTU floor enforced on admission and negotiated MRU | |
| `TestCheckIPv6CPSelectsClientFrameByMAC` (`internal/le/interoplab/pppoe/`) | AC-7: unit test of `check_ipv6cp.go` proving Ze speaking first does not invert MACs and missing-option uses `zeAnswer` | |

### Boundary Tests (numeric inputs)

| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `ipv6-pd/delegation-length` (existing YANG, preserved) | `48..64` (and `>= block.Bits()`, spread `<= 24`) | `64` | `47` | `65` |
| IPv6 minimum PPP link MRU/MTU (`RFC5072-2-2`) | `>= 1280` | `1280` | `1279` | N/A (bounded by PPPoE 1492 / L2TP 1500) |
| DHCPv6-PD IAID / lifetimes / DUID length (RFC 9915 §11.1) | DUID `1..128` octets | `128` | `0` | `129` |

### Functional Tests

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ppp-ipv6cp-negotiation` | `test/l2tp/ppp-ipv6cp-negotiation.ci` (driving extended L2TP wire fixture in `internal/test/fixture/tunnel_fixture_l2tp_ppp.go`) | Real kernel PPPoL2TP session in QEMU guest with `ipv6-pd` configured negotiates IPv6CP to Opened, installs link-local on `pppN`, delegates a `/56` via DHCPv6-PD, displays `ipv6-prefix` in `show subscriber`, and confirms zero kernel routes have next hop `fe80::` | |
| `ppp-ipv6-cease-ra` | `test/l2tp/ppp-ipv6-cease-ra.ci` (driving extended L2TP wire fixture in `internal/test/fixture/tunnel_fixture_l2tp_ppp.go`) | Real kernel PPPoL2TP session in QEMU guest observes initial `RouterLifetime=1800` RA on PPP `0x0057`, triggers PPP-side teardown, and observes the final `RouterLifetime=0` RA on `0x0057` before CDN | |

### Interop Tests (Scope: protocol)

| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ipv6cp-zero-identifier` | `test/interop-pppoe/scenarios/` | `pppd 2.5.5` (`rp-pppoe`) | Ze access concentrator Naks a zero IPv6CP IID with a usable non-zero suggestion and Acks the peer's follow-up carrying that suggestion | |
| `ipv6cp-missing-option` | `test/interop-pppoe/scenarios/` | `pppd 2.5.5` (`rp-pppoe`) | Ze access concentrator Naks a tagless IPv6CP Configure-Request once and Acks the peer's second tagless request (one-shot rule) | |
| `l2tp-lns-ipv4-only-pppd-rejects-ipv6cp` | `test/interop-l2tp/scenarios/` | `xl2tpd 1.3.20` + `pppd 2.5.5` (`noipv6`) | Dual-stack Ze LNS stops sending `0x8057` after `noipv6` Protocol-Reject and keeps IPv4 up past a short `ncp timeout` | |
| `l2tp-lns-pppd-ipv6cp-terminate-after-up` | `test/interop-l2tp/scenarios/` | `xl2tpd 1.3.20` + `pppd 2.5.5` + FreeRADIUS 3.2.10 | Injected IPv6CP `Terminate-Request` draws `Terminate-Ack`, withdraws IPv6 link-local, `Framed-IPv6-Route`, and `show subscriber` `ipv6-interface-id` while IPv4 stays up, and all three return on renegotiation | |
| `l2tp-lns-pppd-ra-cease-drops-default-route` | `test/interop-l2tp/scenarios/` | `xl2tpd 1.3.20` + `pppd 2.5.5` | Real Linux client kernel installs `default via fe80::... dev ppp0 proto ra` on Ze's initial RA and drops it on Ze's final `RouterLifetime=0` RA while the relay holds teardown control frames so `ppp0` stays UP | |
| `l2tp-lns-dhcpv6-pd-delegates-prefix` | `test/interop-l2tp/scenarios/` | `xl2tpd 1.3.20` + `pppd 2.5.5` + a DHCPv6 client that `Dockerfile.lac` does not hold yet | AC-9: Ze's DHCPv6-PD server delegates, renews and releases a prefix with a client of another implementation | |

## Subsystems changed

- `internal/component/l2tp` - handle `EventSessionPrefixAssigned`/`EventSessionPrefixReleased` under tunnel notice-order tickets, update `subscriberBridge` (`Session.IPv6Prefix`), and track/emit/replay delegated prefixes in `subscriberRouteObserver`.
- `internal/component/l2tp/events` - register typed L2TP EventBus handles (`SessionPrefixAssigned`, `SessionPrefixReleased`) via `events.Register`.
- `internal/component/l2tp/plugins/pool` - accept `AddressFamilyIPv6` in `poolPlugin.handle` when a matching IPv6 prefix pool applies, returning `AllocPrefix`/`ReleasePrefix` closures, and repair inaccurate YANG descriptions in `yang/`.
- `internal/component/l2tp/ppp` - split per-lifetime `ipv6cpDeclined` from `disableIPv6CP`, carry `AllocPrefix`/`ReleasePrefix` on `IPResponseArgs`, pass them and cancellation-aware prefix lifecycle callbacks to `startIPv6Service`, fix DHCPv6-PD `NoPrefixAvail` Advertise encoding and add `Rebind` handling, add RFC 5072 §4.1 oscillation breaking in `absorbIPv6CPNak`, and add tagged `RFC5072-2-2` / `RFC5072-4.1-8` discrimination tests.
- `internal/component/l2tp/pppoe` - resolve `subscriber.GetPoolHandler` per request in `startPPPoEPoolDrain`, and handle `EventSessionPrefixAssigned`/`EventSessionPrefixReleased` in `Subsystem` to update `subscriber.DefaultRegistry` and `subevents`.
- `internal/component/l2tp/subscriber/events` - add `SessionPrefixAssigned`/`SessionPrefixReleased` events and clear `Session.IPv6Prefix` in `ClearReleasedFamily`.
- `internal/le/interoplab/pppoe` - enable `ipv6-session` sysctls in `prepareZeAccessConcentrator` and fix client-MAC matching and `zeAnswer` attribution in `check_ipv6cp.go`.
- `internal/le/interoplab/l2tp` - add IPv6 sysctl support on L2TP lab containers, register and implement checkers for the three new L2TP IPv6 interop scenarios.
- `internal/le/interoplab/l2tp/avprelay` - add `/run/ipv6cp-terminate` injection marker and optional teardown-control hold mode for the non-vacuous RA-cease default-route drop proof.

### Integration Checklist

| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Existing `ipv6-pd` and `named-ipv6-pool` containers in `internal/component/l2tp/plugins/pool/yang/ze-l2tp-pool-conf.yang` are reused unchanged; only stale description text is corrected |
| YANG validation constraints | N-A | No new YANG leaves added; existing `48..64` range and Go overlap checks already enforce constraints |
| YANG custom validators | N-A | Existing `validatePoolIPv6Blocks` already validates non-overlap and prefix bounds |
| CLI commands/flags | No | `show l2tp pool` already renders `ipv6-pd` / `named-ipv6-pools`, and `show subscriber id <id> detail` already renders `"ipv6-prefix"` |
| CLI grammar (keyword before value) | N-A | No CLI commands or flags added or changed |
| Editor autocomplete | N-A | Existing YANG nodes already auto-complete |
| Functional test for new RPC/API | Yes | `test/l2tp/ppp-ipv6cp-negotiation.ci` and `test/l2tp/ppp-ipv6-cease-ra.ci` exercise the full subscriber lifecycle and `show subscriber` output |
| Pipe completeness | N-A | No new command renderers; existing `show subscriber` and `show l2tp pool` already route through `ApplyPipes` |
| Env var registration | N-A | No new environment variables |
| Doctor check for runtime dependencies | No | No new kernel module, file path, socket, port, or binary; `l2tp`, `l2tp-ppp`, `pppoe`, and `ppp_generic` are already enrolled in `kernelcap` |
| Doctor code per problem class | No | No new problem class or `Warn`/`Error` log path introduced; existing pool-exhaustion, MTU-below-1280, and `doctor-ppp-cleanup` diagnostics remain in force |
| Prometheus counters/metrics | No | Existing subscriber session and malformed-frame metrics cover IPv6CP sessions without new series |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP family change |

### Documentation Update Checklist (BLOCKING)

| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/l2tpv2-bng.md` and `features/pppoe-access.md` (update subscriber IPv6 status while keeping Level `experimental` per first-release ruling) |
| 2 | Config syntax changed? | No | Reuses existing `l2tp pool ipv6-pd` and `named-ipv6-pool` syntax |
| 3 | CLI command added/changed? | No | No CLI command syntax changed |
| 4 | API/RPC added/changed? | No | No RPC paths added; existing `show subscriber` JSON field `"ipv6-prefix"` simply becomes populated |
| 5 | Plugin added/changed? | Yes | `docs/guide/l2tp.md` (correct IPv4-only summary for `l2tp-pool`) |
| 6 | Has a user guide page? | Yes | `docs/guide/l2tp.md`, `docs/guide/pppoe.md` (fix stale `TunnelID`/`SessionID` identity claim and document IPv6 subscriber pool opt-in) |
| 7 | Wire format changed? | No | `docs/architecture/wire/l2tp.md` covers L2TPv2 framing only, unchanged; PPP IPv6CP and DHCPv6-PD follow RFC 5072 and RFC 9915 |
| 8 | Plugin SDK/protocol changed? | No | `pkg/plugin/` is untouched |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc5072.md` (close `RFC5072-2-2` and `RFC5072-4.1-8` gaps), `standards/rfc/short/rfc4861.md` (fix stale `ra_linux.go` refs), `standards/rfc/short/rfc9915.md` (honest note about experimental PPP DHCPv6-PD server) |
| 10 | Test infrastructure changed? | Yes | `docs/labs/l2tp-interop.md`, `docs/labs/pppoe-interop.md` (document new L2TP IPv6 scenarios, fix stale FRR/pppd version comments) |
| 11 | Affects daemon comparison? | No | Subscriber IPv6 remains Experimental / post-release, not a first-release supported comparison claim |
| 12 | Internal architecture changed? | Yes | `docs/architecture/l2tp/subscriber-session-model.md` (generalize prefix delegation to L2TP + PPPoE, document prefix events and `ClearReleasedFamily`), `docs/research/l2tpv2-ze-integration.md` (verify §9.5), `ai/digests/subscriber.md` |
| 13 | Route metadata keys added/changed? | No | No new route metadata keys |
| 14 | Prometheus counters added/changed? | No | No new Prometheus metrics |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/architecture/l2tp/subscriber-session-model.md` (`SessionPrefixAssigned`/`SessionPrefixReleased` subscriber events) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived via `./le spec citation anchors`: `docs/architecture/l2tp/subscriber-session-model.md`, `docs/architecture/l2tp/bng-1-radius-attributes.md` (unaffected on IPv4/RADIUS behavior), `docs/architecture/l2tp/bng-5-pppoe.md` (unaffected on VPP/discovery), `docs/research/l2tpv2-ze-integration.md`, `docs/architecture/testing/interop.md`, `docs/labs/l2tp-interop.md`, `docs/labs/pppoe-interop.md`, `docs/guide/l2tp.md`, `docs/guide/pppoe.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify `l2tp pool ipv6-pd` examples in `docs/guide/l2tp.md` and `docs/guide/pppoe.md` against `ze-l2tp-pool-conf.yang` |

## Design presentation

### What changes

When an operator configures an IPv6 prefix-delegation pool under `l2tp pool` (`ipv6-pd` or `named-ipv6-pool`), Ze's static pool plugin accepts IPv6 subscriber requests on both L2TP and PPPoE and hands the PPP session prefix allocate and release closures. IPv6CP then negotiates link-local interface identifiers (including RFC 5072 oscillation breaking), installs the link-local pair and any RADIUS `Framed-IPv6-Route` entries on `pppN`, starts RFC 4861 Router Advertisements (with a final zero-lifetime RA on teardown), and serves DHCPv6-PD (`Solicit`, `Request`, `Renew`, `Rebind`, `Release`, and RFC 9915 §18.3.9 `NoPrefixAvail` in `Advertise`). Delegated prefixes appear in `show subscriber id <id> detail` as `ipv6-prefix` and are advertised and withdrawn through the subscriber route observer. Deployments with no IPv6 pool configured continue to decline IPv6 and stay IPv4-only. Seven end-to-end tests (two QEMU functional `.ci` tests, two PPPoE interop scenarios, and three L2TP interop scenarios) prove the full path against real Linux kernels and `pppd 2.5.5`.

### Before and after

1. **Operator enables subscriber IPv6 with an `ipv6-pd` pool**
   - *Before:* Operator configures `l2tp { pool { ipv4 { ... } ipv6-pd { block 2001:db8:100::/48; delegation-length 56; } } }`. When a dual-stack subscriber connects, `poolPlugin.handle` answers `Accept: false` (`IPv6 not supported by static pool`), Ze Protocol-Rejects IPv6CP (`0x8057`), no RA or DHCPv6-PD server starts, and the subscriber receives IPv4 only.
   - *After:* `poolPlugin.handle` sees the configured `ipv6-pd` pool and accepts IPv6 with prefix closures. IPv6CP reaches Opened, `pppN` receives its `fe80::<localID>` / `fe80::<peerID>` link-local pair, Ze sends Router Advertisements (`M=1, O=1`, `RouterLifetime=1800`), DHCPv6-PD delegates `2001:db8:100::/56`, `show subscriber id <id> detail` prints `ipv6-prefix: 2001:db8:100::/56`, and the subscriber route observer announces `2001:db8:100::/56` for redistribution. On teardown, Ze emits a final `RouterLifetime=0` RA so the subscriber drops its default route immediately, withdraws the kernel and redistributed prefix routes, and returns the `/56` slot to the pool.
2. **Operator keeps an IPv4-only pool (no `ipv6-pd` or `named-ipv6-pool`)**
   - *Before:* `poolPlugin.handle` declines IPv6 and the session runs IPv4-only.
   - *After:* Unchanged — `poolPlugin.handle` declines IPv6 (`no IPv6 prefix pool configured`), IPv6CP never starts, and IPv4-only sessions behave identically. If the operator later reloads config to add `ipv6-pd`, a subsequent LCP lifetime on an existing session now re-queries the pool (instead of staying stuck on a stale `disableIPv6CP` flag) and brings IPv6 up.
3. **DHCPv6-PD pool exhaustion and client Rebind**
   - *Before:* A `Solicit` against an exhausted pool returned a `DHCPv6Reply` (message type 7) with a top-level status code, and a `Rebind` (message type 6) was silently dropped.
   - *After:* A `Solicit` against an exhausted pool returns a `DHCPv6Advertise` (message type 2) with `IA_PD` encapsulating `StatusCode=NoPrefixAvail` (RFC 9915 §18.3.9), and a `Rebind` returns a `DHCPv6Reply` with refreshed lifetimes when bound or `IA_PD(NoBinding)` when unbound (RFC 9915 §18.3.5).

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Move `PrefixHandler`/`PrefixReleaser` into `subscriber/handler_registry.go` and inject closures via `ppp.StartSession` separately in both L2TP and PPPoE | Duplicates transport plumbing across `l2tp` and `pppoe` and splits IPv6CP acceptance from prefix allocation across two registries, whereas `ppp.IPResponseArgs` already carries per-session pool callbacks across the `ppp` leaf boundary for both transports. |
| Have `poolPlugin.handlePrefix` write `Session.IPv6Prefix` to `subscriber.DefaultRegistry` and emit redistribution routes directly | `handlePrefix` runs at DHCPv6 `Solicit` before client `Request` and kernel route installation, and bypasses L2TP's tunnel notice-order ticket, creating a race with `SessionDown`. |
| Ship IPv6CP acceptance without wiring DHCPv6-PD delegation | Previously rejected (spec Task): leaves subscribers with an open IPv6CP link and M/O Router Advertisements pointing at a DHCPv6-PD server that hands out nothing. |
| Tear down the entire PPP session in the RA-cease interop scenario | Vacuous: `pppd` deletes `ppp0` on CDN/Terminate, which removes the client kernel's default route even if Ze never sent a zero-lifetime RA. Holding teardown control frames at the relay keeps `ppp0` up so only the `RouterLifetime=0` RA removes the route. |

### Documents departed from

1. `docs/architecture/l2tp/subscriber-session-model.md`, section `Decisions`:
   - *Statement:* "Prefix handlers stay L2TP-scoped. The prefix request and result types carry a tunnel-id and session-id tuple that is specific to L2TP. Generalization waits until PPPoE needs DHCPv6 prefix delegation."
   - *Before:* Prefix delegation was documented as L2TP-only because PPPoE did not use DHCPv6 prefix delegation yet.
   - *After:* Both L2TP and PPPoE share server-side IPv6CP and DHCPv6-PD through the same `poolPlugin` and `ppp.IPResponseArgs` callbacks keyed by canonical `SubscriberID`, so the page states that prefix allocation and release are transport-neutral (using `SubscriberID` as key, with `TunnelID`/`SessionID` as display/log labels) and documents the new `SessionPrefixAssigned`/`SessionPrefixReleased` subscriber events.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Scope of research findings folded into this spec | (a) Include DHCPv6-PD wire fixes (`Advertise`/`Rebind`), RFC 5072 oscillation break + 1280 MTU tag, and delegated prefix publication into `subscriber.DefaultRegistry` & `subscriberRouteObserver`, while leaving RADIUS attributes 100/123 for `spec-radius-rfc3162-ipv6-attributes.md`; (b) Leave delegated prefix registry/redistribution separate | Decided (a) at Research Gate (2026-12-06) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add `AllocPrefix`/`ReleasePrefix` to `ppp.IPResponseArgs`, `EventSessionPrefixAssigned`/`EventSessionPrefixReleased` to `ppp.Event` / `l2tp/events` / `subscriber/events`, per-request lookup in `pppoe/drain.go::startPPPoEPoolDrain`, and initial failing wiring/unit tests.
   - Tests: `TestPoolHandleIPv6AcceptsWithDefaultAndNamedPools`, `TestPPPoEPoolDrainResolvesHandlerPerRequest`, `TestSessionPrefixAssignedPublishesRegistryAndRouteObserver`
   - Verify: entry points compile and wire through, failing until pool accept and service hooks are implemented.
2. **Phase: Static Pool IPv6 Accept** -- implement `poolPlugin.handleIPv6` under `p.v6mu.RLock()`, preserving IPv4-only decline when unconfigured, and update inaccurate YANG descriptions in `ze-l2tp-pool-conf.yang`.
   - Tests: `TestPoolHandleIPv6DeclinesWhenUnconfigured`, `TestPoolHandleIPv6AcceptsWithDefaultAndNamedPools`
   - Verify: tests fail -> implement -> tests pass; IPv4 pool unit suite stays green.
3. **Phase: PPP NCP, RFC 5072, and DHCPv6-PD Server** -- split `ipv6cpDeclined` from `disableIPv6CP` in `ncp.go`/`session_run.go`, add RFC 5072 §4.1 oscillation breaking in `absorbIPv6CPNak`, wire `allocPrefix`/`releasePrefix` and cancellation-aware prefix lifecycle callbacks into `afterLCPOpenIPv6Service` -> `startIPv6Service`, fix `noPrefixAvailReply` (`Advertise` + `IA_PD(NoPrefixAvail)`) and add `DHCPv6Rebind` handling in `ipv6_service.go`/`dhcpv6.go`, and record discrimination proofs for `RFC5072-4.1-8` and `RFC5072-2-2`.
   - Tests: `TestNCPDeclinedIPv6CPResetsOnLCPRestart`, `TestHandleSolicitNoPrefixAvailSendsAdvertiseWithIAPDStatus`, `TestHandleRebindRefreshesBoundAndRejectsUnbound`, `TestIPv6ServiceStopDoesNotDeadlockWhenEventsOutFull`, `TestRFC5072OscillationBreakDrawsFreshIID`, `TestRFC5072MinimumIPv6MTUFloor`
   - Verify: tests fail -> implement -> tests pass; `./le rfc record` for both RFC 5072 tags; update `standards/rfc/short/rfc5072.md`, `rfc4861.md`, `rfc9915.md`.
4. **Phase: Transport Prefix Publication & Route Observer** -- wire `EventSessionPrefixAssigned`/`EventSessionPrefixReleased` in `l2tp/reactor_kernel.go` (under tunnel notice-order ticket -> `subscriberBridge`), `pppoe/subsystem.go`, `subscriber/events/events.go` (`ClearReleasedFamily`), and `l2tp/route_observer.go` (`delegatedPrefix` add/remove/replay). Update `docs/architecture/l2tp/subscriber-session-model.md`, `docs/research/l2tpv2-ze-integration.md`, `docs/guide/l2tp.md`, `docs/guide/pppoe.md`, `ai/digests/subscriber.md`, `features/l2tpv2-bng.md`, and `features/pppoe-access.md`.
   - Tests: `TestSessionPrefixAssignedPublishesRegistryAndRouteObserver`
   - Verify: tests fail -> implement -> tests pass; `./le arch tier check` and `./le doc check all` clean.
5. **Phase: QEMU Functional Tests** -- extend `internal/test/fixture/tunnel_fixture_l2tp_ppp.go` for IPv6CP, DHCPv6-PD, and `0x0057` RA capture before `silent` drop; write and prove `test/l2tp/ppp-ipv6cp-negotiation.ci` and `test/l2tp/ppp-ipv6-cease-ra.ci` under load and with forced-RED discrimination.
   - Tests: `test/l2tp/ppp-ipv6cp-negotiation.ci`, `test/l2tp/ppp-ipv6-cease-ra.ci`
   - Verify: both pass in QEMU guest on Ze's kernel and fail when the feature behavior is reverted.
6. **Phase: PPPoE & L2TP Interop Proofs** -- fix the three latent bugs in `internal/le/interoplab/pppoe/check_ipv6cp.go` and `scenarios.go`, add `ipv6-pd` + `ipv6-session` to `ipv6cp-zero-identifier` and `ipv6cp-missing-option`, remove both names from `awaitingSpec` (`awaiting.go`) so the nightly runs them again, add IPv6 sysctl + `/run/ipv6cp-terminate` + teardown-control hold to `internal/le/interoplab/l2tp/` and `avprelay/`, add the three L2TP scenarios (`l2tp-lns-ipv4-only-pppd-rejects-ipv6cp`, `l2tp-lns-pppd-ipv6cp-terminate-after-up`, `l2tp-lns-pppd-ra-cease-drops-default-route`), update `docs/labs/l2tp-interop.md` and `docs/labs/pppoe-interop.md`, and run all five scenarios live with recorded forced-RED discrimination.
   - Tests: `ipv6cp-zero-identifier`, `ipv6cp-missing-option`, `l2tp-lns-ipv4-only-pppd-rejects-ipv6cp`, `l2tp-lns-pppd-ipv6cp-terminate-after-up`, `l2tp-lns-pppd-ra-cease-drops-default-route`
   - Verify: all five pass live and fail under forced-RED revert.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-9 has an implementation and test at file:line |
| Feature completeness | Every user story 1..5 has a working end-to-end path with no unwired link |
| Correctness | Unconfigured IPv6 pool declines cleanly; `NoPrefixAvail` is `Advertise` with `IA_PD(StatusCode)`; `Rebind` handles bound and unbound; `ipv6cpDeclined` resets in `resetNCP`/`renegotiateNCP` while `disableIPv6CP` stays immutable |
| Concurrency & ordering | `OnPrefixAssigned`/`OnPrefixReleased` never deadlock `IPv6Service.Stop()` when `EventsOut()` is full; L2TP prefix events take tunnel notice-order tickets under `tunnelsMu` |
| Data flow | `ppp` package adds zero imports of `l2tp`, `pppoe`, `subscriber`, or `plugins/pool`; `./le arch tier check` passes |
| Operator errors and doctor codes | Every refusal carries plain problem, why, and fix; no unattributed zero/silent fall-through |
| Rule: `ai/rules/rfc-compliance.md` | Every enforced MUST carries `// RFC NNNN Section X.Y: "<verbatim quote>"`; `RFC5072-2-2` and `RFC5072-4.1-8` carry discrimination records |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Pool IPv6 accept & PPPoE per-request pool drain | `./le test unit pkg path ./internal/component/l2tp/plugins/pool/` and `./le test unit pkg path ./internal/component/l2tp/pppoe/` |
| PPP IPv6CP decline reset, oscillation break, DHCPv6-PD fixes, prefix callbacks | `./le test unit pkg path ./internal/component/l2tp/ppp/` and `./le rfc check` |
| L2TP/PPPoE prefix publication & route observer | `./le test unit pkg path ./internal/component/l2tp/` and `./le test unit pkg path ./internal/component/l2tp/subscriber/...` |
| Architecture leaf boundary & docs | `./le arch tier check` and `./le doc check all` |
| Two QEMU functional `.ci` tests | `./le test functional l2tp` (including `ppp-ipv6cp-negotiation.ci` and `ppp-ipv6-cease-ra.ci`) |
| Two PPPoE + three L2TP interop scenarios | `./le test deployment docker-pppoe-accel` (both IPv6CP scenarios) and `./le test deployment docker-l2tp-ppp` (all three L2TP IPv6 scenarios), each with forced-RED evidence |

### Security Review Checklist

| Check | What to look for |
|-------|------------------|
| Untrusted DHCPv6-PD input | `parseDHCPv6`, `parseDUID`, and `parseIAPD` bound DUID lengths (`1..128` octets) and option overruns before `handleRebind` or `noPrefixAvailReply` inspect fields; `checkedBuildDHCPv6Reply` prevents buffer overrun |
| Untrusted IPv6CP peer options | `absorbIPv6CPNak` validates peer IID via `isValidIPv6CPInterfaceID` before adopting or breaking oscillation; malformed options are discarded without tearing down the session |
| Prefix exhaustion & resource leak | One session holds at most one delegated prefix (`sessionPrefixes` dedup + `handleSolicit` reuse); every teardown path (`Release`, IPv6CP TLD, LCP down, `SessionDown`) releases the bitmap slot idempotently |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup (via `ze-test-judge` if weakening/expectation change) |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood -> RESEARCH |
| Lint failure | Fix inline. If architectural -> DESIGN |
| Functional or interop test fails | Check the AC: wrong AC -> DESIGN, correct AC -> IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Moving prefix delegation into `ppp.IPResponseArgs` closures avoids importing `l2tp`/`subscriber` from the leaf `ppp` package and automatically unifies L2TP and PPPoE without duplicating transport plumbing.
- `spec-ppp-ipv6-link-local-never-assigned.md` is already satisfied on `main` by `IPv6Service.installLinkLocal` (`internal/component/l2tp/ppp/ipv6_service.go`), which installs the negotiated link-local pair before starting RA and DHCPv6-PD.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `field-carries-two-meanings.md` | 2026-11-06 | `disableIPv6CP`, `runNCPPhase` (`internal/component/l2tp/ppp/ncp.go`) |
| `unwired-feature.md` | 2026-11-20 | `subscriber.Session.IPv6Prefix` (`internal/component/l2tp/subscriber/session.go`), printed as `ipv6-prefix` (transferred from `spec-radius-rfc3162-ipv6-attributes.md` when closed) |
| `test-against-broken-path.md` | 2026-11-20 | `productIPv6Config` (`vpppppoe/product_ipv6_check.go`) `ipv6-na` pool field and VPP PPPoE `AC-8` / `product-ipv6` acceptance (handed off from `spec-pppoe-vpp-dataplane.md`) |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Carry `AllocPrefix` and `ReleasePrefix` closures on `ppp.IPResponseArgs` | Move `PrefixHandler`/`PrefixReleaser` into `subscriber` and wire `StartSession` in both L2TP and PPPoE | Preserves `ppp` as a leaf package, reuses RFC 2865 §5.8's closure pattern, stays reload-safe, and serves both L2TP and PPPoE from one path |
| Publish delegated prefixes via `ppp.Event` (`EventSessionPrefixAssigned`/`Released`) through L2TP notice tickets and PPPoE subsystem | Mutate `subscriber.DefaultRegistry` directly inside `poolPlugin.handlePrefix` | Publishes only after DHCPv6 `Request` commits and installs the dataplane route, and preserves L2TP tunnel notice-order ticket serialization against `SessionDown` |
| Keep `ppp0` up at `avprelay` during the RA-cease default-route drop interop scenario | Tear down the entire L2TP session and check `ip -6 route show default` | Full teardown deletes `ppp0`, making the check vacuous; holding teardown control frames proves the client kernel drops the route solely from Ze's `RouterLifetime=0` RA |

## Known Limitations

- IPv6 subscriber DNS delivery (RADIUS attribute 169 `DNS-Server-IPv6-Address`, pool IPv6 DNS leaf, PPP RA RDNSS, and DHCPv6 option 23 `DNS_SERVERS` / `Information-Request`) is intentionally out of scope here and owned by `plan/post-release/features/spec-l2tp-ipv6-subscriber-dns.md`.
- RADIUS IPv6 attribute extraction (`Delegated-IPv6-Prefix` attr 123, `Framed-IPv6-Pool` attr 100, `Framed-IPv6-Prefix` attr 97, `Framed-Interface-Id` hint on re-auth, and zero-length secret over ESP) is owned by `plan/post-release/features/spec-radius-rfc3162-ipv6-attributes.md`.
- Full RFC 9915 DHCPv6 server-role enrolment remains post-release: `standards/rfc/short/rfc9915.md` stays enrolled for the `fttx-edge` client role while noting the experimental PPP DHCPv6-PD server; any remaining non-PD server options (IA_NA, Confirm, Decline, Reconfigure) are outside subscriber prefix delegation.

## RFC 9915 extraction walk owed

Owned here because the pool still refuses IPv6, so no subscriber reaches the
DHCPv6-PD server before this spec opens IPv6CP. Do it with phase 3.

| What | State on 2026-12-31 | Owed |
|------|---------------------|------|
| Reasons in `standards/rfc/extraction/rfc9915.json` that end "no ze code acts as the DHCPv6 server" | 61 sites, 3 of them naming the relay agent too. All 61 are false since 4b2a2a0a21 gave `internal/component/l2tp/ppp` the server role for `IA_PD`. List them with `grep 'acts as the DHCPv6 server' standards/rfc/extraction/rfc9915.json` | Judge each site against that server. Map one it must meet to a row of `standards/rfc/short/rfc9915.md`, with its tests and records. Give one it never meets (`IA_NA`, Confirm, Decline, Reconfigure, relayed messages) a reason that is true |
| The 11 relay-agent reasons | The conclusion holds, but each says "ze implements the client role only" | Correct that sentence |
| "Scope in Ze" of `standards/rfc/short/rfc9915.md` | Says these sites are not yet walked | Correct it when the walk is done |

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 5072 §2 (`RFC5072-2-2`) | Default L2TP/PPPoE MRU (>= 1280) permits IPv6CP; negotiated MRU or Framed-MTU < 1280 refuses/disables IPv6CP while keeping IPv4 | Operator `l2tp ncp enable-ipv6cp false` and explicit MRU caps | `TestRFC5072MinimumIPv6MTUFloor` (with discrimination record) | Existing `mru_policy_test.go` / `ncp_test.go` |
| RFC 5072 §4.1 (`RFC5072-4.1-8`, zero IID, missing option) | Default IPv6CP with `ipv6-pd` configured Naks zero/colliding IIDs with u-bit-cleared suggestions, Naks missing IID once then Acks, and draws a fresh IID if peer Nak echoes Ze's last sent Nak IID | Unconfigured deployment without `ipv6-pd` declines IPv6CP and stays IPv4-only | `TestRFC5072OscillationBreakDrawsFreshIID`, `ipv6cp-zero-identifier`, `ipv6cp-missing-option` | `TestPoolHandleIPv6DeclinesWhenUnconfigured`, `l2tp-lns-ipv4-only-pppd-rejects-ipv6cp` |
| RFC 4861 §4.2, §6.2.5 | Default IPv6 subscriber service installs link-local on `pppN`, advertises `RouterLifetime=1800`, and sends final `RouterLifetime=0` RA on teardown | Existing `raSchedule` timing constants preserved | `test/l2tp/ppp-ipv6-cease-ra.ci`, `l2tp-lns-pppd-ra-cease-drops-default-route` | Existing `ra_schedule_test.go`, `ra_send_test.go` |
| RFC 9915 §§18.3.5, 18.3.9 | Default PPP DHCPv6-PD server delegates prefix on Solicit/Request, sends `Advertise` with `IA_PD(NoPrefixAvail)` on exhaustion, and answers `Rebind` with refreshed lifetimes or `IA_PD(NoBinding)` | Existing `ipv6-pd` and `named-ipv6-pool` delegation lengths (`48..64`) | `TestHandleSolicitNoPrefixAvailSendsAdvertiseWithIAPDStatus`, `TestHandleRebindRefreshesBoundAndRejectsUnbound`, `test/l2tp/ppp-ipv6cp-negotiation.ci` | `TestPoolHandleIPv6AcceptsWithDefaultAndNamedPools` |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-9 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/l2tp/plugins/pool/`, `./le test unit pkg path ./internal/component/l2tp/ppp/`, `./le test unit pkg path ./internal/component/l2tp/`, `./le test unit pkg path ./internal/component/l2tp/pppoe/`, `./le test unit pkg path ./internal/component/l2tp/subscriber/...`, `./le test functional l2tp`, and the five interop scenarios (`docker-pppoe-accel`, `docker-l2tp-ppp`). No agent runs any `./le verify` command
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-l2tp-ipv6-subscriber.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
