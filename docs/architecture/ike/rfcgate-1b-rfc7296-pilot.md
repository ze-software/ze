# Traffic-selector narrowing and transport-mode negotiation

Ze narrows IKEv2 traffic selectors from operator policy rather than accepting
whatever the peer proposes, and it negotiates transport mode as an explicit
notification. Both surfaces came out of the RFC 7296 extraction pilot, which
raised the enrolled requirement count for that RFC from 23 rows to 227.

## RFC obligations carried by this code

The requirement text below is quoted from `standards/rfc/short/rfc7296.md`. Do not
paraphrase these into prose: the gate reads the id, the level and the section.

- `[RFC7296-2.9-1] [MUST]` Responder may narrow traffic selectors but never
  widen; if narrowed result is empty, respond with TS_UNACCEPTABLE (Section 2.9)
- `[RFC7296-2.9-2] [MUST]` If the responder's policy allows it to accept the
  first selector of TSi and TSr, then the responder MUST narrow the Traffic
  Selectors to a subset that includes the initiator's first choices (Section 2.9)
- `[RFC7296-2.9.2-1] [MUST NOT]` Thus, the new SA MUST NOT have narrower
  selectors than the original (Section 2.9.2)
- `[RFC7296-2.9.2-2] [MUST NOT]` The responder MUST NOT narrow down the Traffic
  Selectors narrower than the scope currently in use (Section 2.9.2)

Three more MUSTs that the extraction found, and that no gate could have asked
for because no summary listed them:

- `[RFC7296-3.2-5] [MUST]` The Critical bit MUST be set to zero if the sender
  wants the recipient to skip this payload if it does not understand the payload
  type code in the Next Payload field of the previous payload (Section 3.2)
- `[RFC7296-3.2-6] [MUST]` The Critical bit MUST be set to one if the sender
  wants the recipient to reject this entire message if it does not understand
  the payload type (Section 3.2)
- `[RFC7296-1.3.3-2] [MUST]` The REKEY_SA notification MUST be included in a
  CREATE_CHILD_SA exchange if the purpose of the exchange is to replace an
  existing ESP or AH SA (Section 1.3.3)
- `[RFC7296-4-5] [MUST]` Every implementation MUST be capable of doing
  four-message IKE_SA_INIT and IKE_AUTH exchanges establishing two SAs (one for
  IKE, one for ESP or AH) (Section 4)

<!-- source: internal/component/ike/engine/ts_narrow.go -- narrowSelectors, narrowChildSelectorsIn, recordInitiatorSelectorsIn, checkAnswerWithin -->
<!-- source: internal/component/ike/ipsec/traffic_selector.go -- TrafficSelectorPolicy, ValidateTrafficSelectors, validatePeerSelectors -->

## Decisions

**Narrowing is an intersection against operator policy, with a floor.**
`narrowSelectors` intersects what the peer proposed with the configured policy
pairs. `floorWithinProposal` keeps the floor inside the proposal, which is how
Section 2.9.2 is honored on a rekey: the new SA cannot come out narrower than
the scope in use. A floor pair is kept only when one proposed combination covers
both its halves in prefix, port and protocol (`pairWithinAny`), so an any/any
scope in use is never answered to a TCP/80 proposal; that rekey is refused.

**The initiator checks the answer, it does not trust it.**
`recordInitiatorSelectorsIn` and `checkAnswerWithin` reject a response whose
selectors are wider than the proposal. `errTSWidened` is that refusal.

**The initiator INSTALLS the answer, on a rekey as well as on IKE_AUTH.**
Section 2.9 makes the response TS payloads the criteria for packets forwarded
over the new SA, so the answer is what the initiator programs.
`recordInitiatorSelectorsIn` therefore takes the same rekey FLOOR that
`narrowChildSelectorsIn` takes, and `coversFloor` refuses an answer below the
scope in use: Section 2.9.2 binds the new SA, so it binds the end that installs
one as much as the end that answers. `applyChildRekeyResponse`
(`internal/component/ike/engine/rekey.go`) passes that floor and hands the
recorded set to `newRekeyedChild`, which is the single place a replacement Child
SA takes its scope from. The floor is nil on IKE_AUTH, where no scope is in use
yet.

<!-- source: internal/component/ike/engine/rekey.go -- applyChildRekeyResponse, respondChildRekey, newRekeyedChild -->
<!-- source: internal/component/ike/engine/ts_narrow.go -- coversFloor, floorWithinProposal -->

RFC 7296 Section 2.21.3 decides what the initiator sends when it refuses:
nothing. "Because sending such error messages as an INFORMATIONAL exchange might
lead to further errors that could cause loops, such errors SHOULD NOT be sent."
The rekey is abandoned, both selector sets are logged, and the SA in use stays.

**A selector the dataplane cannot program is refused at config time.** The
config parser validates the port form and the single-host constraint, so an
unprogrammable policy is a config error rather than a runtime surprise.

Specific transport ports are defined for TCP (6), UDP (17), DCCP (33), SCTP
(132) and UDP-Lite (136). DCCP-specific ports are refused because Linux XFRM
does not include them in its flow selector; DCCP with `port any` remains usable.
Protocols without defined ports, including GRE and ESP, require `port any`.
The responder validates this before narrowing against configured policy, and
the initiator refuses an invalid answer. The final encoder also refuses invalid
protocol/port combinations.

For ICMP, the configured port is the IKE value, with type in the high octet and
code in the low octet. For Mobility Header protocol 135, it is the MH Type in
the high octet with a zero low octet: Type 5 has wire value 1280. That encoding
is valid, but constrained MH is refused by configuration, negotiation and Child
installation. Linux 7.3 does not fill the received MH Type in its selector flow;
the guest packet probe delivered ANY Types 5/7 on both IN and FWD, while an exact
Type 5 policy dropped matching Type 5. ANY MH remains usable. The wanted exact
classifier is owned by `plan/post-release/kernel/spec-xfrm-ipv6-mh-selector.md`.
VPP refuses constrained MH and UDP-Lite selectors because its SPD compares
ports only for TCP, UDP and SCTP.

<!-- source: internal/component/ike/ipsec/traffic_selector.go -- checkPortProgrammable, checkSingleHost, parsePortSelector -->
<!-- source: internal/component/ike/engine/ts_narrow.go -- programmablePair, programmableSelector -->

**Transport mode is an explicit notification, decided per role.** The initiator
sends USE_TRANSPORT_MODE when the peer's child mode asks for it, and records
whether the responder echoed it. The responder decides from its own config.
A mismatch deletes the SA rather than installing the wrong mode.

<!-- source: internal/component/ike/engine/transport_mode.go -- wantsTransportMode, decideResponderTransportMode, adoptAuthResponseNegotiation, recordInitiatorTransportMode -->

**A transport-mode selector behind a NAT is SUBSTITUTED before it is used.** RFC
7296 Section 2.23.1 gives four rules, two for each role, and each one replaces a
selector address with an address the local node OBSERVED. On the responder the
TSi address becomes the address the peer's datagrams arrive from when the peer is
behind a NAT, and the TSr address becomes this node's own address when this node
is. On the initiator the two are mirrored, so the answer comes back into this
node's address space before anything reads it.

The substitution runs inside `narrowChildSelectorsIn` and
`recordInitiatorSelectorsIn`, which are the single entry points of their roles.
`narrowChildSelectors` and `recordInitiatorSelectors` are their IKE_AUTH forms,
passing the IKE_AUTH decision (`decidedChildMode`): `responder.go` and
`responder_eap.go` call the first, `adoptAuthResponseNegotiation` the second.
Placing it at each of the seven call sites would reintroduce the drift those
functions exist to prevent, and the EAP responder path is the one that gets
forgotten.

Two properties bound it:

- **The gate is transport mode AND a NAT verdict.** Transport mode is the mode the
  Child SA of the exchange in hand installs, which each exchange computes once and
  passes as an argument: the IKE_AUTH decision, the new-child decision
  (`decideResponderTransportMode`, `recordInitiatorTransportMode`), and for a Child
  SA rekey transport only when the request carries USE_TRANSPORT_MODE and the
  retired Child SA runs transport (`respondChildRekey`), or the retired Child SA's
  mode on Ze's own rekey (`applyChildRekeyResponse`). No IKE SA flag is read, so a
  Child SA rekey after an IKE SA rekey is judged exactly like one before it;
  `real-nat-transport-rekey-after-ike-rekey` proves it against strongSwan behind a
  real NAT, with Ze responding. `real-nat-transport-ze-initiator-rekey-after-ike-rekey`
  runs the initiator half and proves only that it works over a real NAT: strongSwan's
  answer already names Ze's own addresses, so it passes with the fix broken, and the
  discriminating proof is
  `TestTransportChildRekeyAfterIKERekeySubstitutesBehindNAT/ze_rekeys` at the rekey
  producers and `TestTransportChildRekeyAfterIKERekeyThroughSession/ze_rekeys` through
  the session entry point. The
  single-address filter and the one-pair refusal share that gate. A transport
  request the responder declines (a pool-bound peer, or an operator who configured
  tunnel) narrows the real selectors, which is the tunnel-mode outcome Section
  2.23.1 names. A tunnel-mode exchange and a NAT-free path both take the identity
  path.
- **The address is one this node observed, never one the peer asserted.**
  `observedLocalAddress` reads the configured local address, which is what the IKE
  sockets bind. `observedRemoteAddress` reads `sa.peerEndpoint`, whose only writer
  is `adoptAuthenticatedEndpoint`, called after a decrypt and a Message ID window
  check. So the ceiling `checkAnswerWithin` enforces is unchanged, and a responder
  that answers an address neither observed address covers is still refused with
  `errTSWidened`.

`NATDetected` answers "is there a NAT", and both detection branches set it. The
rules above need "which side", so the SA carries `BehindNAT` and `PeerBehindNAT`
separately, written at all four NAT_DETECTION branches and carried across an IKE
SA rekey. `show vpn ipsec` reports both beside `nat-detected`.

The originals are stored before the substitution, on both roles, in
`OriginalTSiAddr` and `OriginalTSrAddr`. Section 2.23.1 requires them for the
[UDPENCAPS] "real source and destination address" and for the TCP/UDP checksum
fixup. Ze installs no `XfrmStateEncap.OriginalAddress` from them today. Linux
skips the check of the inner checksum in transport mode and leaves the field as
it came, which RFC 3948 Section 3.1.2 allows for TCP and not for UDP: the UDP half
of RFC3948-3.1.2-1 is a gap (LL-XFRM-ESPINUDP-UDP-CHECKSUM,
`docs/architecture/linux-limitations.md`).

The proof is `real-nat-transport-ze-initiator` and `real-nat-transport-ze-responder`,
which run against strongSwan across a netfilter box that really rewrites both
addresses, with `real-nat-tunnel-control` as the control. The two older NAT-T
scenarios cannot prove this: they reach the UDP-encapsulated path through
strongSwan's `encap = yes`, which fakes the NAT_DETECTION hash with no middlebox
present, so the pre-NAT address and the observed address are equal and every
substitution is the identity.

<!-- source: internal/component/ike/engine/ts_nat_substitute.go -- substituteResponderSelectors, substituteInitiatorSelectors, observedLocalAddress, observedRemoteAddress -->
<!-- source: internal/component/ike/engine/sa.go -- BehindNAT, PeerBehindNAT, OriginalTSiAddr, OriginalTSrAddr -->

**A leased virtual IP narrows the peer's proposed TSi, after the NAT
substitution and before the policy match.** For a responder SA that holds a
lease from a remote-access pool, `substituteVirtualIP` narrows each proposed
initiator selector that contains a leased host address to that host, inside
`narrowChildSelectorsIn`, so every caller of that entry point gets it: the direct
and EAP IKE_AUTH (through its `narrowChildSelectors` wrapper), the childless path,
and a CREATE_CHILD_SA or Child SA rekey the peer starts. The SPD match then judges the lease, and the narrowed TSi names it.
Two peers that request the same address therefore get two distinct remote
selectors, which prevents the duplicate inner address RFC 3948 Section 5.1 warns
of. A Child SA request Ze starts on that IKE SA, a new one or a rekey, proposes
the lease host as the peer's side (`proposeLeasedChildTSPayloads`), and
`answerNamesOnlyLeases`, called from `recordInitiatorSelectorsIn`, refuses an
answer whose peer side is anything but a lease host, whatever ceiling was
recorded. A proposed selector
that does not contain the lease of its family (read from the mask length, so an
IPv4-mapped IPv6 range is IPv6) is dropped, because RFC 7296 Section 2.9 lets
the answer be only "some subset of the initiator's proposal". A pool-bound SA
that holds no lease, or whose proposal contains none of its leases, is refused
with TS_UNACCEPTABLE rather than answered outside the proposal. The
selectors of a peer bound to no pool are not substituted. They, and a
pool-bound peer's lease, then pass the cross-peer inner-selector guard
(`dropForeignInnerOverlaps`, RFC 3948 Section 5.1): a tunnel-mode pair one
packet could match together with a live pair of another peer is dropped, the
remaining pairs keep their order, so the initiator's first choice still leads
when it is free, and an answer with no pair left is TS_UNACCEPTABLE. An overlap
between two remote selectors the operator configured, each negotiated whole,
is kept only when the two peers' `policy-priority` values differ and so order
them; at one value the second is refused.

<!-- source: internal/component/ike/engine/cp.go -- substituteVirtualIP -->
<!-- source: internal/component/ike/engine/inner_selectors.go -- dropForeignInnerOverlaps -->
<!-- source: internal/component/ike/engine/ts_narrow.go -- narrowChildSelectorsIn -->

## Traps this code exists to avoid

**Ze ships fail-closed on EAP-TLS over TLS 1.2 without RFC 7627.** A build-wide
`go:debug tlsunsafeekm=1` directive weakened the export rule for every user to
suit one peer version. It was removed. The lab then opted in per scenario, until
Go 1.27 removed the setting from the toolchain: a removed key carrying its old
value is a fatal error raised before `main()`, so the opt-in stopped the daemon
instead of starting a session. Nothing opts in now, and there is no replacement.
Ze reports the refusal instead, naming the peer, the negotiated version, RFC 7627
and what an operator can change (`eapTLS12ExportRefused`).

**A green test suite can be measuring nothing.** Three findings from the pilot
are worth carrying:

| Shape | What was green | The tell |
|-------|----------------|----------|
| An interop check that swallows its own assertion | two `check.py` files wrapped the ESP assertion in a bare `except`, one calling the pass logger from the handler | remove the swallow and the scenario reds |
| A carrier green for an unrelated reason | `test/ipsec/ipsec-child-rekey.ci` passed while the rekey was broken, because it sets the dataplane to `noop` | the assertion never reaches the code the test names |
| A test asserting a call happened, not what reached the wire | five review rounds, two of which found the previous round's fixes inoperative | mutate the producer; a reviewer that only reads does not find this |

**Five defects were invisible to same-implementation testing.** A bare OID where
RFC 7427 wants an `AlgorithmIdentifier` SEQUENCE, which Ze's own verifier
accepts. RFC 2759's one-octet Success Response, of which Ze demanded four. A
discarded EAP-TLS closing flight. An MSK derived as `sha256(TLSUnique)`, which
no other implementation computes. A client certificate with no subjectAltName.
EAP-TLS had never once interoperated while its suite was green. A self-test
suite cannot find a defect that both ends share.

<!-- source: internal/component/ike/engine/auth_signature_scheme.go -- algorithmIdentifierRSA, algorithmIdentifierEC, selectSignatureAlgorithm -->

## Related

- `standards/rfc/short/rfc7296.md` carries the full requirement checklist.
- `standards/rfc/extraction/rfc7296.json` carries the extraction sign-off.
- `docs/features/rfc-status.md` carries the public support claim.
