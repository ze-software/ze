# IPsec CLI, web and observability

The presentation layer over the IKE engine: show and clear commands, a
streaming monitor, a health check, Prometheus metrics, and a web page. It reads
engine state and touches no kernel or network code.

<!-- source: internal/component/ike/cmd/show_ipsec.go -- show vpn ipsec, status, peer -->
<!-- source: internal/component/ike/cmd/ipsec.go -- clear vpn ipsec sa -->
<!-- source: internal/component/ike/cmd/monitor_ipsec.go -- monitor vpn ipsec streaming handler -->
<!-- source: internal/component/ike/engine/health.go -- IPsec health check -->
<!-- source: internal/component/ike/engine/metrics.go -- IPsecMetrics, ze_ipsec_sa_count, ze_ipsec_tunnel_up, ze_ipsec_rekey_total -->
<!-- source: internal/component/web/page_vpn_ipsec.go -- the VPN IPsec table page -->

## Decisions

**The SA table is an atomic pointer; the active peer map is behind a mutex and
readers get snapshot copies.** The first attempt held the peer map behind an
atomic pointer too, which raced the engine's configure callback against the RPC
goroutines. `setActivePeersFor` stores the owning `*SATable` and advances the
dataplane generation under `peersMu`. On `runEngine` exit, `clearActivePeers`
sets `activePeersMap` to `nil` only for its matching owner. A kernel read that
spans a republished or cleared map then answers unknown rather than drift.

`TerminateAllSAs` and `TerminatePeerSA` check `activePeersMap == nil` under
`peersMu`. When `nil`, both return `ErrEngineNotRunning` so a stopped engine
never reads as zero peers or an unknown peer.

<!-- source: internal/component/ike/engine/register.go -- ActiveTable, ActivePeers, peerInfoMap, setActivePeersFor, clearActivePeers, ErrEngineNotRunning, TerminateAllSAs, TerminatePeerSA -->

**A stopped IKEv2 engine is an operator error, never an empty SA table.**
`show vpn ipsec`, `show vpn ipsec | limit peer <name>`, `clear vpn ipsec sa all`,
and `clear vpn ipsec sa peer <name>` share one `opererr` refusal. It calls
`ipsecEngineNotRunningResponse` to report `ipsec engine not running`, why SAs
cannot be read or cleared, and `fix: show vpn ipsec | status`. The same
constants register with `command.RegisterFailures` on `show vpn ipsec`,
`clear vpn ipsec sa all`, and `clear vpn ipsec sa peer` (with no inheritance to
child dataplane or sibling monitor commands). `show vpn ipsec | status` and
`show vpn ipsec | summary` remain `StatusDone` diagnostic views that gate
`configured-peers` on `running` (`ActiveTable() != nil`) so a stopped engine
always reports `engine-running: false` with zero counts.

`monitor vpn ipsec` stays attachable before `vpn ipsec` starts. It subscribes to `ze.EventBus` to
capture initial `sa-up` events without non-JSON lines breaking NDJSON pipes.

<!-- source: internal/component/ike/cmd/show_ipsec.go -- ipsecEngineNotRunningFailure, ipsecEngineNotRunningResponse, showVPNIPsecAllSAs, showVPNIPsecPeerDetail, showVPNIPsecStatus, showVPNIPsecSummary -->
<!-- source: internal/component/ike/cmd/ipsec.go -- init, handleClearIPsecSAAll, handleClearIPsecSAPeer -->
<!-- source: internal/component/ike/cmd/monitor_ipsec.go -- streamIPsecMonitor -->

**`PeerSession.Stop` uses `sync.Once`.** Reconciliation and `TerminateAllSAs`
can race on the same session, and a double close of the stop channel panics.

**`PeerInfo` is a snapshot struct, not exported fields.** The peer session holds
crypto key material on the child SA. Exporting the fields would leak it into the
show layer. `Info()` copies under the mutex; `peerInfoMap()` returns value
copies. The snapshot names each child SA half as a destination-qualified
`SAIdentity`, not as a bare SPI, so a kernel lookup matches one SA. It also
carries whether removal of that child SA has started, read under the observation
mutex.

**`PeerInfo` describes the Child SA as INSTALLED, never as configured.** Its
`ESPEncryption` and `ESPIntegrity` are read from `ChildSA.ESPGroup`, which holds
the ONE proposal the peer accepted: `selectResponderESP` narrows it on the
responder, the IKE_AUTH response path narrows it on the initiator, and each rekey
narrows the replacement's copy. Until 2026-09-16 `Info` read the session's
configured group instead, so a peer that accepted the second of two proposals was
reported as running the first. The typed `ESPEncryptionID`, `ESPKeyBits` and
`ESPIntegrityID` beside the names are the RFC 7296 Section 3.3.2 transform ids,
for a reader that derives from the algorithm. An AEAD proposal reports its
integrity as `none`, the transform's AUTH_NONE, rather than the config enum's zero.
The snapshot carries the installed endpoints in `ChildRemoteAddr` and
`ChildLocalAddr`. The CLI's `child-sa.udp-encapsulation` reports whether this
SA receives ESP inside UDP (`ChildUDPEncap`). Outbound MTU sizing uses the
installed mode, transform and remote address family, and adds the UDP header
only when `ChildOutboundUDPEncap` is true. A peer can receive ESP inside UDP
while sending bare ESP.
<!-- source: internal/component/ike/engine/inventory.go -- tunnelOf -->
<!-- source: internal/component/mtu/cmd/overhead.go -- deriveESPOverhead -->

**A childless peer reads as an IKE SA with no `child-sa` key.** RFC 7296 Section
2.21.2 keeps the IKE SA when the peer refuses the Child SA, so a session can hold
an established IKE SA and no Child SA until a CREATE_CHILD_SA creates one. For
such a session `Info()` sets `HasChild` to false and leaves every `Child*`, `TS*`
and `ESP*` field at its zero value. The snapshot still carries the peer name,
its configured remote and current local address, authentication mode, ESP group
lifetime and rekey count. `show vpn ipsec`
then lists the IKE SA with `state` `established` and every IKE field, and omits the
`child-sa` object, rather than printing zero SPIs that would read as an installed
pair. The absent key is the operator's signal that the IKE SA is up and protects
no traffic; the log line that names the refusal says how to fix it.

<!-- source: internal/component/ike/engine/reconcile.go -- PeerInfo, Info, Stop, StopGraceful -->
<!-- source: internal/component/ike/cmd/show_ipsec.go -- saToMap -->

**`show vpn ipsec` reports WHICH side of a NAT each end is on.** The payload
carries `nat-detected` beside `behind-nat` and `peer-behind-nat`, because RFC
7296 Section 2.23.1's transport-mode selector substitution is written per side
and an operator diagnosing a transport tunnel needs the fact `nat-detected`
hides. All three come straight off the SA and are booleans in the JSON.

**It also reports the selector addresses BEFORE that substitution.**
`original-tsi` and `original-tsr` are the pair the peer put on the wire, and
`child-sa.ts-local` and `child-sa.ts-remote` are the pair the kernel programs.
Behind a NAT the two differ, and the section requires the originals be kept, so
the payload is the operator's only reader of them. Both are text, and both are
null on an SA that read no transport-mode selector set, which is every
tunnel-mode SA. Null says the SA never held the fact; an empty string would read
as an address nobody holds.

**`child-sa` carries the installed transform and the three facts that size an
ESP packet.** `esp-encryption` and `esp-integrity` name the proposal the peer
accepted, not the first one configured. When that proposal no longer resolves
through the crypto registry (a Ze defect, since the child was keyed from it),
`esp-integrity` is absent and `esp-transform-error` carries the error text
instead, so no empty string reads as a negotiated transform. `mode` is `tunnel` or `transport` as
installed, `udp-encapsulation` is a boolean saying the SA receives ESP inside UDP
(RFC 3948), and `remote-address` is the endpoint the SA was installed on, which
behind a NAT differs from the peer's configured address. `remote-address` is null
only when the Child SA carries no parseable endpoint, which no install path
produces. The `mtu-negotiated-transform` interop scenario proves the transform
against strongSwan: ze offers two proposals, charon accepts the second, and the
payload names the second.

`PeerSession.Info` copies `ChildSA.ESN` into `PeerInfo.ChildESN`. `saToMap`
reports that boolean under `child-sa.esn` in `show vpn ipsec` (RFC 7296 Section
3.3.2). A peer with no installed Child SA omits `child-sa` and `child-sa.esn`.

<!-- source: internal/component/ike/engine/reconcile.go -- PeerInfo, PeerSession.Info -->
<!-- source: internal/component/ike/cmd/show_ipsec.go -- saToMap, selectorAddressText, installedAddressText -->

**Metrics and the health check live in the engine package.** They query engine
internal state, and the host metric registration pattern already does the same.

**Monitoring uses the event bus, not polling.** SA lifecycle events are already
emitted, so the monitor registers a streaming handler and subscribes.

**`String()` lives on the crypto ID types.** The show handler and the web page
would otherwise each carry a switch. The duplicate integrity-name helper in the
cipher file was deleted when `String()` landed.

<!-- source: internal/component/ike/crypto/transform.go -- EncryptionID.String, IntegrityID.String, DHGroupID.String -->

**`clear vpn ipsec sa all` and `clear vpn ipsec sa peer <name>` re-establish.** The bare `clear vpn ipsec sa` is refused, because it names no target and Ze never acts on every SA unless the operator types `all`. The terminate functions call a stored
reconcile closure, so clearing bounces the tunnel instead of requiring a config
reload.

**Tab after `clear vpn ipsec sa peer` offers live configured peer names, while
`show vpn ipsec` narrows through `| limit peer <name>`.**
`clear vpn ipsec sa peer <Tab>` offers the keys of `ActivePeers()`, every
configured peer whose session started, because `TerminatePeerSA` acts on a
session with or without an SA, and also answers after the leaf keyword `name`.
Bare `show vpn ipsec` lists the SAs of every active peer, and
`show vpn ipsec | limit <Tab>` completes its registered `peer` key from
`PipeFilter.Keys`. The pipe form is canonical. The dispatcher reads one word
after the command before the handler runs. `status` and `summary` run as their
views. Any other word is a peer name, judged by the `name` kind:
`show vpn ipsec site-b` runs as `show vpn ipsec | limit peer site-b`, and so
do `sa` and `peer`, which name no view. A peer named `status` or `summary` is
therefore reached only through `| limit peer`. Two or more words are refused,
naming `| limit peer` as the fix. A peer with no active SA is refused, and the
refusal names the peers that hold one.

<!-- source: internal/component/ike/cmd/complete_peer.go -- completeConfiguredPeers, atPeerNameSlot -->
<!-- source: internal/component/ike/cmd/show_ipsec.go -- handleShowVPNIPsec, showVPNIPsecPeerDetail, registerShowVPNIPsecSelector, activePeersWhy -->

**Metrics update on a 5-second ticker.** SA state changes such as establishment
and detection-driven teardown happen between config reloads, so update-on-change
would miss them.

**`rekey_total` is a gauge, not a counter.** The value is the cumulative count
held in engine memory and it resets when the engine restarts. A true counter
needs persistence.

**Byte counters come from the kernel, not from this layer.** The engine never
sees ESP payload, so a count kept here would report zero forever.
`readSADCounters` takes one `ObserveDataplane` observation, which carries engine
belief and the kernel SAD together, and indexes that SAD by SA identity. A
counter renders null, never zero, when the observation failed and when the
kernel holds no SA under that identity. `counters-known` is false only in the
first case. See
[`ipsec-dataplane-inspection.md`](ipsec-dataplane-inspection.md).

<!-- source: internal/component/ike/cmd/show_ipsec.go -- sadCounters, readSADCounters -->

**Two gauges report the kernel, and they publish nothing when it cannot be
read.** `ze_ipsec_dataplane_sa_count{if_id}` and `ze_ipsec_dataplane_drift{peer}`
sit beside the belief gauges above. `publishDataplaneGauges` takes one
`ObserveDataplane` observation for the pass and feeds both from it, and `Update`
calls it only when `ActiveTable()` is non-nil. An unreadable SAD, and an
observation the engine changed across, each delete every series and set none.
See
[`ipsec-dataplane-inspection.md`](ipsec-dataplane-inspection.md).

<!-- source: internal/component/ike/engine/metrics.go -- publishDataplaneGauges, setGaugeSeries -->

**`show vpn ipsec` lists a leased inner address under `virtual-ip`.** The key
is a list of address strings, one per family the IKE SA leased from its peer's
`virtual-ip-pool` (RFC 7296 Section 2.19), and it reads as an empty list, never
null, on an SA that holds no lease: holding none is a fact the engine knows.
`| json` carries the same list.

<!-- source: internal/component/ike/cmd/show_ipsec.go -- saToMap, virtualIPText -->
<!-- source: internal/component/ike/engine/cp.go -- VirtualIPs -->

**Virtual-IP pool utilization is runtime state, read from the running engine.**
A full remote-access pool refuses the next client with INTERNAL_ADDRESS_FAILURE
(RFC 7296 Section 3.15.4), and nothing on the operator's side says so until a
client complains. Two readers report it. The gauge
`ze_ipsec_virtual_ip_leases{pool}` is the count of leases live IKE SAs hold in
each pool, and a pool the configuration no longer carries loses its series. The
doctor check `ipsec-virtual-ip-pool` (code `doctor-ipsec-virtual-ip-pool`) warns
for each family of a pool at or above 90% held, naming the pool, the counts, and
the fix: widen `range` or `range6`, or bind some peers to another pool. Both read
the running SA table, as `ipsec-udp-encap` reads its socket state, because the
config tree holds no lease. With no engine running each reports nothing.

<!-- source: internal/component/ike/engine/doctor_virtual_ip.go -- virtualIPPoolUsage, checkIPsecVirtualIPPool -->
<!-- source: internal/component/ike/engine/metrics.go -- publishVirtualIPGauges -->
<!-- source: internal/core/eap/pool.go -- Registry.HeldIn -->

## Traps this code exists to avoid

**Importing the engine from a show handler registers the plugin everywhere.**
The show handler's import pulls the IKE plugin into every binary that imports
the show command package. The plugin inventory tests have to know that.

**Every writer of the active peer map must hold the mutex.** `reconcilePeers`
holds it around the map mutations. Any new accessor inherits that.

**The reconcile closure is a lifetime coupling.** The stored function captures
locals of the engine run loop, and the package-level terminate functions call
it. The pointer is cleared at shutdown so no stale reference survives.

**An RPC needs a YANG entry or the schema test fires.** The monitor RPC's entry
lives in the monitor command schema, not in the show command schema.

**The web page renders an HTMX table, it does not stream.** The server-sent
event broker in this project carries config-change notifications only. Live
table data uses the workbench table fragment with sub-path HTMX partials, the
same as the L2TP and BGP pages.

## ipsec-interface-address

`checkIPsecInterfaceAddress` (`doctor_interface_address.go`) warns once per peer
with `local-address auto` (including `respond` peers that omit `local-address`)
that the running engine holds back in `plan.waiting` because `vpn ipsec interface`
has no IPv4 address. The message states that the peer uses `local-address auto`,
names the peer, the interface, and the fixes. Initiating peers held in
`plan.held` because their `local-address` is unstated or unusable are not
reported here. Code `doctor-ipsec-interface-address`.

<!-- source: internal/component/ike/engine/doctor_interface_address.go -- checkIPsecInterfaceAddress -->
<!-- test: internal/component/ike/engine/local_address_test.go -- TestInterfaceWaitTextNamesAuto -->

## ipsec-unauthenticated-input

`checkIPsecUnauthenticatedInput` (`doctor_unauthenticated_input.go`) warns once per
peer whose handshake in progress dropped at least one IKE message that failed its
integrity check. `openProtected` drops such a message and keeps the handshake (RFC 7296
Section 2.4), so the tunnel only waits for the peer's genuine answer, and the drop is
logged at debug alone. The warning names the peer, the number of messages dropped and
the handshake state, and its fix is the command that shows the
`handshake-unauthenticated` series. Code `doctor-ipsec-unauthenticated-input`.

The count lives on the SA, not in a per-peer counter: `dropUnauthenticated` adds one to
`SA.unauthenticatedDrops` on every drop, in every role and state, and the check reads
it from the running SA table. Only a handshake state (`sa-init-sent`,
`sa-init-responded`, `auth-sent`, `auth-responded`, `eap-in-progress`) is reported,
and a peer that holds an established IKE SA is not reported at all. A handshake that
establishes, or a cycle that ends and builds a new SA, therefore clears the warning
with no reset, where the cumulative series would warn forever after one forgery. The
field is reached through `atomic.AddUint64` and `atomic.LoadUint64` because the doctor
reads it from another goroutine, and is a plain integer for the reason `hardExpiry`
gives: the twin-SA tests copy the struct.

<!-- source: internal/component/ike/engine/doctor_unauthenticated_input.go -- checkIPsecUnauthenticatedInput, unauthenticatedInputByPeer -->
<!-- source: internal/component/ike/engine/protected_input.go -- dropUnauthenticated -->
<!-- test: internal/component/ike/engine/doctor_unauthenticated_input_test.go TestDoctorReportsHandshakeReceivingUnprotectedMessages -->
<!-- test: internal/component/ike/engine/doctor_unauthenticated_input_test.go TestDoctorIsSilentOnceThePeerEstablished -->

`test/ipsec/ike-auth-unauthenticated-doctor.ci` proves it on a live handshake: a relay
damages every IKE_AUTH response and never forwards the genuine one, and the daemon's
`show doctor config <file> | json` names the waiting peer under this code.
<!-- test: test/ipsec/ike-auth-unauthenticated-doctor.ci -->

## ipsec-peer-malformed-message

`checkIPsecPeerMalformedMessage` (`doctor_peer_malformed.go`) warns once per peer whose
live IKE SA received messages whose integrity check verified and whose payloads do not
parse. `handleOwnedInbound` drops three kinds without an answer and keeps the SA: a
MOBIKE retransmission it would answer from its cache, an out-of-window INFORMATIONAL
response, and an in-window response (RFC 7296 Section 3.1 forbids answering a
response). Each drop logs a WARN line under code `doctor-ipsec-peer-malformed-message`
and adds one to `SA.peerMalformedMessages`, which the check reads from the running SA
table under the same atomic rule as the drop count above. A malformed in-window request
is not counted here: it draws INVALID_SYNTAX and ends the SA (`respondInnerParseError`).
The initiator's `handleAuthResponse` counts one more kind on the handshake SA: an
IKE_AUTH response of the RFC 4739 second exchange whose Padding, Pad Length or block
alignment is wrong. It keeps the SA and lets the retransmission of the second request
draw the answer again, and logs its WARN line under the same code. The same response
in the first exchange ends the handshake, so it logs under that code but is not
counted: the check would report a kept SA that is gone.

This is a separate problem class from `ipsec-unauthenticated-input`. Only the peer holds
the SA's keys and the integrity check covers every octet, so no path can have damaged
the message: the defect is in the peer's implementation. The warning names the peer and
the count, says the exchange each message carried was lost, and points at the peer's
own log and vendor. Its fix is `show vpn ipsec`. The count clears when the SA ends or
is rekeyed.

<!-- source: internal/component/ike/engine/doctor_peer_malformed.go -- checkIPsecPeerMalformedMessage, peerMalformedByPeer -->
<!-- source: internal/component/ike/engine/inbound.go -- handleOwnedInbound -->
<!-- source: internal/component/ike/engine/fsm.go -- handleAuthResponse -->
<!-- test: internal/component/ike/engine/doctor_peer_malformed_test.go TestDoctorReportsPeerSendingMalformedMessages -->
<!-- test: internal/component/ike/engine/doctor_peer_malformed_test.go TestDoctorIsSilentForAPeerWithNoMalformedMessage -->

`test/ipsec/ike-peer-malformed-doctor.ci` proves it on a live SA: a test peer completes a
real handshake with Ze, then sends one correctly sealed INFORMATIONAL response whose
payloads do not parse, and the daemon's doctor names that peer while the SA stays up.
<!-- test: test/ipsec/ike-peer-malformed-doctor.ci -->
