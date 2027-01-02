# The IKEv2 engine

The native IKEv2 state machine. It sits above the wire codec and the crypto
layer and below the Child SA and dataplane layer. It owns the per-peer
goroutines, the IKE_SA_INIT and IKE_AUTH exchanges, config reconciliation, and
the SA lifecycle events. Every change to the peer roster advances the dataplane generation.
`reconcilePeers` advances it on peer start or stop. `setActivePeersFor` and `clearActivePeers` advance it when they publish or clear the peer map. A
kernel read that spans one of those answers unknown rather than drift.

<!-- source: internal/component/ike/engine/fsm.go -- runOnce, runInitiator, runResponder, handleInbound, handleSAInitResponse, handleAuthResponse -->
<!-- source: internal/component/ike/engine/sa.go -- SA, SAState, GenerateSPI, GenerateNonce -->
<!-- source: internal/component/ike/engine/table.go -- SATable -->
<!-- source: internal/component/ike/engine/reconcile.go -- PeerSession, reconcilePeers, startPeerSession -->
<!-- source: internal/component/ike/engine/register.go -- runEngine, dispatchInbound, newInboundRateLimiter -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| The IPsec engine (the `ike` plugin) runs inside the daemon only, for now, and a process of its own (`external { run "ze plugin ike"; }`) is refused. The main session recommended it and Thomas answered yes. The reason: an engine in a separate process installs live tunnels that show, clear, the health check and redistribution do not see. | Running the engine in a process of its own, or giving the `ike` registration a CLI handler that starts the engine, while those four depend on state that only the daemon holds | plan/post-release/engineering/spec-system-plugins-in-process-only.md | 2026-12-18 |
| The traffic of a configured tunnel goes through the tunnel or is dropped, and never leaves in the clear (the design rule of [core design](../core-design.md#design-decisions)). Asked about `ze request restart` beside a VPP that runs on, Thomas answered (voice-transcribed): "It's better to drop packet than to leak information, which could be used otherwise. If you must go through the tunnel, you must go through the tunnel. We don't want the IP address of the device on the other side to be identified whilst we are configure." So the IPsec rules stay in VPP until the next Ze takes them over. For VPP this replaces the decision of 2026-10-20 by which Ze takes its rules out at every exit | Taking the IPsec rules out of a VPP that forwards on without Ze, and a choice in Ze that sends the traffic of a tunnel in the clear where it could drop it | plan/records/ruling-ipsec-drops-rather-than-leaks.md | 2027-01-01 |

## Tunnel traffic goes through the tunnel or is dropped

This is a design rule for the whole of Ze. A packet that the configuration sends through a
tunnel shows two things when it leaves in the clear: its content, and which hosts sit behind
the tunnel. A dropped packet shows nothing, and its sender tries again. So where Ze can
choose, it drops. A new path, such as a new backend, a new way to end or a new failure, is
built so that the drop is what happens when nothing else was decided.

Ze does not follow the rule everywhere yet. Each row that says "no" is a defect. All rows
are read in the code unless they say otherwise.

| Moment | Linux kernel | VPP |
|--------|--------------|-----|
| The tunnel is up | Yes | Yes. Shown on a real VPP |
| The tunnel is down or not up yet, `unmatched discard` (the default) | Yes, by its hold, apart from the row of an unnamed tunnel | Yes, by the final entry |
| The same, for a packet that another policy-based tunnel brought | Yes, by the hold, which stands before the delivery entry of each tunnel ([the holds](ipsec-8-ikev2-child-xfrm.md#the-holds)) | VPP has no delivery entry |
| The same with `unmatched bypass` | Yes, by the hold | No: the packet matches no entry and leaves |
| An unnamed tunnel is down: it has no `traffic-selector` and no `virtual-ip-pool`, or one prefix on both sides | No: Ze does not know which networks are behind it. What another tunnel brings for it leaves, and under `unmatched bypass` also what Ze and its LAN send. The commit and `ze doctor` say so (`doctor-ipsec-tunnel-unnamed`) | No under `unmatched bypass` |
| A tunnel of a peer in transport mode is down, with `unmatched bypass` | No: such a peer has no hold, so the packet meets the final entry and leaves | No, for the same reason |
| The tunnel is down, and a `bypass` of the operator with an order behind it names the packet, such as one for all ICMP | No: the `bypass` passes it | No, for the same reason |
| Ze is killed or crashes | Yes, by the entries that stay | Yes, by the entries that stay. Shown on a real VPP |
| Ze restarts as planned (`ze request restart`), or the host reboots | Yes, by the entries that stay. The SAs go, and a tunnel entry without an SA drops. Shown for `ze request restart` on a real kernel | Yes, with systemd: the entries and the SAs stay, and VPP carries the traffic on. Shown for `ze request restart` with the DEB package. Without systemd VPP ends with Ze |
| The plugin restarts (`ze request plugin restart ike`), or fails | The same. The restart is shown on a real kernel | Yes, with systemd and without, because VPP runs on. The restart is shown on a real VPP |
| Ze stops, which `systemctl restart ze` and the upgrade of a package also do | No: `releaseSPD` takes the entries out, and the kernel forwards on | Yes: the entries stay until VPP ends, which is at the same stop |
| A second Ze starts IPsec in the same network namespace, and the first one runs as root, as `ze` or as the user of the second one | Yes: the second one changes no rule and starts no peer | Does not apply: a VPP belongs to one Ze |
| Ze cannot read the rules of the kernel at a start, such as without `CAP_NET_ADMIN` | Only when an earlier Ze left its rules. Ze puts nothing in, and cannot tell | Does not apply |
| A commit that adds the first `vpn ipsec` beside old rules, and that is refused after `ike` applied it | No: the old rules go too | No, as on the kernel |
| `vpn ipsec` is deleted, and the commit is refused after every plugin applied it | No: the rules are out until the earlier configuration is applied again | No, as on the kernel |
| `vpn ipsec` is deleted, and another plugin refuses the commit | Not checked | Only with a `bypass` in the way: the tunnels end at the apply, and a packet can meet it until they are back |
| `vpn ipsec backend` changes | No: the rules of the old backend go at once | No, as on the kernel |
| The machine starts, before the rules are in force | Not checked | No: the links of VPP are up before the rules are bound |

After a restart the old rules decide until the next engine has applied. From then on each
tunnel is in the row for its kind, until it is up again. So an unnamed tunnel, one in
transport mode and a route-based one have no hold then.

### What an end of the engine does with the rules

The engine reads what the daemon said before the connection closed: the kind of the drain
(`OnDrain`, with a budget of 1 second and nothing to drain), and the reason of the `bye`.
`rulesAtEnd` decides from it. The rules stay unless somebody said that they have to go, so an
end that nobody announced drops and does not leak.

| What the engine heard | When | Linux kernel | VPP |
|-----------------------|------|--------------|-----|
| The `bye` with the reason `removed` | A commit deleted `vpn ipsec` | All goes | All goes |
| The drain `restart` | `ze request restart`, a reboot | Rules stay | Rules stay |
| The drain `stop` | `ze request shutdown`, `SIGTERM` | All goes | Rules stay, and VPP ends |
| Nothing, before the engine was in service, and it found no old rules | A failed start, a refused first commit | All goes | All goes |
| The same, and it found old rules, or could not read them | The same after a kill | The old rules stay, and the new ones go | The same |
| Nothing | A restart or a failure of the plugin, a second signal that skips the drain, a stop whose 60 seconds are used up | Rules stay | Rules stay |

"In service" means that `OnAllPluginsReady` ran. The `bye` comes before any drain in this
decision.

| What the end does | How |
|-------------------|-----|
| The rules stay | `RulesLeaver.LeaveRules` runs before the first peer stops, because a peer takes its entries out as it stops. Then the sessions and the sockets end. On Linux the SAs go, and so do the entries of the XFRM interfaces (`leaveSPD`) |
| The old rules stay, and the new ones go | `RulesLeaver.LeaveOldRules` puts every old rule back, also those that the settlement removed: first what drops, last what lets packets pass. Then it takes out each entry that stands where no rule of Ze was before, and on Linux it gives the forwarding default back. The old SAs do not come back, so an old tunnel drops. When the dataplane answered late that it had no old rule, all goes. The running configuration has no plugin `ike` then, so the log names a correct commit in the place of its restart |
| All goes | `releaseSPD`. On VPP it first takes the SPD off its interface (`leavePolicyInterface`), because VPP drops each outbound packet that no entry of a bound SPD matches: an interface that is still bound when the final entry goes sends nothing. On Linux it first tries the old rules once more (`takeOldRulesOut`). What the kernel keeps gives a warning that names `sudo ze ipsec hold remove`. The rules of another Ze stay, with no warning |

After an announced restart the log says at Info that the rules stay. After an end with no
drain and no `bye` it is a warning, because maybe no engine follows. It says what the rules do
meanwhile, and names `ze request plugin restart ike` and, on Linux, the command that takes the
rules out. A restart of the plugin sends neither, so it logs that warning too.
<!-- source: internal/component/ike/engine/engine_end.go -- engineEnd, rulesAtEnd, leaveRules, leaveSPD, engineFollows, takeOldRulesOut -->
<!-- source: internal/component/ike/dataplane/leave_rules.go -- RulesLeaver -->
<!-- source: internal/component/ike/engine/register.go -- runEngine, OnDrain and OnBye -->
<!-- source: cmd/ze/hub/drain.go -- DrainKindStop, DrainKindRestart -->
<!-- source: internal/component/plugin/server/startup_removal.go -- SendBye with the reason `removed` -->
<!-- test: internal/component/ike/engine/engine_end_test.go TestHowTheEngineEnds -->
<!-- source: internal/component/ike/engine/apply.go -- shutdown, releaseSPD, leavePolicyInterface -->
<!-- test: internal/component/ike/engine/engine_end_test.go TestReleaseTakesTheSPDOffItsInterfaceFirst -->
<!-- source: internal/component/ike/engine/unmatched.go -- installUnmatchedEntries -->
<!-- source: internal/component/ike/engine/child.go -- appendChildDeliveryPolicy -->
<!-- source: internal/component/ike/engine/tunnel_hold.go -- tunnelHolds -->
<!-- source: internal/component/vpp/runningvpp.go -- endVPPLeftByManager -->

## The engine runs inside the daemon only

The `ike` registration declares `RunsInProcessOnly` and holds no CLI handler
([registration fields](../plugin/plugin-system.md#registration-fields)):

| The operator writes | What Ze does |
|---------------------|--------------|
| `bus { endpoint ike { internal ike; process separate; } }` | `ze config validate` and a commit refuse it, with the endpoint to write |
| `external { run "ze plugin ike"; }` | `ze doctor` reports `doctor-plugin-external-unsupported`. The process exits 1, and the daemon log carries the problem, the reason and the `internal` endpoint to write |

The daemon reaches the engine through memory that both must share:

- `show vpn ipsec`, `clear vpn ipsec sa`, the web page and the `ipsec` health
  check read the engine's SA table and peer map (`ActiveTable`, `ActivePeers`).
- The SA events, the redistributed tunnel routes and the interface plugin's
  address events cross the event bus, which is set in the daemon only
  (`ConfigureEventBus`).
- The tunnel-source guard fills the daemon's firewall table registry, so
  `show firewall` lists its table and a clean stop removes it.
- The firewall commit observer holds the ESP form fast path off for every commit
  the daemon makes, because the dataplane it asks is loaded in the same process.

Two things the engine does follow from its place as a plugin rather than from a
second process. Its dataplane and its transport hold no route to the report bus,
so each hands its failures to a sink the engine registers, which sends them
through the plugin's own `report-issue` request. Its runtime doctor checks are
declared at Stage 1 and answered by the running engine, because the process an
operator's own `ze doctor` runs in holds none of the state they read.

<!-- source: internal/component/ike/engine/register.go -- init, ActiveTable, runEngine -->
<!-- source: internal/component/ike/cmd/show_ipsec.go -- show vpn ipsec, read from ActiveTable -->
<!-- source: internal/component/ike/cmd/ipsec.go -- clear vpn ipsec sa -->
<!-- source: internal/component/ike/engine/health.go -- checkIPsecHealth -->
<!-- source: internal/component/ike/engine/source_guard.go -- kernelGuard.publish -->
<!-- source: internal/component/ike/engine/register_firewall_observer.go -- holdESPFormFastPathForCommit -->
<!-- source: internal/component/ike/dataplane/espform_state.go -- RegisterESPFormReaderStopped, RegisterXFRMRollbackFailed -->
<!-- source: internal/component/ike/dataplane/espform_firewall_linux.go -- espFormFirewallBlocks, the kernel ruleset read -->
<!-- source: internal/component/ike/transport/keepalive.go -- RegisterNATKeepaliveSink -->
<!-- source: internal/component/ike/engine/doctor_runtime.go -- engineDoctorChecks, answerDoctorCheck -->
<!-- source: internal/component/ike/engine/doctor_esp_form_fast_path.go -- espFormFastPathCheckDecl -->
<!-- source: internal/component/ike/engine/doctor_application_override.go -- applicationOverrideCheckDecl -->
<!-- source: internal/component/ike/engine/register_esp_form_offload_linux.go -- init, the ipsec-esp-form-offload check -->
<!-- source: internal/component/plugin/inprocess.go -- ConfigureEventBus -->
<!-- source: internal/component/plugin/cli/main.go -- Run, inProcessOnlyError -->
<!-- source: internal/component/config/bus_validate.go -- ValidateBusConfig -->
<!-- source: internal/component/plugin/doctor/check_external.go -- checkExternalInProcess -->
<!-- source: test/ipsec/ipsec-engine-own-process-refused.ci -- both refusals, as an operator reads them -->
<!-- test: internal/component/ike/engine/cli_entrypoint_test.go TestIKERunsInProcessOnly -->

## Decisions

**An RFC 4739 second round is a second IKE_AUTH exchange, read through two
accessors.** Every AUTH builder and verifier reads the credential of the current
round through `sa.localAuth()` and `sa.remoteAuth()` (`multiple_auth.go`), so
round 2 runs the same code as round 1 over its own key, CA and identity, and
`sa.PeerCfg` is never rewritten. Ze runs at most one extra round each way, so
the phase is at most two exchanges. The initiator puts its round k in request k
and an empty `SK {}` when it has none; the responder answers with its round k
and, in the final response only, the Child SA. The first request carries
MULTIPLE_AUTH_SUPPORTED, SA, TSi and TSr; ANOTHER_AUTH_FOLLOWS rides only on a
message with AUTH. `settleAnotherAuth` refuses an unconfigured, a missing and a
third round, so the IKE SA establishes once, on the final response, after every
configured round verified. A second-exchange message that fails its integrity
check is dropped and counted under `handshake-unauthenticated` (`openProtected`),
and the SA kept. An authenticated one whose Padding or Pad Length is wrong also
keeps the SA; one whose inner chain does not parse ends it. Hash-and-URL stays
with round 1: the round-2 chain always goes out inline.

<!-- source: internal/component/ike/engine/multiple_auth.go -- localAuth, remoteAuth, settleAnotherAuth, verifySecondExchangeRound, continueInitiatorAuth -->
<!-- source: internal/component/ike/engine/fsm.go -- handleAuthResponse -->
<!-- source: internal/component/ike/engine/cert_payload.go -- buildCertPayloads -->

**An unnamed internal state is a programming error, not an unknown peer code.**
The SA constructors and lifecycle handlers assign named `SAState` values;
`classifyInbound` returns one of four local outcomes; the rekey constructors
choose Child or IKE; and `handleSAInitResponse` selects a retry cause by comparing
notification types rather than converting their numbers. Their complete
switches assert `BUG` for an unnamed value. `StateIdle` remains the valid zero
state, and an unset retry cause still starts no retry.

This is a contract of those producers, not structural encapsulation:
`SA.State` remains exported. Wire parsing, authentication and unsupported-input
refusals are unchanged. In particular, an admitted inbound classification still
passes through decryption and authentication before it acts on the message.

<!-- source: internal/component/ike/engine/sa.go -- SAState.String -->
<!-- source: internal/component/ike/engine/msgid.go -- classifyInbound, pendingRekey -->
<!-- source: internal/component/ike/engine/inbound.go -- handleOwnedInbound, handleCreateChildSAOwned -->
<!-- source: internal/component/ike/engine/sa_init_retry.go -- retryCause.String, retrySAInit -->

**A panic ends the one datagram or the one IKE SA it reached, never the
engine.** Each socket's dispatch goroutine (`dispatchInbound`,
`dispatchNATTInbound`) hands every datagram that passed the header checks to
`deliverDatagram`, the `ike/inbound` task of the shared panic guard: a panic
there drops that datagram and the goroutine reads the next one. A responder
handshake it interrupted holds its peer's half-open slot only until
`responderHandshakeTimeout`, as an abandoned handshake does. An established
SA's owner loop handles each message through `handleOwnedInboundGuarded`, the
`ike/established` task: the SA's state is unknown after a panic, so the outcome
is `reestablish`, the exit that sends the Delete through `sayGoodbye` (RFC 7296
Section 2.4) and sets the SA up again. Both are logged, counted in
`ze_task_panics_total` and crash-recorded (`docs/guide/monitoring.md`,
"Contained Panics").

<!-- source: internal/component/ike/engine/panic_guard.go -- deliverDatagram, handleOwnedInboundGuarded -->
<!-- source: internal/component/ike/engine/established.go -- maintainSA, waitForRequestWindow -->

The same distinction applies to the engine's typed configuration and selectors.
Plugin JSON becomes a config tree before the parsers choose authentication
modes, SPD actions and directions. Port selectors come from those parsers or
from wire-range conversion and narrowing, not from a received `PortForm` number;
intersection, NAT address substitution and rekey copy those forms unchanged.
Their complete local dispatch/rendering switches assert `BUG` for unnamed
values. An unset port selector still renders and encodes as ANY and is rejected
by config validation, an unset SPD direction still renders as `unspecified`,
and `AuthUnknown` still returns the unsupported-mode error.

<!-- source: internal/component/ike/engine/config.go -- parseIPsecFromJSON -->
<!-- source: internal/component/ike/engine/auth.go -- computeLocalAuth -->
<!-- source: internal/component/ike/engine/spd_policy.go -- spdActionName -->
<!-- source: internal/component/ike/engine/ts_narrow.go -- wireToSelectors, intersectPort -->
<!-- source: internal/component/ike/ipsec/traffic_selector.go -- PortSelector.Wire, PortSelector.String, checkPortProgrammable -->
<!-- source: internal/component/ike/ipsec/spd_policy.go -- SPDDirection.String, parseSPDPolicy -->

**The engine registers as a named plugin, it is not wired directly.** It
registers as `ike` over the SDK protocol. It owns the `vpn` config root and
reads `pki` and `policy` (`ConfigReads`) for the certificates, keys, and
`policy address-group` definitions a peer or SPD policy cites, so it receives
all three through the standard plugin pipeline instead of a bespoke hook.
Config-path auto-loading runs it as an internal plugin goroutine in the daemon,
with a `DirectBridge` after the SDK handshake, when the config holds `vpn`. A
config with `pki` or `policy` and no `vpn` does not start it: there is no IPsec to protect,
and an engine started anyway would build an SPD (the catch-all entry) on a box
that configured no IPsec.

The `ike` plugin integrates with Ze's unified dataplane selection through
registration, so `config` never names IPsec directly. It declares
`OptionalDependencies: ["vpp"]` and `ConfigNeeds` for
`["vpn", "ipsec", "backend"] == "vpp"` requiring provider `"vpp"`. That makes
`!ze_vpp` builds fail closed and starts `vpp` ahead of `ike` in `ze_vpp` builds.
It also declares `DataPlaneSelector` with `LeafPath: "/vpn/ipsec/backend"`,
`Roots: ["vpn"]`, and `RegisteredBackends: dataplane.RegisteredBackends`.
Cross-plane mismatches with `interface backend` are refused at
`ze config validate`, commit, and reload. At daemon start, because `ike` does
not set `HoldsBoot`, `excludeDataPlaneMismatches` leaves `vpn` off in memory and
reports `doctor-dataplane-mismatch`. Unknown or retired names (such as `"xfrm"`)
and test-only names (such as `"noop"`) stay hard refusals at validate, commit,
reload, and start. The command handlers read the same `ActiveTable`, peer map
and dataplane backend that this engine updates. The XFRM interface id comes from
peer config.

<!-- source: internal/component/plugin/server/startup_autoload.go -- getConfigPathPlugins -->
<!-- source: internal/component/plugin/registry/registry.go -- PluginsForConfigPaths -->
<!-- source: internal/component/ike/engine/register.go -- init, DataPlaneSelector, ConfigNeeds, OptionalDependencies -->
<!-- source: internal/component/plugin/process/process.go -- startInternal -->

**Dataplane selection parses config first, loads the backend second, switches
live on reload, and guards Linux-only probes.** `ikeDataplaneNameFor(cfg)`
resolves the backend in strict precedence order: `ze.test.ike.dataplane` first,
then `cfg.Backend` (`vpn ipsec backend`), then `"kernel"`
(`defaultIKEDataplane`). `runEngine` never loads a dataplane during Stage 1,
preserving Stage 1 abort inertness. `OnConfigure` parses `sections` into `cfg`
first, computes `wantName := ikeDataplaneNameFor(cfg)`, and then calls
`ensureInitialized(wantName)` to load it and record `state.loadedBackend`.

On a config reload (`verifyIPsecCommit` and `OnConfigApply` via
`ikeConfigStaging`), `reloadTargetBackend(cfg, loaded)` resolves `wantName`.
`ze.test.ike.dataplane` still wins when set. Deleting `vpn ipsec` completely
(`isEmptyIPsecConfig`) keeps `loaded`. That stops peers, removes SPD entries, and
unbinds the policy interface on the active backend instead of a switch to
`"kernel"`. All other candidates fall through to `ikeDataplaneNameFor(cfg)`.

`applyReloadWithBackendSwitch` handles any change where `wantName` differs from
`state.loadedBackend`. It calls `teardownForBackendSwitchLocked` to clear
`reCtx` and `startupCfg`, stop all peers, close listeners, release the outgoing
SPD, and reset per-backend SPD state. It then closes the old backend via
`dataplane.CloseBackend()`, loads `wantName`, and applies `cfg`. If loading
`wantName` or applying `cfg` fails, it stops any partial state on `wantName` and
calls `restoreBackendLocked(prevBackend, prevCfg)`. That helper reloads the
previous backend and re-applies the previous config so live tunnels stay intact.

Linux-only checks follow the resolved backend. `checkIPsecNoPMTUDisc`
(`doctor_pmtu_disc.go`) skips whenever `ikeDataplaneNameFor(cfg) != "kernel"`.
`kernelcap.IPsecInUse` (`internal/component/kernelcap/predicate.go`) returns
`false` for any non-`"kernel"` backend, so VPP deployments are never probed for
Linux XFRM symbols.

<!-- source: internal/component/ike/engine/testport.go -- ikeDataplaneNameFor, reloadTargetBackend, defaultIKEDataplane -->
<!-- source: internal/component/ike/engine/register.go -- runEngine, ensureInitialized, OnConfigure, OnConfigApply, OnConfigRollback -->
<!-- source: internal/component/ike/engine/apply.go -- applyReloadWithBackendSwitch, teardownForBackendSwitchLocked, restoreBackendLocked -->
<!-- source: internal/component/ike/engine/doctor_pmtu_disc.go -- checkIPsecNoPMTUDisc -->
<!-- source: internal/component/kernelcap/predicate.go -- IPsecInUse -->

**An incoming packet reaches the IKE SA its full SPI pair names, and no other.**
RFC 7296 Section 2.6 makes the two header SPIs the connection identifier, so
both receive loops map a packet through `SATable.lookupDatagram`. One half of
the pair decides only where a zero SPI says the other is not yet known: an
IKE_SA_INIT response reaches the half-open SA still indexed under a zero
responder SPI. A non-zero pair that names no SA reaches none, even when its
initiator SPI matches an established SA; it takes the out-of-SA path.

**An IKE_SA_INIT request reaches the SA it opened, and no other.** Such a request
carries a zero responder SPI, and RFC 7296 Section 2.1 says that the initiator's
SPI is then "not sufficient", because two peers can choose the same one. Ze keeps
the request that opened each SA and compares the whole packet
(`lookupSAInitRequest`):

| The request | What Ze does |
|-------------|--------------|
| The same octets as the request of a half-open SA | It sends the same response again |
| The same octets as the request of an SA that is past IKE_SA_INIT | It drops the request |
| Other octets, with the initiator SPI of an SA Ze started itself | It drops the request |
| Other octets, also with an initiator SPI that a peer's SA uses | It takes the request as a new one (`tryResponderSAInit`) |

An IKE_SA_INIT that carries both SPIs of a half-open SA reaches that SA by its
SPIs. `resendResponderSAInit` compares it in the same way, and one that differs
draws nothing. A header of 28 octets can therefore not draw the whole response to
an address its sender chose.

Two limits stay. Ze finds the peer of a new IKE_SA_INIT by its source address, and
a peer has one half-open handshake at a time. A second initiator behind the same
NAT is thus the same peer to Ze. While the first handshake is open, its request opens
no SA. At the COOKIE threshold, which the first handshake already reaches when
`cookie-threshold` is 0 or 1, a request without a valid cookie draws a COOKIE challenge.
Any other request is dropped. Its next repeat is accepted once the first handshake is
done. When it authenticates with a Child SA, its SA replaces the first one, as any
second SA of one peer does.

<!-- source: internal/component/ike/engine/table.go -- lookupDatagram, lookupSAInitRequest, lookupInbound -->
<!-- source: internal/component/ike/engine/responder.go -- resendResponderSAInit -->
<!-- source: internal/component/ike/engine/register.go -- tryResponderSAInit, matchResponderPeer -->
<!-- test: internal/component/ike/engine/rfc7296_handshake_reply_test.go -- TestRFC7296RepeatedSAInitDrawsTheSameResponse, TestRFC7296AnotherSAInitWithTheSameSPIDrawsNothing, TestRFC7296SecondInitiatorWithTheSameSPIIsServed -->

**A request that names no IKE SA, from a peer that holds one, is reported to
that peer over its SA.** On the out-of-SA path a request that is not an
IKE_SA_INIT can draw the unprotected INVALID_IKE_SPI that RFC 7296 Section
2.21.4 permits. That answer leaves from the address and port the request reached,
as every other response does (RFC 7296 Section 2.11). Section 2.21.4 adds
that a node receiving a suspicious message
from an address "with which it has an IKE SA SHOULD send an IKE Notify payload in
an IKE INFORMATIONAL exchange over that SA". The dispatch goroutine therefore
also hands the datagram to the session whose configured remote, or whose SA's
current endpoint, is its source address, when that session owns an established SA.
The current endpoint is the one the owner loop publishes at the top of each pass
(`publishSAEndpoint`), so a peer that moved by NAT rebinding or MOBIKE is still
found. The loop withdraws it when it returns, so no session is found by the
endpoint of an SA that nothing answers for any more. The owner loop compares the source with the
SA's own endpoint: the address always, and the port once the SA has floated to
port 4500. When they match, it sends INVALID_IKE_SPI, with no data, as a new
protected INFORMATIONAL request over the SA. A message marked as a response
draws nothing, because the section forbids answering one.

Every trigger is unauthenticated, so the bound is what keeps this safe. The
notification goes to the SA's endpoint and never to the datagram's source, so a
spoofed source cannot aim it at a third party. Each SA sends at most one per
second, with a burst of three, and only while its request window is free, so it
never displaces a liveness probe, a Delete or a rekey. The queue to the owner
loop holds four, and a full queue drops the datagram.

<!-- source: internal/component/ike/engine/notify_suspicious.go -- noteSuspicious, establishedSessionFrom, publishSAEndpoint, informSuspicious, fromSAEndpoint -->

**The engine publishes its live tunnels through a registered inventory, so a
feature outside this component reads them without importing it.** `init()`
registers `inventorySnapshot` with `internal/core/ipsecinventory`, a
standard-library-only leaf. The snapshot is built from the same `peerInfoMap`
that `show vpn ipsec` reads, under the same locks, so a reader sees what the
operator sees: one value-type `Tunnel` per active peer session, sorted by name,
carrying the configured and the installed endpoints, the interface id, the
inbound and outbound ESP encapsulation, the mode and the NEGOTIATED ESP transform, as its name and as the
RFC 7296 transform ids. A peer whose Child SA is down still appears with `Up`
false, so a reader tells "down" from "absent". An up tunnel whose accepted
proposal no longer resolves through the crypto registry (a Ze defect, since the
child was keyed from it) carries `TransformErr` and no transform at all, so a
reader reports the transforms as unknown rather than as ENCR 0 and AUTH_NONE.
`PeerInfo.ESPTransformErr` is the same fact on the engine side, and the
metrics and dataplane-drift readers of `peerInfoMap` read no transform field. A build that does not link this
package makes `ipsecinventory.Tunnels` answer `ErrNotRegistered`, which is a
named outcome distinct from a registered engine holding no tunnel. The leaf was
added for the path MTU diagnostic (spec-path-mtu-diagnostic), its first reader.

<!-- source: internal/component/ike/engine/inventory.go -- inventorySnapshot, tunnelOf -->
<!-- source: internal/core/ipsecinventory/registry.go -- Register, Tunnels, Tunnel -->

**Startup opens the sockets before it starts peers.** `OnConfigure` applies the
configuration and starts the IKE and NAT-T receive loops, then stages the peer
configuration for `OnAllPluginsReady`. On successful startup, that callback runs
after the startup phases finish and their subscriptions are registered.
A failed phase also triggers the callback, so it does not prove that every
configured plugin became ready. It starts peer goroutines without waiting for
an exchange.

`ike engine configured` therefore proves config delivery, and `ike peers started`
proves the startup reconciliation ran. Neither line proves an SA established.
An initiator inserts its SA before sending IKE_SA_INIT. A responder inserts one
only when `tryResponderSAInit` admits a received request from a configured peer.
The establishment lines come from `runInitiator` and `runResponder` after the
handshake reaches `StateEstablished`.

Shutdown runs the reverse. After Stage 2 initialization runs, `runEngine`
executes a deferred teardown. It stops every peer session and calls
`clearActivePeers(table)` to clear `activePeersMap` with an ownership check. It
also calls `activeTablePtr.CompareAndSwap(table, nil)`. Both removals advance the dataplane generation and leave Stage 1 aborts untouched.

<!-- source: internal/component/ike/engine/register.go -- runEngine, setActivePeersFor, clearActivePeers, tryResponderSAInit -->
<!-- source: internal/component/ike/engine/fsm.go -- runInitiator, runResponder -->
<!-- source: internal/component/plugin/server/startup.go -- runPluginStartup, signalStartupComplete -->

**Config uses the canonical plugin-map inverse.** The SDK delivers JSON, and
`ParseIPsecConfig` expects a `config.Tree`. `parseIPsecFromJSON` calls
`config.TreeFromPluginMap`, preserving delivered list order and repeated values.
The wire shape does not distinguish a container of maps from a keyed list, so
the inverse exposes both views rather than guessing from the IPsec schema.
PKI sections go through `pki.ParseJSON`, which uses the same inverse.

<!-- source: internal/component/ike/engine/config.go -- parseIPsecFromJSON, loadPKIFromJSON -->
<!-- source: internal/component/config/plugin_map.go -- TreeFromPluginMap -->

**Per-peer goroutine lifecycle, taken from the PPPoE client.** `PeerSession` has
Start and Stop, a `run` loop with reconnect backoff, and `reconcilePeers` diffs
the config and starts or stops sessions. The peer config is stored on the
`PeerSession`, not only on the SA, so the reconciler reading config cannot race
the goroutine setting SA state.

<!-- source: internal/component/ike/engine/fsm.go -- reconnectDelay -->
<!-- source: internal/component/ike/engine/reconcile.go -- peerConfigChanged -->
<!-- source: internal/component/ike/engine/reconcile.go -- adoptESPGroup -->

**A reload restarts a peer whose configuration differs in ANY member, and
leaves every other peer alone.** `peerConfigChanged` compares three whole values
rather than a list of member names: the peer (`ipsec.SiteToSitePeer.Equal`) and
the two RESOLVED crypto groups (`ipsec.IKEGroup.Equal`, `ipsec.ESPGroup.Equal`).

The groups are there because a peer holds their NAMES and none of the crypto.
`startPeerSession` copies the resolved groups onto the `PeerSession`, and only the
childless esp-group case below refreshes one in place, so an operator rotating a cipher edits no peer block at all: the
peer half compares equal, and the tunnel would keep negotiating the algorithm
that was replaced. `reconcilePeers` resolves both groups against the new config
before it asks, and a group that is gone resolves to the zero value, which stops
the peer. That is the same answer a fresh daemon gives: the start loop refuses a
peer whose groups do not resolve.

One edit keeps the IKE SA. When only the esp-group differs and it resolves,
`reconcilePeers` hands it to the owner loop (`retargetESPGroup`, over the
`espReloads` channel), and `adoptESPGroup` decides there: a session with no
installed Child SA, no CREATE_CHILD_SA creation of ours in flight and no
parallel responder handshake pending takes the group as its own and stays up,
so the next Child SA is negotiated from it. Any of the three refuses, and so
does a session with no attached SA or a loop that does not take the request
within `espReloadWait`; the peer then restarts as above. An attached responder
SA may still be entering its owner loop, so reload waits for that handoff under
the same deadline instead of restarting it before the owner can decide.
The decision is on the owner loop because only it
knows whether a creation from the old group is in flight. The other half of
that decision is RFC 4301 Section 4.4.2: an installed Child SA runs ESP under
the old policy, so it restarts; a childless IKE SA carries none
(owner decision, 2026-10-10).

Two more properties follow, and both are load-bearing.

A member added to `SiteToSitePeer` forces a restart from the day it is added, so
an operator's edit cannot be ignored because nobody remembered to list it. A
member that MUST NOT force a restart is subtracted by name, with the reason
recorded on `Equal`. Omission is not how the two are told apart.

A reload that edits nothing restarts nothing. That needs every member to be
stable across two parses of one file, which `TestSiteToSitePeerEqualAcrossTwoParses`
holds: a peer whose selectors and allow list arrive behind fresh pointers on
each parse still compares equal. Without it, a total comparison would bounce
every tunnel on every commit.

**A reload that cannot be applied is REFUSED, not half-applied. Startup applies
the same configuration and says what cannot bind.** `interface` supplies the
local address of every peer with `local-address auto` (and `respond` peers
without `local-address`), so a failed interface read leaves
those peers unbindable. `unbindablePeers` names that condition, and it is the
ONLY thing the two deliveries answer differently: `applyPhase` is what carries
the difference into `ikeEngineState.applyConfig`.

The refusal runs FIRST, above every mutation the apply makes. A refused reload
rolls the transaction back, so anything applied ahead of the refusal survives a
commit the operator was told had failed. The cookie threshold and the operator's
SPD entries were applied above the check until 2026-09-20 and did exactly that.

A RELOAD returns the error, `OnConfigApply` propagates it, the transaction rolls
back and the running tunnels are untouched. Without it the peers would carry an
empty `LocalAddress`, differ from the sessions that resolved one at startup, and
every one of them would be stopped and restarted into a state that cannot bind.

STARTUP logs the condition and applies the configuration anyway. There is no
running tunnel to protect and no previous configuration to keep, so a refusal
would start no peer, no IKE socket and no NAT-T socket at all, including for the
peers that carry their own `local-address` and cannot be affected by the
interface. An interface that comes up after the daemon does is ordinary at boot.
`test/ipsec/ipsec-startup-serves-bindable-peers.ci` holds that asymmetry.

The restart is also the only way an edit reaches the wire. `startPeerSession` is
the only writer of `ps.peerCfg`, `initiator.go` and `responder.go` copy that
value into `sa.PeerCfg`, and `proposeChildTSPayloads` reads it to build the TSi
and TSr of the next CREATE_CHILD_SA. A session left running keeps proposing the
selectors it was born with. RFC 7296 Section 2.9.2 asks for the restart in the
narrowing case: a rekey that would need a narrower scope means the policy
changed, and the SA "should have been already deleted after the policy change
took effect".

**A reload that moves the listen address rebinds both sockets, and it stops the
peers before it closes them.** `ikeListeners` records the configured listen host.
IKE binds that host; NAT-T binds a wildcard on a migration-capable backend, except
under the test-port override. Every SA selects its own local source for writes.
Replies instead use the request's received destination: this includes the initial
IKE_SA_INIT success, its cached retransmission, COOKIE and INVALID_KE responses.
The wildcard socket must not let route selection substitute another local address.
When the configured host changes, `rebindListeners` stops
every session on the moving pair, closes both sockets, opens a new pair, and lets
the reconcile start every peer against it. An interface-mode session whose SA
negotiated MOBIKE is kept and re-pointed to the new pair instead.

The order is the whole of it. A session that survives a rebind still holding the
old pair holds a closed file descriptor, and every message it sends is refused. The
one session a rebind keeps is re-pointed to the new pair instead: an interface-mode
session whose SA negotiated MOBIKE ("Following a dynamic WAN address" below). The case that
needs the sequence is the one `peerConfigChanged` cannot see: the operator edits
`vpn ipsec interface`, every peer carries its own `local-address`, and the peer
half of the configuration compares equal while the socket under it moves.
`TestReloadRestartsAnUneditedPeerWhoseSocketMoved` holds it.

Both sockets were created only while their pointer was nil until 2026-09-20, and
nothing rebuilt them. A reload that moved the address half-applied: the peers
restarted, because `peerConfigChanged` saw `LocalAddress` change, and the socket
under them stayed bound to the address the daemon started with.

Every remote-access pool is rebuilt on the same rule, each compared as a whole
`ipsec.VirtualIPPool` rather than by its range alone, because the DNS servers
are sent to a client too; an unedited pool keeps its descriptor and cursor.
`virtualIPState.reload` publishes the new generation through an atomic pointer
that peer sessions load. The lease registry beside it is created once with the
engine's `SATable` and never replaced, so an edit cannot forget a live lease or
hand its address out again. A peer reaches its pool through its
`virtual-ip-pool` leaf: `assignVirtualIP` resolves the name with
`virtualIPState.pool` when IKE_AUTH arrives, and a name the generation does not
hold refuses the Child SA with INTERNAL_ADDRESS_FAILURE rather than installing
the peer's self-chosen inner address.

**The inner-selector registry rides on the `SATable` beside the lease
registry.** `innerSelectorRegistry` records the outbound selector pairs of every
tunnel-mode Child SA the dataplane holds, keyed by the Child SA and tagged with
its peer, so no two peers hold tunnels one packet could be sent into (RFC 3948
Section 5.1). `newPeerSession` hands it to the session, the session sets it on
every SA it creates (`runInitiator`, the responder's `newResponderSA` site), an
IKE-SA rekey copies it, and every Child SA built on the SA carries it with its
peer's configured remote selectors (`innerSelectorGuard`), which a rekeyed
Child SA inherits. `narrowChildSelectorsIn` reads it to drop conflicting pairs,
`installChildSA` checks and records under one mutex before any dataplane call
and releases on a failed install, and `removeChildSAKeeping`, the funnel every
removal path reaches, releases before its nil-dataplane return. Same-peer pairs
never conflict, and two pairs whose remote halves the operator configured are
kept only when the two peers' policy priorities differ, the order RFC 4301
Section 4.4.1 gives the operator (`operatorOrdered`); at one priority nothing
orders them and the second is refused. Transport mode is not recorded: `policyOwners.claim` refuses its overlap
(RFC 3948 Section 5.2).
<!-- source: internal/component/ike/engine/inner_selectors.go -- innerSelectorRegistry, innerSelectorGuard, dropForeignInnerOverlaps -->
<!-- source: internal/component/ike/engine/child.go -- installChildSA, removeChildSAKeeping -->

**A reload reaches the engine through `OnConfigApply`, and an apply with nothing
staged is refused.** The plugin protocol splits a reload into a verify phase and
an apply phase, and the apply request carries diff sections rather than the
configuration, so `ikeConfigStaging` carries what verify parsed across to apply.
An apply that finds nothing staged returns `errIKEApplyWithoutVerify`: both
phases pick their participants with one predicate (`filterDiffs`), so that state
is a protocol violation, and answering OK would report the commit landed while
the engine kept the configuration it was already running.

The engine registered no `OnConfigApply` at all until
spec-fixit-ipsec-peer-reload-ignored. The SDK then answered a config-apply with
OK when no handler was registered, so every reload verified the operator's edit,
reported success, and applied nothing: `reconcilePeers` was reachable from
startup and from operator `clear` alone. The SDK no longer allows that: a plugin
that wants config and registered neither `OnConfigApply` nor
`DeclareAppliesNothing` has every reload refused at config-verify, its default
config-apply answers an error, and `OnConfigApply(nil)` panics.

<!-- source: internal/component/ike/ipsec/types.go -- SiteToSitePeer.Equal, IKEGroup.Equal, ESPGroup.Equal, IPsecConfig.Changed -->
<!-- source: internal/component/ike/engine/apply.go -- ikeEngineState, applyConfig, rebindListeners, stopAllPeers -->
<!-- source: internal/component/ike/engine/virtual_ip.go -- virtualIPState, reload, pool -->
<!-- source: internal/component/ike/engine/cp.go -- assignVirtualIP -->
<!-- source: internal/component/ike/engine/register.go -- applyPhase, ikeConfigStaging, unbindablePeers, peersNeedInterfaceAddress -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnConfigApply, DeclareAppliesNothing, configVerifyCallback, refuseConfigApply -->
<!-- source: internal/component/ike/engine/rekey.go -- proposeChildTSPayloads -->

**PSK AUTH comparison is constant time.** A byte-at-a-time comparison leaks
timing that lets an attacker brute-force the derived key one byte at a time.

**One function holds the AUTH construction, whatever the secret is.** RFC 7296
Section 2.15 gives one formula, and `computeAuthFromSharedSecret` is the only
place its pad string, its PRF order and its operand order are written. A
pre-shared key, an EAP MSK, and SK_pi or SK_pr each enter it as the secret
argument. `verifyPSKAuth` and the EAP verifier share `verifyAuthFromSharedSecret`
for the same reason, so a change to the construction moves the sender and the
receiver together.

<!-- source: internal/component/ike/engine/auth.go -- verifyPSKAuth, computePSKAuth -->
<!-- source: internal/component/ike/engine/eap_auth.go -- computeAuthFromSharedSecret, verifyAuthFromSharedSecret, constantTimeEqualAuth -->

**A signature AUTH is verified by the method number the peer sent.** Method 14
(RFC 7427 Digital Signature) carries an AlgorithmIdentifier and a DER signature.
Methods 9, 10 and 11 (RFC 4754 ECDSA-256, ECDSA-384 and ECDSA-521) carry r
followed by s, each zero-padded to 32, 48 or 66 octets. `verifyECDSAAuth`
refuses any other length, a certificate key that is not ECDSA, and a key on a
curve other than the one the method names. A DER signature sent under method 9
is refused for its length. Method 1 (RSA Digital Signature) is verified with
SHA-1, the default RFC 7296 Section 3.8 names, or with SHA-256, SHA-384 or
SHA-512, whichever the signature's DigestInfo carries.

**The method Ze signs with follows the peer's SIGNATURE_HASH_ALGORITHMS
notify.** RFC 7427 Section 3 permits method 14 only once that notify has been
sent and received by each peer, and Ze sends it in every IKE_SA_INIT. When the
peer's notify arrived, `computeX509Auth` signs with method 14 and an algorithm
from the peer's list. When none arrived (`sa.RemoteHashAlgos` is nil, which
`parseHashAlgoNotify` never answers for a received notify), it signs with the
key's legacy method: method 1, RSASSA-PKCS1-v1_5 over SHA-1, for an RSA key,
and method 9, 10 or 11 by curve for an ECDSA key on P-256, P-384 or P-521. Any
other key is refused with an error naming the key and the fix. Under
`GODEBUG=fips140=only`, where Go refuses SHA-1 signatures, method 1 is refused
with an error naming that mode; Ze sets no FIPS mode itself.

**Method 14's algorithms come from a table of signature families.** Each family
(RSA, ECDSA, Ed25519, Ed448) registers from `init()` in its own
`register_signature_*.go` file, declaring the key type it owns, the hash
identifiers it needs in Ze's notify, how it picks an algorithm from the peer's
list, how it signs and verifies, and the AlgorithmIdentifiers it recognises.
Selection, signing, received-identifier recognition, verification, the notify's
list and the key name in the legacy refusal are all read from that table. The
notify therefore carries SHA2-256, SHA2-384, SHA2-512 and RFC 8420's Identity
(5). An Ed25519 key signs only for a peer that announced Identity, with
AlgorithmIdentifier `30 05 06 03 2B 65 70` and pure Ed25519 over the signed
octets whole; a peer without Identity is refused with the fix named, and no
EdDSA legacy method exists. On receipt the family of the certificate's key
refuses a hash it does not sign with, so an id-Ed25519 AUTH from an ECDSA
certificate fails, and so does an ECDSA identifier from an Ed25519 certificate.
The Ed25519 identifier is matched byte for byte, so one carrying parameters is
refused. Ed448 is the same family shape with AlgorithmIdentifier
`30 05 06 03 2B 65 71`, a 114-octet pure Ed448 signature with an empty context,
and the same refusals. The standard library has no Ed448, so
`internal/core/ed448` holds it, Ze's only importer of `cloudflare/circl`
(`sign/ed448`), and no circl type leaves that package. `crypto/x509` parses a
certificate whose key is id-Ed448 and leaves its `PublicKey` nil, so a family may
declare `certificateKey`, which reads its key from the raw SubjectPublicKeyInfo:
`certificatePublicKey` asks each family that declares one, and a key none reads
is refused. The chain check is unchanged, so an Ed448 leaf a P-256 or RSA CA
issued verifies, and a chain carrying an Ed448 signature does not, because
`crypto/x509` has no Ed448 signature algorithm.

<!-- source: internal/component/ike/engine/auth.go -- verifyRemoteAuth, verifyX509Auth, computeX509Auth -->
<!-- source: internal/component/ike/engine/auth_signature_scheme.go -- signatureScheme, registerSignatureScheme, selectSignatureAlgorithm, receivedSignatureAlgorithm, verifySignature, announcedHashAlgos, certificatePublicKey -->
<!-- source: internal/component/ike/engine/register_signature_eddsa.go -- chooseEd25519Signature, signEd25519, verifyEd25519 -->
<!-- source: internal/component/ike/engine/register_signature_ed448.go -- chooseEd448Signature, signEd448, verifyEd448, ed448CertificateKey -->
<!-- source: internal/core/ed448/ed448.go -- Sign, Verify, ParsePKIXPublicKey, ParsePKCS8PrivateKey -->
<!-- source: internal/component/ike/engine/auth_legacy.go -- computeLegacySignatureAuth, signLegacyRSAAuth, verifyLegacyRSAAuth, fipsOnlyEnforced -->
<!-- source: internal/component/ike/engine/auth_ecdsa.go -- verifyECDSAAuth, signECDSAAuth, ecdsa256, ecdsa384, ecdsa521 -->
<!-- source: internal/component/ike/engine/initiator.go -- parseHashAlgoNotify -->

**The engine emits SA lifecycle events.** `vpn-ipsec/sa-up` and
`vpn-ipsec/sa-down` are registered at init time, so any component can subscribe.

**The two events are a PAIR, and both owner loops produce both.** A path that
emits `sa-up` for an IKE SA emits exactly one `sa-down` when that SA goes down.
It emits that down on every way out, and never a second one for the same SA.

`runInitiator` and `runResponder` each emit `sa-up` at establishment. Each then
calls `emitSADown` when its `runEstablished` returns. Each also clears the
session's SA at that point, so the operator teardown paths find nothing left to
emit a second down for. Subscribers count the two against each other, so an
unpaired emit drifts once per reconnect rather than once per process.

<!-- source: internal/component/ike/engine/events.go -- SA lifecycle event registration -->
<!-- source: internal/component/ike/engine/fsm.go -- runInitiator, runResponder, the emitSADown pair -->

## The padded path probe on the wire

`show mtu` measures a live tunnel's path with an INFORMATIONAL request the
owner loop pads to an exact datagram size (`engine/probe.go`; the loop, the
window and the outcomes are on `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`).
The request carries exactly one payload: a status Notify of the private-use
type `ZE_PATH_PROBE_PADDING` (65280, `wire.NotifyZePathProbePadding`) with an
empty SPI, whose zeroed Notification Data is the padding. RFC 7296 Section 3.10.1
has a peer that does not know the type ignore it and answer with an empty
INFORMATIONAL response; SK padding is not the carrier, because its Pad Length
is one octet (Section 3.14) and an AEAD suite pads nothing (RFC 5282).

The Notification Data length is the requested size minus every other octet of
the datagram. `probeNotifyOctets` computes it from the SA's suite and send path:

| Octets | Part | Present |
|--------|------|---------|
| 20 | IPv4 header | always (the transport is `udp4`; IPv6 is refused `family`) |
| 8 | UDP header | always |
| 4 | non-ESP marker (RFC 3948 Section 2.2) | when the SA sends from port 4500 (`SA.sendPath`) |
| 28 | IKE header | always |
| 4 | SK payload generic header | always |
| 16 or 8 | IV | 16 under CBC, 8 under an AEAD suite (RFC 5282 Section 3.1) |
| 4 + 4 | Notify generic header, then Protocol ID, SPI Size, Notify Message Type | always |
| N | Notification Data | the padding |
| 0..15 | SK Padding | CBC only, to the 16-octet block |
| 1 | Pad Length | always |
| 16 or 12, or the AEAD tag | ICV | the negotiated integrity truncation under CBC; inside the ciphertext under AEAD |

Under CBC the encrypted span is a multiple of 16, so the reachable datagram
sizes sit on a 16-octet grid. A request between two grid points is rounded
DOWN to the grid point below it, never up: a datagram larger than the one asked
for is the one thing a path probe must never send, and a smaller one that fits
is a true lower bound. The size sent travels back in the answer
(`ikeprobe.Result.WireOctets`), so the caller reads the outcome at that size:
asked 1400 on a suite whose grid reaches 1392, the datagram is 1392 octets and
the fit is a fit at 1392. Under AEAD every size from the smallest datagram to
the 3000-octet ceiling (Section 2, `transport.MaxMsgSize`) is reachable and the
size sent is the size asked. The first copy leaves with Don't Fragment set; the
retransmission is the same bytes from the IKE header on (Section 2.1) with DF
clear. A probe is one IKE message and is never IKE-fragmented: Ze negotiates no
RFC 7383 fragmentation today (`wire.NotifyFragmentationSupported` is declared
and never sent), and an implementation of it MUST leave the probe exchange whole
whatever threshold it negotiates, because RFC 7383 Section 2.5.2 searches
fragmentation thresholds downward and a fragmented probe would measure the
threshold rather than the path (`plan/post-release/features/spec-ike-fragmentation-rfc7383.md`).

<!-- source: internal/component/ike/engine/probe.go -- probeNotifyOctets -->
<!-- source: internal/component/ike/wire/payload_notify.go -- NotifyZePathProbePadding -->

## RFC obligations carried by this code

- RFC 7296 Section 2.6 defines the COOKIE mechanism. The responder issues a
  cookie challenge under load and the initiator retries the IKE_SA_INIT with the
  cookie. The inbound rate limiter of each socket, 100 packets per second with a
  burst of 200, is a floor under that, not a replacement for it. It counts only the
  packets that name no IKE SA Ze holds. A packet whose SPIs name one has a budget of
  its own (2000 per second, burst 4000), so a flood from strangers cannot stop the
  liveness checks and rekeys of the tunnels that are up.
  <!-- source: internal/component/ike/engine/inbound_admission.go -- inboundAdmission.admits -->
- One connection attempt makes at most three IKE_SA_INIT retries
  (`maxSAInitRetries`), and COOKIE and INVALID_KE_PAYLOAD share them. A notify that
  asks for what the outstanding request already carries, the same cookie or the group
  of its KE payload, is ignored (`requestAlreadyCarries`). It sends nothing, spends no
  retry, and leaves the retransmission schedule alone. RFC 7296 Section 2.1 makes the
  initiator retransmit, so a link that holds the copies back and then delivers them
  together draws one equal answer for each copy. Before this, four such answers spent
  the whole budget within a millisecond, and the initiator had dropped the SA when the
  responder accepted the retry.
- A different cookie, or a different group that Ze proposed, is a new challenge and
  spends a retry. Section 2.6 asks for that limit because an attacker can forge the
  notify. The comparison is with the outstanding request only, not with every cookie of
  the attempt: after a forged cookie the responder sends its own again, and Ze must
  answer it although it used that cookie before.
- RFC 7296 Section 2.15 governs the AUTH payload, and the signed octets differ
  by role. See `docs/architecture/ike/ipsec-14-responder.md`.
- RFC 7296 Section 2.23 detects a NAT by comparing the peer's NAT_DETECTION
  hashes against the addresses this node runs on. The SA records the verdict in
  three fields, not one. `NATDetected` answers "is there a NAT", and it selects
  UDP encapsulation and starts the keepalive. `BehindNAT` says THIS node's
  address was translated, and `PeerBehindNAT` says the peer's was. Both can be
  true at once, which is the two-NAT case of Section 2.23.1.
- The two side fields are what Section 2.23.1's transport-mode selector
  substitution is written in terms of, so neither is derivable from
  `NATDetected`: both detection branches set that one. Each is written at all
  four NAT_DETECTION branches, two on `fsm.go` for the initiator and two on
  `detectResponderNAT` for the responder, and both are carried across an IKE SA
  rekey by the two producers in `rekey.go`.
- `OriginalTSiAddr` and `OriginalTSrAddr` hold the traffic-selector addresses as
  they arrived, before that substitution replaced them. Section 2.23.1 requires
  the originals kept for the [UDPENCAPS] "real source and destination address"
  and for the TCP/UDP checksum fixup.
- `UseTransportMode` is the IKE_AUTH exchange's negotiated Child SA mode and
  the input to the first Child SA only (`createFirstChildSA`). The IKE SA rekey
  producers build the successor without it, which RFC 7296 Section 2.8 allows
  because the successor "inherits all of the original IKE SA's Child SAs": the
  mode of an installed Child SA is `ChildSA.Mode`. Every CREATE_CHILD_SA
  computes its own mode and passes it as an argument, so no exchange but
  IKE_AUTH reads the field.
- RFC 7296 Section 2.21.2 lets a responder authenticate in IKE_AUTH while it
  refuses the piggybacked Child SA, sending an error notify such as
  `NO_PROPOSAL_CHOSEN` where SAr2 would be, and makes the IKE SA established.
  Ze keeps it in both roles. As initiator, `handleAuthResponse` establishes the
  IKE SA, logs the peer's notify, and sets `SA.IKEAuthChildless`; a response
  with neither SAr2 nor an error notify is read the same way. `runInitiator`
  emits `sa-up` and sends no Delete, and `runEstablished` enters `maintainSA`
  with no Child SA, no `child-up`, no route and no Child lifetime. As responder,
  `buildAuthResponse` builds IDr, CERT when X.509, and AUTH first; when the Child
  SA half fails (`selectAuthChildSA`, or the dataplane install),
  `buildChildlessAuthResponse` answers that half with the error notify and the
  IKE SA establishes with no Child SA. The EAP responder keeps a refusal found on
  its first IKE_AUTH (`SA.eapChildRefusal`) for the final IKE_AUTH to answer.
- RFC 7296 Section 3.3.6 makes the initiator check that the accepted offer is
  consistent with one of its proposals. As initiator, Ze refuses an SA payload
  that carries more than one proposal, because nothing says which was accepted: in
  IKE_SA_INIT (`handleSAInitResponse`), and in the later exchanges, where each
  proposal also has its own SPI (`answeredESPSPI`, `answeredIKESPI`). It refuses an
  answer that names two transforms of one type (RFC 7296 Section 2.7,
  `refuseRepeatedTransform`), and a Child SA answer that names a Diffie-Hellman
  group the request did not offer, or leaves out the one it did
  (`checkAnsweredDHGroup`). NONE and an absent transform read the same when the
  request offered no group.
- RFC 7296 Sections 3.3.2 and 3.3.3 define Transform Type 5 (ESN) with IDs `0`
  (No ESN) and `1` (ESN) for AH and ESP only. `wireIKEOffer` emits zero ESN
  transforms in IKE SA proposals, and inbound `wireProposalsToIKE` / `appendIKECombinations`
  and `TransformTypeUnderstoodIKE` refuse any IKE SA proposal carrying Transform Type 5
  (`ErrTransformTypeNotUnderstood` wrapping `ErrNoProposalChosen`) while still evaluating
  clean fallback proposals in the same SA payload (`RFC 7296 Section 3.3.6`). `espProposalWire` emits `[0]` for
  `ESNDisabled`, `[1]` for `ESNRequired`, and `[0, 1]` for `ESNOptional`.
- On the responder, `esnNegotiate` picks one agreed ESN value from the peer's
  offered IDs and the local `ESNMode`. It prefers `1` when both peers permit
  `[0, 1]`, and it refuses disjoint sets or unknown IDs. `espAnswerWire` then
  emits one chosen ESN transform (`0` or `1`) even when the configured proposal
  uses `ESNOptional`.
- On the initiator, `verifyAcceptedOffer` calls `acceptedESPESNConsistent` and
  `espConfigForAccepted` to enforce RFC 7296 Section 3.3.6 before Child SA
  installation. SAr2 must carry one valid ESN transform (`0` or `1`) that the
  matched proposal offered. Missing, duplicate, unknown, unoffered, or
  cross-proposal ESN answers fail closed. Verified answers set
  `acceptedOffer.ESPESN` and store it in `SA.ChildESN`.

<!-- source: internal/component/ike/engine/esp_answer.go -- answeredESPSPI, answeredIKESPI, checkAnsweredDHGroup, espAnswerWire -->
<!-- source: internal/component/ike/engine/initiator.go -- wireIKEOffer, espProposalWire, verifyAcceptedOffer, refuseRepeatedTransform, acceptedOffer, parseAcceptedESPESN, esnModeAllows, acceptedESPESNConsistent, espConfigForAccepted -->
<!-- source: internal/component/ike/engine/responder.go -- esnNegotiate, matchOfferedESPWithESN, selectResponderESP -->
<!-- source: internal/component/ike/engine/fsm.go -- handleSAInitResponse -->
<!-- test: internal/component/ike/engine/accepted_proposal_refusal_test.go -- TestInitiatorRefusesTwoProposalsInTheSAInitAnswer, TestInitiatorRefusesARepeatedTransformInAnAnswer -->
<!-- test: internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go -- TestResponderRefusesIKESAProposalWithESN, TestResponderIKERekeyRefusesProposalWithESN -->
<!-- test: internal/component/ike/engine/accepted_proposal_test.go -- TestInitiatorRefusesAnInconsistentESPAnswer, TestInitiatorRefusesASecondGroupInAPFSAnswer, TestInitiatorRefusesTwoProposalsInAnIKERekeyAnswer -->
<!-- source: internal/component/ike/engine/sa.go -- NATDetected, BehindNAT, PeerBehindNAT, OriginalTSiAddr, OriginalTSrAddr, IKEAuthChildless, eapChildRefusal -->
<!-- source: internal/component/ike/engine/fsm.go -- handleAuthResponse, runInitiator -->
<!-- source: internal/component/ike/engine/responder.go -- buildAuthResponse, selectAuthChildSA, buildChildlessAuthResponse -->
<!-- source: internal/component/ike/engine/established.go -- runEstablished -->
<!-- source: internal/component/ike/engine/ts_nat_substitute.go -- substituteResponderSelectors, substituteInitiatorSelectors -->

<!-- source: internal/component/ike/engine/cookie.go -- cookie generation and validation -->
<!-- source: internal/component/ike/engine/doctor_cookie.go -- cookie readiness check -->
<!-- source: internal/component/ike/engine/sa_init_retry.go -- retrySAInit, requestAlreadyCarries, maxSAInitRetries -->
<!-- test: internal/component/ike/engine/rfc7296_sa_init_burst_test.go -- TestBurstOfEqualCookiesDrawsOneRetry, TestBurstOfEqualInvalidKEDrawsOneRetry, TestDifferentCookiesStillEndAtTheBudget, TestGenuineCookieIsAnsweredAfterAForgedOne -->

## MOBIKE owner state

`mobike.go` owns the negotiated capability, current local tuple, pending COOKIE2
request and queued address update. The established loop services it on the same
one-second tick and request window as rekey, DPD and Delete. Retransmissions keep
their original bytes and Message ID. A request sent from multiple source addresses
is followed by a fresh INFORMATIONAL request, even if its old COOKIE2 matches.
A missing or mismatched COOKIE2 closes the IKE SA.

The MOBIKE role belongs to the first IKE SA, not the latest IKE rekey's initiator.
`inheritSendPath` retains that role. Only the original initiator selects a new
address pair; a responder accepts an explicit `UPDATE_SA_ADDRESSES` and checks
return routability before changing the Child SA. It refuses the update with
`UNACCEPTABLE_ADDRESSES` when the session's installed Child SA runs transport mode
(RFC 4555 Section 1.1: "(transport mode IPsec SAs are beyond the scope of this
document)."). `acceptMobikeUpdate` reads that mode from the Child SA itself
(`getChildSA`), never from an IKE SA flag, so an IKE SA rekey cannot bypass the
refusal, and a tunnel-mode Child SA on a peer configured for transport proceeds to
the address checks.
Promotion refreshes that path from the old SA: a COOKIE2 check started while an
IKE replacement awaited Delete is reissued under the new keys and Message ID.

The original initiator finds its new source on each tick (`mobikeSource`). A session
whose local address `vpn ipsec interface` filled in takes that interface's address,
which a rebind moves with the interface ("Following a dynamic WAN address" below).
Any other session keeps its current local address while an interface of the default
network instance still holds it, and otherwise asks the routing table for the source toward the peer
(`routeSourceTo`). On Linux that is
an `RTM_GETROUTE` request, as strongSwan's kernel-netlink `get_source_addr` does,
and never a connected socket: a UDP connect is an output route lookup the kernel
runs through the SPD, an ephemeral socket carries none of the per-socket bypass
Ze's IKE sockets do, and under the
catch-all DISCARD (`vpn ipsec unmatched`, discard by default) it fails with EPERM,
so a moved initiator would never send `UPDATE_SA_ADDRESSES`
(`TestMOBIKERouteSourceUnderTheCatchAllDiscard`).

Reply tuples are transient, with MOBIKE and without it. A valid request receives its
answer at the observed source (`docs/architecture/ike/ipsec-9-ikev2-eap-nat.md`, "The
rebind: a NAT that moves the peer after establishment"), but an ordinary packet cannot
replace the stored MOBIKE endpoint. `NO_NATS_ALLOWED` is checked against the actual IP addresses and UDP
ports before address updates, Deletes or other state changes. A mismatch receives
`UNEXPECTED_NAT_DETECTED`; none of the protected tuple is adopted.

`SiteToSitePeer.ProhibitNAT` comes from `nat-traversal prohibit`; its zero value
retains the existing allow policy. The first IKE_AUTH producer and the MOBIKE
address-update producer serialize their chosen source/destination IPs and ports
into `NO_NATS_ALLOWED`. A retransmission retains those authenticated bytes; after
an address change the fresh request protects the new tuple.

The policy is enforced before establishment and migration, not only advertised.
A detected NAT refuses IKE_AUTH under prohibition. A translated NAT-detection
answer cannot enable ESP-in-UDP during migration, even with a correct COOKIE2.
A prohibiting responder rejects unprotected MOBIKE address updates before changing
its endpoint. Allow mode keeps the existing NAT behavior.
If first IKE_AUTH has not demonstrated RFC 4555 support through
`MOBIKE_SUPPORTED` or `NO_NATS_ALLOWED`, a local NAT-policy refusal uses the base
`AUTHENTICATION_FAILED` error. It cannot send a fatal extension error merely
because local configuration requires that extension (RFC 7296 Section 2.21.2).

The configured responder is the address-selection policy. Ze advertises no
additional addresses, and ignores the peer's optional alternatives. Runtime
movement leaves configuration untouched. A configuration edit still follows the
restart path above.

<!-- source: internal/component/ike/engine/mobike.go -- mobikeState, startMobikeRequest, handleMobikeResponse, validateMobikeRequest -->
<!-- source: internal/component/ike/engine/mobike_route_linux.go -- routeSourceTo -->
<!-- source: internal/component/ike/engine/inbound.go -- handleOwnedInbound, handleInformationalOwned -->
<!-- source: internal/component/ike/engine/sa.go -- inheritSendPath -->

## Traps this code exists to avoid

**Dual storage means neither accessor implies the other.** Because a nested map
is stored as a container AND as list entries, `GetContainer` and
`GetListOrdered` both return data for the same key. Do not read the absence of
one as evidence about the other.

**Remote identity policy is separate from the certificate check.** The peer's
claimed ID is matched against config, not inferred from the certificate. That
lookup has its own file.

**A discarded EAP packet is not a dead SA.** `handleEAPResponse` puts the SA in
`StateDead` for any non-nil `PeerResult.Err`, so reporting an error for a packet
RFC 3748 makes the peer drop would let one forged packet end the exchange. A
discard is `PeerResult.Discarded` instead. Nothing is sent, the SA stays in
`StateEAPInProgress`, and the retransmit timer is re-armed before the handler
returns, which is the state a peer that never received the packet would be in.
`maxEAPRounds` still counts the round, so a flood ends the exchange rather than
holding it open. The engine writes `ike: EAP packet discarded` with the Code, the
Type and the Identifier, because the silence RFC 3748 asks for is owed to the
authenticator and not to the operator.

**A Notification message reaches the operator through the log.** RFC 3748 Section
5.2 says the peer "SHOULD display this message to the user or log it if it cannot
be displayed". A daemon has no user to display it to, so the log line is the
display: `ike: EAP notification from the authenticator` at Info, with the peer
name and the message. The message is unauthenticated and is chosen by whoever
sent the packet, so it is passed as a slog value and is never built into a format
string, a path or a command. Ze sends the Notification Response on the same
round, because `PeerResult` carries `Notified` beside `Response`.

`PeerResult.Indication` is reported the same way, at Debug, and it is REPORTED
rather than judged: on TLS 1.3 an EAP-TLS exchange that carried no protected
success result indication arrives as an `Err` instead, so the log line names the
octets an accepted exchange carried.

<!-- source: internal/component/ike/engine/fsm.go -- handleEAPResponse -->
<!-- source: internal/core/eap/peer.go -- PeerResult, peerDiscard, notificationResponse -->

<!-- source: internal/component/ike/engine/remote_id.go -- remote identity matching -->
<!-- source: internal/component/ike/engine/notify_error.go -- error notification emission -->

## Following a dynamic WAN address

`dynamic_wan.go` holds the address worker. It also owns the timer that tries a
refused final SPD entry again (below). Two sources feed its one-slot trigger
channel, drained by one goroutine:

- the kernel address table watch (`network.WatchAddresses`, the one the BGP
  reactor uses), which the worker opens itself and starts again 5 s after it
  fails or ends. It is the source that always runs: the iface component's
  monitor starts only from an `interface` block, and a WAN named only by
  `vpn ipsec interface` has none, so with the bus alone a WAN that appeared after
  start was never followed;
- `interface/addr-added`, `interface/addr-removed` and `interface/created` on the
  bus, for what the kernel table does not carry: an interface created with no
  address, and the addresses a VPP backend reports.

A signal is a trigger and `resolveInterfaceAddrFn` is the truth, so a burst
costs one read. A build with no address watcher (not Linux) logs a warning once
and follows the bus alone.

`readInterfaceAddr` separates two failures of that read. An error wrapping
`iface.ErrInterfaceNotFound` is the backend's answer that the device does not
exist (the resolver's MAC selector answers the same when the list it read holds
no such device), and a device that does not exist holds no address: the read
answers the empty address, and the peers that took it stop and wait (AC-4, the
`ppp0` a PPPoE session deletes when it ends). Any other error is a read that
did not answer, and `followAddress` keeps what runs. The absence is logged
once when it begins (`ikeEngineState.ifMissing`), because the watch re-reads
the interface after every address change on the host. Every writer of `ikeEngineState` (an apply, the
deferred startup reconcile, the worker) holds `applyMu`.

`planPeers` derives, from the configuration as written and the interface address,
which peers run, the local address each sends from, and the socket pair each holds:

| Local origin | Pair |
|--------------|------|
| no `interface`, `local-address` stated (`auto` or literal) | the primary pair (wildcard in production) |
| `interface`, `local-address auto` (or a `respond` peer with no `local-address`), or the interface's own address | the primary pair, bound to the interface address, closed while it has none; `auto` peers wait in `plan.waiting` |
| `interface`, another literal | a pair bound to that literal, untouched by interface events |
| unstated or unusable `local-address` (absent on `initiate`, unspecified, or mismatched address family) | none; the peer is held in `plan.held`, never enters `plan.cfg.Peers` or `plan.waiting`, and `resolveCyclePair` refuses it directly |

Held peers stay in `s.applied`, so `planXFRMInterfaceEntries(s.applied)` keeps
their XFRM interface SPD entries and `unmatched discard` in force, while
`reCtx` stores `plan.cfg` so `clear vpn ipsec sa` and interface address events
never start them. `peersWithoutLocalAddress` and `unbindablePeers` count only
`usesAutoLocal` (`SourceAuto`) peers, so held peers neither trigger interface
read refusals nor appear in `ipsec-interface-address`. On startup,
`vpn/ipsec/site-to-site/peer[*]/local-address` is registered as a closed leaf
(`config.RegisterClosedBlock`), so a refusal beneath it keeps `vpn ipsec`,
sibling peers, and SPD entries intact.

<!-- source: internal/component/ike/engine/dynamic_wan.go -- peerPlan, usesAutoLocal, planPeers -->
<!-- source: internal/component/ike/engine/cycle_addr.go -- resolveCyclePair -->
<!-- source: internal/component/ike/engine/register.go -- init, peersWithoutLocalAddress, unbindablePeers -->
<!-- source: internal/component/ike/ipsec/config.go -- parseSiteToSitePeerWithGroups -->
<!-- source: test/ipsec/ipsec-follows-wan-address.ci -- dynamic WAN peer using local-address auto -->
<!-- source: test/ipsec/ipsec-startup-serves-bindable-peers.ci -- respond peer without local-address waits for interface -->
<!-- test: internal/component/ike/engine/local_address_test.go -- TestPlanHoldsUnstatedPeer, TestStartHoldsOnlyThePeerWithoutLocalAddress, TestInterfaceWaitTextNamesAuto -->

With live XFRM migration the port-4500 socket is one wildcard socket every pair
shares. `rebindListeners` stops only the sessions whose pair moves (the host in
`PeerSession.sockets`), then closes and reopens that pair; the reconcile restarts
them, since their filled `local-address` changed. A route-chosen session whose
source left the host is restarted unless its SA negotiated MOBIKE, which moves
itself (RFC 4555 Section 3.5).

**Owner decision, 2026-11-20: an interface-mode session whose SA negotiated MOBIKE
survives an address move.** Stopping it like any other session on the moving pair
let a fresh IKE_SA_INIT from the new address replace the SA before `serviceMobike`
could send UPDATE_SA_ADDRESSES (seen in the `mobike-initiator` interop scenario).
`mobileSessionsOn` keeps a session on the moving primary pair when its local address
is the interface's fill-in before and after the move, its SA negotiated MOBIKE
(`SA.mobikeUp`, which an IKE SA rekey carries), it sends from the shared wildcard
NAT-T socket, which the move leaves open, and no parallel responder handshake is
pending. Its SA floated to port 4500 when MOBIKE was negotiated, so the closing IKE
socket carries none of its traffic. Once the new pair is open, `repointSessions`
stores that pair in the session (`PeerSession.sockets`, one atomic value holding
both sockets, the pair's host and whether the interface filled the local address
in), and every reader loads it whole: the next connect cycle, a responder SA the
dispatch goroutine creates, and the Delete of a retired successor. The reconcile
leaves the session running (`followedInterfaceAddress`): a `local-address` that
differs only by the interface fill-in, on a session that already holds the pair the
plan names, is not an edit. On its next tick the owner loop takes the reopened IKE
socket for the SA and asks `mobikeSource` for its address: the interface's, as the
session now holds it, rather than the routing table's answer, because the operator
named the interface. MOBIKE then sends UPDATE_SA_ADDRESSES from there and moves the
IKE and Child SAs, as a route-chosen MOBIKE session already does. A session that
misses any of these conditions is stopped and restarted as above. Set aside: keeping
the restart and running the scenario in route-chosen mode, which leaves MOBIKE
unusable on a CPE that uses `vpn ipsec interface`.

<!-- source: internal/component/ike/engine/apply.go -- rebindListeners, mobileSessionsOn, repointSessions, stopSessionsExcept -->
<!-- source: internal/component/ike/engine/reconcile.go -- sessionSockets, currentSockets, cyclePeer, followedInterfaceAddress -->
<!-- source: internal/component/ike/engine/mobike.go -- serviceMobike, mobikeSource -->

Each initiator cycle resolves its pair first (`resolveCyclePair`, `cycle_addr.go`):
the remote name, and the route-chosen source through `routeSourceTo`. The pair is
stored on the SA (`cycleRemote`, `cycleLocal`) and every reader takes it through
`cycleRemoteAddress` and `cycleLocalAddress`. A responder SA records the datagram's
source and destination the same way. `respond` peers configured by name are matched
against `respondNames` (`respond_names.go`), which only the worker fills.

### The timer for a refused final SPD entry

The address worker also tries again the SPD entries that the dataplane refused:
the node-wide catch-all, the own final entry of each bound XFRM interface, and
each operator entry the start could not install. The timer is one more case of the select in `addressWorker.run`, so
no second goroutine writes the SPD, and a retry never runs beside an apply.

The timer serves each backend. On VPP a final entry replaces only an entry of its own
role (`vppSameSPDScope`), so a retry leaves the PROTECT entries of a tunnel that
negotiated the wildcard alone. While the bind of the WAN interface is refused there, the
pass tries that bind (`retryPolicyInterface`) and nothing else: the bind takes the final
entries with it, and the operator entries follow. Two more things keep the timer armed on
both backends: a takeover that waits, and an old rule that the kernel or VPP did not remove.
On VPP a third one does: an interface that it did not release (below).

| State | Event | Next state |
|-------|-------|------------|
| Not armed | A trigger was served and a refusal is recorded (`finalEntryRetryDue`) | Armed, 10 seconds (`finalEntryRetry`) |
| Not armed | A trigger was served and nothing is recorded | Not armed |
| Armed | Another trigger was served | Armed, same deadline, so frequent address events cannot put the retry off |
| Armed | The wait is over, the pass ran, and a refusal is still recorded | Armed, 10 seconds |
| Armed | The wait is over, the pass ran, and nothing is recorded | Not armed |

`applyConfigLocked` kicks the worker last, so the first trigger after a start
already finds the refusals of that start.

One pass (`retryRefusedFinalEntries`) holds `applyMu` throughout and has two steps.
Neither waits for the other:

1. `retryNodeWideFinalEntry` installs the node-wide catch-all, when it is recorded
   as refused, through `assertUnmatched`, under the rules of the start. Once the
   whole entry is in, it logs one Info line. Then `retryRefusedSPDPolicies` tries
   each operator `vpn ipsec policy` entry the start had refused, at every pass that
   finds or puts the catch-all in, and at none while the catch-all is refused or
   held. One try is not enough, because a bypass refused under a DISCARD in force
   can be the one that lets the operator in. So a refused operator entry
   (`spdRefused`) arms the timer as a refused final entry does. An entry that goes
   in leaves the record with one Info line. In the pass that put the catch-all in,
   the start's line about an implicit discard follows when `unmatched` is unset.
2. `retryInterfaceFinalEntries` reads the recorded interfaces and tries their
   final entries, and touches no guard and no exemption. Once an interface has its
   entry, one full pass (`followXFRMInterfaces`) places the guard and the
   exemptions after it. An address event runs that same full pass, and does not
   try the node-wide catch-all.

Between the two steps the pass tries the holds of the tunnels that the kernel refused or did
not release (`retryHolds`). After them it tries again each old rule that is still there.

**A takeover that waits goes first.** On VPP that is the bind above. The Linux kernel binds
nothing, so there the pass runs in the order of a start:

1. List the old rules (`holdOldTunnels`). When the kernel still does not answer, or another Ze
   still uses the rules, the pass ends here.
2. Put the final entry in, and then the operator entries. They were held back and not refused
   (`entriesWait`), so the operator entries go in whatever the final entry meets.
3. Remove the old entries that let packets pass (`removeOldPassesAtStart`).
4. Put every hold in, because one that waited is not recorded as refused.
5. Make one full round over the XFRM interfaces (`followXFRMInterfaces`): the final entries, the
   guard and the exemptions. The guard waited too, because its firewall table can be that of
   another Ze.
6. Settle the old rules, and start the peers.

While an entry waits, neither the log nor `ipsec-spd-install` calls it refused: the old rules
are in force, and `ipsec-takeover` says why Ze waits.

**The hold.** The pass installs no DISCARD while an operator entry of the running
configuration is neither installed in its running form nor recorded as refused
(`missingRunningEntry`). A reload reconciles the operator entries before it
installs the catch-all, so a commit refused at the catch-all leaves that state,
and the missing entry may be the one that lets the operator in. The record then
holds `unmatchedHeldRefusal`, which names the entry and gives the restart as the
fix, and the timer stays armed. A restart, or the next accepted commit that
changes `vpn ipsec`, ends the hold. On VPP an address event keeps the same hold
(`holdsDiscard`), and it lasts only while the SPD is bound (`PolicyInterfaceBound`). When
VPP restarted or the interface came back, the SPD has to be bound again, and it is never
bound without its final entry, so the DISCARD goes in with it. A BYPASS catch-all is never held, and the hold
stops no interface's own entry.

**The records.** `unmatchedRefused`, `interfaceCatchAllRefused` and `spdRefused`
(the operator entries) arm the timer, feed the `ipsec-spd-install` doctor check,
and hold the last refusal, so one cause makes one Error line over any number of
retries and address events. A half of an operator entry that went in and could not
be taken back is in `spdDiverged`, and its Error line follows the same rule. An
interface leaves its record when its whole final entry is in, or when an adopted
configuration no longer binds it. An interface that cannot be read keeps its
record, and its Warn line comes once for each cause (`interfaceReadFailed`). When
an apply ends, refused or accepted, the last failed read of each interface the
running configuration does not bind is dropped, so the next commit that binds it
warns again. A backend switch clears every record with the SPD it releases.

<!-- source: internal/component/ike/engine/spd_policy.go -- installEachSPDPolicy, undoSPDInstall -->
<!-- source: internal/component/ike/engine/unmatched_xfrm_interface.go -- forgetUnboundReadFailures -->
<!-- test: internal/component/ike/engine/final_entry_retry_operator_test.go TestRefusedOperatorEntryRetriedUnderTheDiscard -->
<!-- source: internal/component/ike/engine/final_entry_retry.go -- finalEntryRetry, finalEntryTimer, finalEntryRetryDue, retryRefusedFinalEntries, retryNodeWideFinalEntry, retryInterfaceFinalEntries, missingRunningEntry, unmatchedHeldRefusal -->
<!-- source: internal/component/ike/engine/dynamic_wan.go -- addressWorker, addressWorker.run, followAddress -->
<!-- source: internal/component/ike/engine/apply.go -- applyConfigLocked, retryPolicyInterface, retryRefusedSPDPolicies, recordUnmatchedRefusal -->
<!-- source: internal/component/ike/engine/unmatched_xfrm_interface.go -- followXFRMInterfaces, placeXFRMInterfaceFinalEntries, forgetUnboundXFRMInterfaces, recordInterfaceCatchAllRefusals, readBoundXFRMInterface -->
<!-- test: internal/component/ike/engine/final_entry_retry_test.go TestFinalEntryRetriedAfterStart -->
<!-- test: internal/component/ike/engine/final_entry_retry_node_test.go TestFinalEntryRefusalLoggedOncePerCause, TestFinalEntryRetryWaitsForTheApplyAndTheStop, TestVPPFinalEntryRetriedKeepsTheTunnelEntries, TestOperatorEntriesFollowTheNodeWideEntry, TestRetryHoldsTheDiscardWhileARunningEntryIsMissing, TestAddressEventsDoNotHoldTheRetryOff -->
<!-- test: internal/component/ike/engine/final_entry_retry_interface_test.go TestInterfaceFinalEntryRetriedAfterStart, TestInterfaceRetriedWhateverTheNodeWideEntryMeets, TestUnreadInterfaceKeepsItsFinalEntryFinding -->
<!-- test: internal/component/ike/engine/final_entry_retry_kernel_linux_test.go TestFinalEntryRetryInstallsAgainstTheKernel -->

### The settlement between the first apply and the peers

The IPsec rules of a ze that was killed or that restarts are still in force when the next
engine starts, in the Linux kernel and in VPP. The engine takes them over with four calls of
`dataplane.TunnelTakeover` ([ipsec-8](ipsec-8-ikev2-child-xfrm.md#the-rules-that-outlive-ze)).
Both backends have that contract. A dataplane without it skips them.

| When | Call | Linux kernel | VPP |
|------|------|--------------|-----|
| In each apply, after the bind and before the final entry (Linux) and any operator entry | `HoldTunnels` (`holdOldTunnels`) | Lists the old rules once, and deletes the old SAs: a new hold can replace the one policy that names an SA | Puts the holds in. A new `bypass` could rank before the old tunnel entry |
| In each apply, after the operator entries and before the holds of the engine | `RemoveOldPasses` (`removeOldPasses`) | Removes each old entry that lets packets pass and that nobody asked for. A hold ranks last, so behind such an entry it would stop nothing | Nothing to do, because its holds keep their rank |
| In each apply, after the last step that can refuse it | `SettleOldRules` (`settleOldRules`) | Removes the old tunnel entries, then what drops | Removes the old rules and keys |
| When every entry of a Child SA is in | `TunnelInForce` (`tunnelInForce`) | Nothing to do: a hold stays beside its tunnel | Ends the holds of the peer. Half a tunnel ends none |

**The peers start after both the settlement and `OnAllPluginsReady`.** Whichever comes last
starts them (`startPeers`). While the takeover waits (`takeoverRefused`), no peer starts, also
not by `clear vpn ipsec sa`, and a commit that changes `vpn ipsec` is refused. A commit that
deletes `vpn ipsec` goes through. When the kernel has no rule of this engine yet, that commit and
its rollback change no rule, and the takeover waits on. The timer above
goes on in the order of a start. These are the causes of a wait:

| Backend | Cause | What goes in meanwhile |
|---------|-------|------------------------|
| Linux kernel | The kernel does not list its policies or SAs | Nothing |
| Linux kernel | Another Ze has [the sign](ipsec-8-ikev2-child-xfrm.md#the-sign-that-an-engine-uses-the-rules) | Nothing |
| Linux kernel | The kernel does not delete an old entry that lets packets pass | All but the holds that would replace an old tunnel entry |
| VPP | It gives no answer, or refuses a hold | The final entries |

What the kernel or VPP refuses to remove in the settlement holds no peer back. On Linux the
settlement itself also waits while the kernel refuses the final entry or a hold: the old entry
there is then the only one. That wait starts the peers all the same.

The log and `ze show doctor` report each wait and each rule that is left. On VPP the doctor
also names each peer whose traffic is dropped until its tunnel is back (the check
`ipsec-takeover`, [doctor and health checks](../doctor-and-health-checks.md)).
<!-- source: internal/component/ike/engine/doctor_takeover.go -- takeoverFindings -->
<!-- source: internal/component/ike/dataplane/takeover_linux.go -- HoldTunnels, rulesInUseLocked, installWaitsLocked, RemoveOldPasses, SettleOldRules -->
<!-- test: internal/component/ike/engine/takeover_kernel_test.go TestLinuxTakeoverWaits, TestRoundOneComesBeforeTheHolds, TestSettlementWaitsForARefusedEntry -->

### The release of the old interface

VPP judges no packet on an interface without the SPD. So the interface that a commit leaves
keeps its rules until nothing can refuse the commit any more. A commit that names another
`vpn ipsec interface` binds that one beside it. A commit that deletes `vpn ipsec` ends the
tunnels, and at first changes no binding, no final entry and no operator entry. The `discard`
is still in force then, and a `bypass` that went before it could cut the operator off.

| What happens | What the engine does |
|--------------|----------------------|
| Every plugin applied the commit (`OnConfigCommitted`), or the start ended | `endApply` releases the old interface. For a deleted `vpn ipsec` it unbinds the SPD, and then removes the operator entries and the final entries (`clearPolicyInterface`) |
| The engine refuses the commit | `restorePolicyInterface` names the running interface to the dataplane again, `restoreHolds` makes its holds again, and the one of the commit is released |
| Another plugin refuses the commit | The rollback applies the running configuration, and then the one of the commit is released |
| That rollback is refused too | Nothing is released. After a deleted `vpn ipsec` every rule of before is still in force, and stays (`deletionOpen`). The timer stands still meanwhile. An accepted commit that changes `vpn ipsec` ends that, and so does `ze request plugin restart ike` |
| VPP refuses the release | It is logged once for each cause and kept in `releaseRefused`, which the doctor reports. The timer tries it again. No commit is refused for it |
| The bind is refused, or the takeover waits | Nothing is released until that has ended |

The undo of a refused commit depends on what runs. Without `vpn ipsec`, the SPD leaves the
interface again, or its `discard` would block a router that runs without IPsec. With the block
and without an interface, as a file written by hand can have it at a start, nothing is unbound:
rules of an earlier ze can be in force there. When there were none, the SPD of the refused
commit stays on its interface, and a `discard` in it can block the router until a commit sets
the interface or deletes `vpn ipsec`.

One moment is left. A reload can be refused after every plugin has committed, when the daemon
cannot publish the configuration. Ze then applies the earlier one again, and the interface of
that one has no rules until its bind.
<!-- source: internal/component/ike/engine/apply.go -- endTransaction, endApply, deletionOpen, clearPolicyInterface, releaseOldInterfaces, restorePolicyInterface -->
<!-- source: internal/component/ike/engine/register.go -- runEngine -->
<!-- test: internal/component/ike/engine/takeover_test.go TestInterfaceIsReleasedWithTheTransaction, TestRefusedMoveKeepsTheOldInterface, TestRefusedFirstInterfaceIsUndone, TestPluginEndsTheTransaction -->
<!-- test: internal/component/ike/engine/backend_selector_test.go TestIKEEngineReloadDeleteIPsecKeepsActiveBackend -->
<!-- source: internal/component/ike/engine/takeover.go -- holdOldTunnels, settleOldRules, restoreHolds, startPeers, publishReEstablish, tunnelInForce -->
<!-- source: internal/component/ike/engine/apply.go -- applyConfigLocked, retryPolicyInterface -->
<!-- test: internal/component/ike/engine/takeover_test.go TestOldRulesAreSettledBeforeThePeers, TestStartSettlesBeforeThePeers, TestHoldKnowsTheOperatorEntries -->
