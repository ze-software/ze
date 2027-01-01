# Child SA and IKE SA rekey: the CREATE_CHILD_SA wire exchange

Rekey is a real exchange with the peer, not a local key roll. An earlier design
derived fresh keys and SPIs locally on soft-lifetime expiry and sent nothing.
The peer never learned the new keys, so any configured lifetime desynced a live
tunnel at the first rekey. Both local-roll functions were deleted when the wire
exchange landed.

## RFC obligations carried by this code

- RFC 7296 Section 1.3.2 and Section 1.3.3 define the CREATE_CHILD_SA exchange
  for Child SA rekey and IKE SA rekey.
- RFC 7296 Section 2.3 defines message-ID handling: a Window-1 request and
  response counter pair, a cached response for retransmission, and a reset of
  the counters when the IKE SA is rekeyed.

<!-- source: internal/component/ike/engine/msgid.go -- advanceMsgID, advanceExpectedMsgID, classifyInbound, cacheResponse -->
<!-- source: internal/component/ike/engine/rekey.go -- initiateChildRekey, applyChildRekeyResponse, initiateIKERekey -->

## Decisions

**One owner for post-establishment state.** Packets that arrive after
establishment are routed off the shared dispatch goroutine to the owning peer
session's inbound channel. The send is non-blocking, so one slow owner cannot
wedge the shared loop. `maintainSA` is then the sole owner of the SA, the child
SA and the message-ID state. The rejected alternative was to lock the lockless
`SA` and thread the peer session through `handleInbound`. A single owner removes
the whole race class and gives message-ID tracking, retransmission and collision
handling one home.

<!-- source: internal/component/ike/engine/register.go -- routeInbound, lookupPeerSession, dispatchInbound -->
<!-- source: internal/component/ike/engine/established.go -- runEstablished, maintainSA -->

**SK framing is generalized, not duplicated.** `buildEncryptedMessageEx` takes
the exchange type and the flags and parameterizes the existing AEAD and CBC
sealer. The IKE_AUTH callers keep a wrapper. Because every protected message
is sealed there, it is also where RFC 7296 Section 3.1 is kept on the sending
side: the Encrypted payload it writes is the only outer payload, and it refuses
an inner chain that holds an Encrypted payload (`errNestedSKBuild`) rather than
seal one. The receiving side of the same rule is `openProtected`
(`docs/architecture/ike/ipsec-14-responder.md`).

<!-- source: internal/component/ike/engine/auth.go -- buildEncryptedMessage, buildEncryptedMessageEx -->

**Make before break.** The new Child SA is installed before the old one is
removed. The initiator then deletes the old SA over an INFORMATIONAL exchange.
The responder keeps the old SA until the peer's Delete arrives.

MOBIKE migration also moves the superseded Child pair while it remains installed.
Each policy is judged alone, because a rekey can add selector pairs: one that both
pairs install moves once, and one that only the superseded pair has moves with it.
A Child rekey takes the current endpoint tuple and translated UDP port from the IKE SA, not from the original configuration. IKE rekey retains the first
SA's MOBIKE initiator role even when the new IKE header's initiator changes.
Promotion refreshes the path and reissues any pending return-routability check
under the new IKE SA rather than retaining an old-SA request identifier.

<!-- source: internal/component/ike/engine/mobike.go -- migrateMobikeChild -->
<!-- source: internal/component/ike/engine/rekey.go -- newRekeyedChild -->
<!-- source: internal/component/ike/engine/sa.go -- inheritSendPath -->

**A rekey owed by a rebind.** When the peer's endpoint moves after
establishment and a Child SA cannot be migrated to it (transport mode with the
address unchanged, a pair that does not encapsulate ESP in UDP, a dataplane with no
`TunnelMigrator`, a refused migration, a pending child), `rebindChildSAs`
sets `rebindRekeyOwed`. `serviceChildRekeyTrigger` raises a Child SA rekey on the
owner tick while that flag or the soft lifetime stands and no rekey is pending, so
a held request window, a TEMPORARY_FAILURE hold or a refusal hold defers the rekey
to a later tick and never drops it. The rekeyed child takes its encapsulation ports
from the IKE SA, and a tunnel-mode one its peer address too (`takePeerTunnelAddress`,
rather than `newRekeyedChild`'s copy of the retired pair's), which is what moves it. The flag clears when a rekeyed Child SA
installs, ze-initiated in `applyChildRekeyResponse`'s caller or peer-initiated
after `respondChildRekey`, and when `resolvePendingAfterOwnerLoop` promotes a
pending child. A flag left by an IKE SA that died costs the next IKE SA's Child SA
one rekey, which also clears it.

<!-- source: internal/component/ike/engine/established.go -- serviceChildRekeyTrigger, startChildRekey -->
<!-- source: internal/component/ike/engine/rebind.go -- rebindChildSAs -->
<!-- source: internal/component/ike/engine/create_child.go -- takePeerTunnelAddress -->
<!-- source: internal/component/ike/engine/fsm.go -- resolvePendingAfterOwnerLoop -->

**A Child rekey offers the Child SA's ESP group, not the IKE SA's original
group.** `initiateChildRekey` passes the retired child's group explicitly to
`buildChildSAPayloads`. The responder matches that child's selected proposal,
and the initiator validates the answer against the group it offered. Reading
the IKE SA's group at the request producer could offer AES while both the
child and the response validator require another negotiated cipher, causing
NO_PROPOSAL_CHOSEN at rekey.

**Child rekey follows the child's PFS setting.** With `pfs enable`, the request
offers the IKE SA's negotiated DH group and carries a fresh KE; without PFS it
offers no DH group. The initial IKE_AUTH child uses the IKE_SA_INIT nonces and
does not carry an additional KE, so its construction does not determine the
rekey's PFS policy.

<!-- source: internal/component/ike/engine/initiator.go -- buildChildSAPayloads -->
<!-- source: internal/component/ike/engine/rekey.go -- initiateChildRekey, childRekeyDHGroup, applyChildRekeyResponse -->

**Child SA creation and rekey preserve and re-negotiate ESN.**
`newRekeyedChild` inherits `old.ESN` from the retired Child SA. On every
`CREATE_CHILD_SA` exchange, `applyChildCreateResponse` and
`applyChildRekeyResponse` record the verified wire `acceptedOffer.ESPESN` on
`ChildSA.ESN`. As responder, `selectNewChildESP`, `respondNewChild`, and
`respondChildRekey` negotiate ESN through `matchOfferedESPWithESN`, answer one
transform through `espAnswerWire`, and set `ChildSA.ESN` from that result.

<!-- source: internal/component/ike/engine/rekey.go -- applyChildRekeyResponse, respondChildRekey, newRekeyedChild -->
<!-- source: internal/component/ike/engine/create_child.go -- selectNewChildESP, respondNewChild, applyChildCreateResponse -->
<!-- source: internal/component/ike/engine/esp_answer.go -- espAnswerWire -->

## Traps this code exists to avoid

**The message ID after the handshake.** The handshake sets the next message ID
to 1 for IKE_AUTH and does not advance it at establishment. The first rekey then
reuses ID 1, and a conforming peer rejects it. The counter is incremented when
the SA reaches `StateEstablished`, which is correct for PSK and for EAP, because
both pre-increment.

On the EAP path the increment sits on the success branch alone: `handleEAPResponse`
calls `advanceMsgID` only when the peer session reports `Done`, and any `Err`
takes the SA to `StateDead` instead. So an exchange the peer refuses at the last
packet, an EAP-TLS 1.3 one carrying no RFC 9190 Section 2.5 indication among
them, leaves the counter where it was and raises no rekey from a half-advanced
ID.

<!-- source: internal/component/ike/engine/fsm.go -- handleAuthResponse, handleEAPResponse -->

**Hard expiry against an in-flight rekey.** `newLifetimeState` sets the soft
lifetime to the hard lifetime minus `rekeyLead`. `rekeyLead` takes the larger of
two values. The first is `lifetimeJitter`, a random duration under 10% of the
lifetime. The second is the retransmit budget, `maxRetransmissions` multiplied by
`rekeyRetransmitTimeout` and capped at half the lifetime.

The jitter alone can return zero and put the trigger on the hard wall, so the
budget is the floor. A short lifetime therefore starts the rekey half a lifetime
before hard expiry, which is the gap that stops a rekey being killed on the tick
it starts.

The lead is the whole mechanism, because hard expiry itself is NOT gated on a
pending rekey. `maintainSA` tests `pendingRekey == nil` on the two soft-expiry
branches and on message-ID exhaustion, never on the two `hardExpired` branches.
RFC 7296 Section 2.8 is unconditional, so an in-flight rekey does not extend a
hard lifetime.

**Volume soft lead and unconditional hard volume expiry.** Child SA lifetimes
come from `newChildLifetimeState`. That helper tracks time (`lifetime`), byte
(`life-bytes`), and packet (`life-packets`) limits together, or volume alone
when `lifetime` is `0`. For each volume ceiling, `volumeSoftThreshold` places
the soft trigger 5% to 10% below the hard ceiling using `crypto/rand` and
`big.Int.SetUint64`. Using `big.Int.SetUint64` avoids signed `int64` wrap up to
`uint64` max.

The 5% floor leaves headroom for a make-before-break `CREATE_CHILD_SA` exchange
before hard expiry, while the 5%–10% spread desynchronizes peers. Whichever
soft limit (time, bytes, or packets) expires first raises
`serviceChildRekeyTrigger`. Whichever hard limit expires first causes
`hardExpiryReason` (`"time"`, `"bytes"`, or `"packets"`) to remove the Child SA
unconditionally, even with a rekey in flight. When peer counters drift out of
sync (RFC 4301 Section 4.4.2.1), `respondChildRekey` accepts the peer's rekey
and resets `childLT` to zero. Simultaneous collisions resolve by lowest nonce.

<!-- source: internal/component/ike/engine/rekey.go -- newLifetimeState, newChildLifetimeState, volumeSoftThreshold, softExpired, hardExpiryReason, rekeyLead, lifetimeJitter -->
<!-- source: internal/component/ike/engine/fsm.go -- maxRetransmissions -->
<!-- source: internal/component/ike/engine/established.go -- maintainSA, sampleChildVolume, rekeyRetransmitTimeout -->

**The wire answer against the installed policy.** RFC 7296 Section 2.9 makes the
TS payloads of a rekey response a statement about the SA that was installed: "TS
payloads specify the selection criteria for packets that will be forwarded over
the newly set up SA." `newRekeyedChild` installs the set THIS exchange
negotiated, which both roles hand it as `sa.NegotiatedPairs`, so the scope on the
wire and the scope in the kernel are one value rather than two that agree by
accident. It also takes that set's orientation from the exchange role: the end
that sent Ni is TSi.

`narrowChildSelectorsIn` keeps the two as one set on the responder. It answers the scope in use
while the peer's proposal covers it, and it refuses the exchange with
TS_UNACCEPTABLE when the narrowing does not cover that scope. Section 2.9.2
leaves no third answer: "The responder MUST NOT narrow down the Traffic Selectors
narrower than the scope currently in use", and Section 2.9 permits no answer
wider than the proposal. Before the refusal existed, a proposal that covered no
pair of the scope in use was answered with the intersection while the replacement
carried the retired pair's set. The peer then programmed one policy and Ze
programmed another, and traffic inside the difference was dropped at one end with
no notification.

<!-- source: internal/component/ike/engine/ts_narrow.go -- narrowChildSelectorsIn, coversFloor -->
<!-- source: internal/component/ike/engine/rekey.go -- respondChildRekey, newRekeyedChild -->

**The answer the INITIATOR reads.** The same Section 2.9 sentence binds the other
role, and it binds it harder: the responder narrowed, so only the response says
what the peer will forward. `applyChildRekeyResponse` refuses a rekey response
that carries no TSi or TSr, then hands the payloads, the rekey floor and the
retired Child SA's mode to `recordInitiatorSelectorsIn`, which refuses an answer wider than what ze proposed
and an answer that does not cover the scope in use. What it records is what
`newRekeyedChild` installs.

RFC 7296 Section 2.21.3 settles what ze sends when it refuses: nothing. "Because
sending such error messages as an INFORMATIONAL exchange might lead to further
errors that could cause loops, such errors SHOULD NOT be sent." The pending rekey
is dropped, both selector sets reach the log, and the SA in use keeps carrying
traffic. Before this path read the payloads at all, ze installed the retired
pair's scope whatever the peer answered. Measured against strongSwan 5.9.14:
charon programmed `10.1.0.0/24 === 10.2.0.0/25` while ze kept `10.2.0.0/24 <->
10.1.0.0/24`.

<!-- source: internal/component/ike/engine/rekey.go -- applyChildRekeyResponse -->
<!-- source: internal/component/ike/engine/ts_narrow.go -- recordInitiatorSelectorsIn, checkAnswerWithin -->

**A rekey across a NAT compares both sides in the SAME address space.** Both
producers substitute the transport-mode selector addresses before they compare
anything, on the roles RFC 7296 Section 2.23.1 gives each:
`narrowChildSelectorsIn` above the policy match, `recordInitiatorSelectorsIn` above
`checkAnswerWithin` and `coversFloor`. Both are gated on the mode the rekey's Child
SA installs, which `respondChildRekey` and `applyChildRekeyResponse` pass
explicitly, so a rekey after an IKE SA rekey substitutes exactly like one before
it. The floor is `old.Selectors`, which the
first exchange already recorded in substituted form, so the scope in use and the
new answer are stated in the same addresses.

Getting that order wrong refuses every rekey rather than one: a floor in
post-substitution addresses compared against a pre-substitution answer covers no
pair, and `coversFloor` reports the narrowing Section 2.9.2 forbids. The failure
appears one lifetime after the tunnel comes up, so no test of the initial exchange
sees it.

<!-- source: internal/component/ike/engine/ts_nat_substitute.go -- substituteResponderSelectors, substituteInitiatorSelectors -->

**A kernel with no XFRM.** `createFirstChildSA` tolerates an unsupported
dataplane. The rekey install must tolerate it too, or it tears down tunnels that
the first child was allowed to establish. `installChildTolerant` is that path.

<!-- source: internal/component/ike/engine/child.go -- installChildTolerant, isXFRMUnsupported -->

**Dead peer detection shares the owner loop with the rekey.** The probe is an
SK-protected INFORMATIONAL request with an empty inner chain, which RFC 7296
Section 1.4 requires. A response to Ze's own probe or Delete request matches no
pending rekey, so `classifyInbound` reports it as `inboundInvalid`. That arm of
`handleOwnedInbound` decrypts an INFORMATIONAL response, frees the request
window through `answerAuthenticatedResponse`, and hands its Message ID back to
`maintainSA`, which credits liveness only when `dpdState.matchesProbe` agrees.
A response that fails to decrypt frees nothing and credits nothing. The rekey's
own responses take the `inboundResponse` arm and never reach this one.

<!-- source: internal/component/ike/engine/inbound.go -- handleOwnedInbound -->
<!-- source: internal/component/ike/engine/dpd.go -- dpdState -->

**Each end keeps its own request counter.** RFC 7296 Section 2.2 gives an
endpoint two current Message IDs: the next one it uses for a request it starts,
and the next one it expects from the peer. The two are independent, so the
original responder's first self-initiated request carries id 0 whatever ids the
handshake spent. `finishResponderEstablish` took the peer's IKE_AUTH id as this
side's next request id, which numbered every exchange this side started where
the peer expected none. `classifyInbound` matches the expected id exactly, so
the peer answered nothing: no liveness probe, no Delete and no rekey ever
completed from a responder-role Ze.

<!-- source: internal/component/ike/engine/responder.go -- finishResponderEstablish -->
<!-- source: internal/component/ike/engine/msgid.go -- advanceMsgID, advanceExpectedMsgID, classifyInbound -->

## Proof

`test/interop-ipsec/scenarios/child-rekey` runs against strongSwan 5.9.14
with Ze as the connection initiator. strongSwan parses the REKEY_SA request,
installs the new Child SA, and receives the Delete for the old SA.

`test/interop-ipsec/scenarios/child-rekey-life-bytes` sets both `lifetime 3600`
and `life-bytes 131072` on Ze against strongSwan with volume limits disabled.
Bidirectional tunnel traffic advances Ze's Linux XFRM counters into the soft
band. Ze then starts a `CREATE_CHILD_SA` rekey long before time expiry.
strongSwan installs matching replacement SPIs and receives the old-SA Delete,
and tunnel traffic continues cleanly.
<!-- source: internal/le/interoplab/ipsec/lifevolume.go -- checkChildRekeyLifeBytes -->

`test/interop-ipsec/scenarios/responder-raises-child-rekey` runs the other
direction. strongSwan dials, so Ze is the original responder, and Ze's short ESP
lifetime makes Ze raise the CREATE_CHILD_SA. It is the only scenario where a
responder-role Ze speaks first, so it is what proves the two counters are
independent. With the old counter write restored, strongSwan parses no REKEY_SA
request at all.

`child-rekey` and `responder-raises-child-rekey` gate their dataplane assertions on XFRM being available, because a Docker host without XFRM or ESP still proves the control plane. `child-rekey-life-bytes` requires Linux XFRM counters because kernel byte counts drive the soft rekey threshold.

`test/ipsec/ipsec-child-rekey-xfrm.ci` reads the kernel directly, between two Ze
daemons on the real XFRM backend, with the exchange role crossed against the IKE
SA role. It compares the installed policy selectors across the whole
make-before-break window and fails when a rekey moves one.
