# L2TPv2 Wire Format

Ze implements L2TPv2 per [RFC 2661](../../../rfc/short/rfc2661.md).
Phase 1 delivers the wire layer: header parsing
and serialization, AVP iteration and serialization, challenge/response
computation, and hidden-AVP encryption. All code lives in
`internal/component/l2tp/`.

<!-- source: internal/component/l2tp/doc.go — package overview -->

## Package surface

| Area | File | Key symbols |
|------|------|-------------|
| Buffers | `pool.go` | `BufSize`, `GetBuf`, `PutBuf` |
| Errors | `errors.go` | `ErrShortBuffer`, `ErrUnsupportedVersion`, `ErrMalformedControl`, `ErrInvalidAVPLen`, `ErrHiddenLenMismatch` |
| Header | `header.go` | `MessageHeader`, `ControlHeaderLen`, `ParseMessageHeader`, `WriteControlHeader`, `WriteDataHeader` |
| AVP | `avp.go` | `AVPType` + catalog constants, `MessageType` + 14 message codes, `AVPFlags`, `AVPIterator`, `WriteAVP{Header,Bytes,Empty,Uint8,Uint16,Uint32,Uint64,String}`, `ReadAVPUint{8,16,32,64}` |
| Compound AVPs | `avp_compound.go` | `ResultCodeValue`, `Q931CauseValue`, `CallErrorsValue`, `ACCMValue`, `ProxyAuthenIDValue`, `ProtocolVersionValue` |
| Challenge/response | `auth.go` | `ChallengeResponse`, `VerifyChallengeResponse`, `ChapIDSCCRP`, `ChapIDSCCCN` |
| Hidden AVPs | `hidden.go` | `HiddenEncrypt`, `HiddenDecrypt` |

<!-- source: internal/component/l2tp/header.go — header parser -->
<!-- source: internal/component/l2tp/avp.go — AVP catalog and iterator -->

## Header layout

| Offset | Bytes | Field | Notes |
|--------|-------|-------|-------|
| 0 | 2 | Flags + Version | Control messages are `0xC802` (T=1,L=1,S=1,O=0,P=0,Ver=2) |
| 2 | 2 | Length | Present when L=1. Total message length in octets. |
| 2-4 | 2 | Tunnel ID | Offset shifts when L=0 |
| 4-6 | 2 | Session ID | |
| 6-8 | 2 | Ns | Present when S=1 |
| 8-10 | 2 | Nr | Present when S=1 |
| n | 2 | Offset Size | Present when O=1 |
| n+2 | Offset Size | Offset Pad | Uninitialized on send; skipped on receive |

Control headers are 12 octets. Data headers vary from 6 to 14+N octets,
depending on flags.

`ParseMessageHeader` returns a `MessageHeader` value carrying the decoded
flag bits and numeric fields, plus a `PayloadOff` offset into the input
slice where AVPs (or a PPP frame, for data messages) begin.

## AVP layout

| Offset | Bytes | Field | Notes |
|--------|-------|-------|-------|
| 0 | 2 | Flags + Length | M (bit 0), H (bit 1), Reserved (bits 2-5), Length (bits 6-15; 10 bits, 6-1023) |
| 2 | 2 | Vendor ID | 0 = IETF standard |
| 4 | 2 | Attribute Type | |
| 6 | Length-6 | Value | |

`AVPIterator` walks this stream without copying. `Next()` returns
`(vendorID, attrType, flags, value, ok)` where `value` is a subslice of the
iterator's input. On the first malformed AVP the iterator returns
`ok=false` and `Err()` reports the cause.

The reliable engine requires the first AVP to be the unhidden, eight-octet
Message Type AVP before dispatching a control message. An unknown Message
Type with M=1 clears the tunnel with StopCCN, Result Code 2 and Error Code 8.
With M=0, an unknown type is acknowledged but ignored. Malformed Message
Type AVPs clear the tunnel through the malformed-control path.
<!-- source: internal/component/l2tp/reliable.go -- makeRecvEntry -->
<!-- source: internal/component/l2tp/tunnel_fsm.go -- handleMessage -->

`Next()` sets `FlagUnrecognized` on an AVP with a reserved bit set (with
`FlagReserved`) and on an IETF AVP (Vendor ID 0) whose Attribute Type the
RFC 2661 catalog does not define: a type above 39, or type 20. Every parser
tests this flag. An unrecognized AVP with M=0 is skipped. With M=1 the message
is refused, and the scope of the message decides the teardown (RFC 2661
Section 4.1):

| Message | Unrecognized AVP with M=1 |
|---------|---------------------------|
| Session message (ICRQ, ICRP, ICCN, CDN, WEN, SLI and the others) | The session is cleared with CDN; the tunnel and every other session stay up |
| SCCRQ | StopCCN, Result Code 2, Error Code 8. A reserved bit set gives Error Code 3 |
| HELLO | StopCCN, Result Code 2, Error Code 8, and every session is cleared. Any other refused HELLO AVP gives Error Code 3 |
<!-- source: internal/component/l2tp/avp.go -- AVPIterator.Next, ietfAVPDefined -->
<!-- source: internal/component/l2tp/tunnel_fsm.go -- parseSCCRQ, handleHello, parseHello -->
<!-- source: internal/component/l2tp/session_fsm.go -- handleWEN, handleSLI, parseSingleAVPMessage -->

A WEN or SLI that is malformed in any other way (a missing Call Errors or ACCM
AVP, a wrong first AVP) is logged at warning level and ignored: the session
keeps the values it already holds. Only the unrecognized mandatory AVP ends it.

Other tunnel messages clear the control connection. A StopCCN that does not
parse still closes the tunnel and clears every session. An establishment
message received in a state that does not await it is in an improper sequence
(RFC 2661 Sections 7.1 and 7.2.1): Ze logs a warning, sends StopCCN with
Result Code 1, and clears every session.

| Message | States that clear the connection |
|---------|----------------------------------|
| SCCRQ | `wait-ctl-conn`, `established` |
| SCCRP | `idle`, `wait-ctl-conn`, `established` |
| SCCCN | `wait-ctl-reply`, `established` |

An SCCRP on an idle tunnel follows the RFC's idle row ("Send StopCCN"): the
tunnel sent no SCCRQ, so the StopCCN goes to the tunnel ID the SCCRP assigned.
A Tunnel ID has 16 bits and no secret, so it does not prove who sent a control
message. Three rules keep a sender that is not the peer away from a tunnel:

- A control message from an address other than the peer's is dropped (RFC 2661
  section 8.1). Ze follows the peer to another UDP port, for a NAT rebind, but only
  on the message the tunnel expects next.
- A message whose Nr acknowledges a message Ze never sent is discarded whole. Its
  Nr would otherwise drop every message in flight.
- A tunnel that is up never loses a tie break. The Tie Breaker chooses between
  tunnels that both ends request at the same time.
<!-- source: internal/component/l2tp/tunnel.go -- isPeerAddress, followPeer -->
<!-- source: internal/component/l2tp/reliable.go -- acknowledgesUnsent -->
<!-- source: internal/component/l2tp/reactor.go -- resolveTieBreakerLocked -->

An SCCRQ colliding with Ze's own in `wait-ctl-reply` is the tie-breaker case,
resolved by the reactor before dispatch. An SCCCN on an idle tunnel (the RFC
row says only "Clean up"), and any of the three on a closed one, is dropped
with a debug log. An SCCRP whose header names a tunnel ID Ze has not
allocated reaches no tunnel at all: the reactor drops it with a debug log
and sends no StopCCN.
<!-- source: internal/component/l2tp/tunnel_fsm.go -- handleStopCCN, closeOnPeerStopCCN, handleSCCCN, handleSCCRQ, clearImproperSequence -->
<!-- source: internal/component/l2tp/tunnel_initiator.go -- handleSCCRP -->

## Buffer discipline

All encoding helpers write into caller-provided buffers. No function in the
package allocates a `[]byte` on the hot path. Callers typically:

1. Get a 1500-byte buffer from `GetBuf`.
2. Reserve `ControlHeaderLen` bytes at the start, write AVPs from offset 12.
3. Write the header last via `WriteControlHeader` so the total length is known.
4. Send the filled slice, then `PutBuf` the pointer.

See `ai/rules/performance.md` for the mechanical rules this package
implements.

## Hidden AVP cipher (RFC 2661 Section 4.3)

The hidden-AVP value is encrypted as a stream of MD5 blocks keyed by the
shared secret and the per-message Random Vector. The first block's key
input includes the AVP Attribute Type, so two hidden AVPs with the same
Random Vector but different attribute types produce different key streams.

`HiddenEncrypt` and `HiddenDecrypt` take caller-provided scratch buffers.
The encoder prepends a 2-byte Original Length field before XOR-ing the
result with the keystream; the decoder reverses this and extracts the
original value by that length, so padding a sender adds is dropped.

### Receiving hidden AVPs

Every received control message passes through `revealHiddenAVPs` before its
parser runs: `handleMessage` calls it on each delivered message with the
tunnel's shared secret (`sharedSecret`: the remote's secret for a dialed
tunnel, else `l2tp shared-secret`), and the reactor calls it on a TunnelID=0
SCCRQ before `parseSCCRQ`. It rewrites each hidden AVP it can reveal as the
cleartext AVP (H clear, M kept, the original value), using the Random Vector
AVP most closely preceding it. A message with no hidden AVP is passed through
uncopied. The parsers therefore read a hidden Calling Number or Assigned
Tunnel ID exactly as a cleartext one.

An AVP it cannot reveal stays hidden, and its parser applies the RFC 2661
Section 7.1 M-bit rule through `skipHiddenAVP`. The message earns one warning
line, `hidden AVP left hidden`, naming the peer, how many AVPs stayed hidden,
the first one and its reason, and the fix, under the doctor code
`doctor-l2tp-hidden-avp-unrevealed`; the same line raises that event on the
report bus, at most once a minute per peer, so `ze doctor` reports it
(`reportHiddenLeft`). On a TunnelID=0 SCCRQ, which is
unauthenticated and may be spoofed, that line is written at most once per
second per source slot, with the slot hash and interval that bound the
StopCCN `answerRefusedSCCRQ` sends, in a table of its own.

An SCCRQ is revealed under the global `l2tp shared-secret`, even one from a
remote Ze dialed with a per-remote secret that wins the tie-break. The
answering tunnel that SCCRQ opens authenticates with the global secret as
well, and finding the dialed tunnel would cost a walk of every tunnel per
unauthenticated datagram. Such a remote's hidden SCCRQ AVPs are revealed only
when its secret equals the global one.

| Why it stays hidden | M=1 | M=0 |
|---------------------|-----|-----|
| No shared secret configured | Session message: CDN, the tunnel stays up. Tunnel message: StopCCN (an SCCRQ gets Result Code 2, Error Code 3) | Ignored, the message accepted |
| No non-empty Random Vector AVP precedes it | as above | as above |
| It is itself a Random Vector AVP (Section 4.4.1: never hidden) | as above | as above |
| Its hidden value is malformed (shorter than 2 octets, or an Original Length past its end, the usual sign of a wrong secret) | as above | as above |

The Message Type AVP is never revealed: the reliable engine refuses a hidden
one before any parser runs (see "AVP layout").
<!-- source: internal/component/l2tp/hidden.go -- revealHiddenAVPs, revealHiddenAVP -->
<!-- source: internal/component/l2tp/avp.go -- skipHiddenAVP -->
<!-- source: internal/component/l2tp/reactor.go -- revealSCCRQ -->
<!-- source: internal/component/l2tp/tunnel_fsm.go -- handleMessage -->

Ze hides one AVP on send: AVP 33 of a PAP realm call, after a Random Vector
(`iccn_proxy.go`). RFC 2661 makes hiding optional ("This AVP may be hidden"
on each hideable AVP), so every other AVP is sent in clear.

## Challenge/response (RFC 2661 Section 4.2)

`ChallengeResponse(chapID, secret, challenge)` computes
`MD5(chapID || secret || challenge)`. `chapID` is the Message Type of the
response-bearing message: 2 for SCCRP, 3 for SCCCN. Verification uses
`crypto/subtle.ConstantTimeCompare`.

## CLI

`ze l2tp decode` reads hex from stdin and emits JSON describing the parsed
header and AVPs. See `docs/guide/command-reference.md`.

<!-- source: internal/component/l2tp/cli/decode.go — decode subcommand -->

## Reliable delivery engine

Phase 2 (see `plan/learned/NNN-l2tp-2-reliable.md`) adds the reliable
delivery engine on top of the wire layer. The engine implements RFC 2661
Section 5.8 (Ns/Nr sequencing, exponential-backoff retransmission, duplicate
detection, post-teardown retention) and Appendix A (slow start / congestion
avoidance).

<!-- source: internal/component/l2tp/reliable.go — ReliableEngine type and public API -->

### Package surface (phase 2 additions)

| Area | File | Key symbols |
|------|------|-------------|
| Engine | `reliable.go` | `ReliableEngine`, `ReliableConfig`, `Classification`, `RecvEntry`, `ReceiveResult`, `TickResult`, `NewReliableEngine`, `Enqueue`, `OnReceive`, `UpdatePeerRWS`, `Tick`, `NextDeadline`, `NeedsZLB`, `BuildZLB`, `Close`, `Expired`, `ErrEngineClosed`, `ErrBodyTooLarge`, `ErrSendQueueFull`, `MaxSendQueueDepth` |
| Sequence | `reliable_seq.go` | `seqBefore`, `retentionDuration`, `DefaultRTimeout`, `DefaultRTimeoutCap`, `DefaultMaxRetransmit`, `DefaultPeerRcvWindow`, `DefaultRecvWindow`, `RecvWindowMax` |
| Congestion | `reliable_window.go` | internal `window` struct (CWND/SSTHRESH/fractional counter) |
| Reorder buffer | `reliable_reorder.go` | internal `reorderQueue` ring buffer |

<!-- source: internal/component/l2tp/reliable_seq.go — seqBefore and retention math -->

### Engine lifecycle

| Event | Engine action |
|-------|---------------|
| `NewReliableEngine(cfg)` | Allocates state. CWND=1, SSTHRESH=peerRWS, Ns=Nr=0, no deadlines. |
| `Enqueue(sid, body, now, priority)` | Returns the encoded packet when the window permits transmission. Otherwise queues the body without Ns, bounded by `sendQueueLimit`. `send` stamps Ns/Nr and records the packet for retransmission. `priority=true` prepends the message and bypasses the depth cap. |
| `OnReceive(hdr, payload, now)` | Classifies (InOrder/Duplicate/ReorderQueued/Discarded/ZLB/DataMessage). Advances peer_Nr from hdr.Nr, clears acked entries, grows CWND, drains send_queue. |
| `UpdatePeerRWS(size, now)` | Updates the peer's advertised window mid-tunnel. Drains send_queue if the cap grew. |
| `Tick(now)` | If now >= deadline and rtms_queue non-empty: rewrites Nr in each entry's bytes at offset 10-11, halves SSTHRESH, resets CWND to 1, doubles rtimeout up to cap. Returns TeardownRequired on max_retransmit exceeded. |
| `BuildZLB(buf, off)` | Writes a 12-byte header with Ns=nextSendSeq (unchanged) and Nr=nextRecvSeq. Clears needsZLB. |
| `Close(now)` | Transitions to closed; subsequent Enqueue returns ErrEngineClosed. OnReceive still classifies and BuildZLB still works during retention. |
| `Expired(now)` | Returns true once now is at least `retentionDuration(rtimeout, cap, maxRetransmit)` past closedAt. Default schedule yields 31s retention. |

<!-- source: internal/component/l2tp/reliable.go — ReliableEngine methods -->

### Classification

| Class | Trigger | Engine state change | ACK required |
|-------|---------|---------------------|--------------|
| `ClassDelivered` | hdr.Ns == nextRecvSeq | nextRecvSeq++, drains reorder queue | Yes (via needsZLB) |
| `ClassDuplicate` | seqBefore(hdr.Ns, nextRecvSeq) | None | Yes (RFC 2661 S5.8 MUST) |
| `ClassReorderQueued` | hdr.Ns > nextRecvSeq within window | Buffered in reorder queue | No (Nr did not advance) |
| `ClassDiscarded` | hdr.Ns > nextRecvSeq beyond window | None | No |
| `ClassZLB` | len(payload) == 0 | Nr processed | No (no ACK-of-ACK) |
| `ClassDataMessage` | hdr.IsControl == false | None (RFC 2661 trap 24.4: Nr reserved in data) | No |

### Concurrency

Engine is NOT safe for concurrent use. Phase 3's reactor owns one engine
per tunnel and serializes all method calls on its own goroutine. A
shared timer goroutine aggregates `NextDeadline()` values across tunnels
in a min-heap and calls `Tick(now)` on the owning tunnel when its
deadline expires. No locks are taken inside the engine.

### What an unfinished setup may hold

An SCCRQ needs no login and can carry any source address, so an unfinished setup
gives its place back soon:

- At `max-tunnels`, the oldest tunnel that a peer opened and never established is
  discarded for a new one, once it is 1 second old. A tunnel that came up is never
  discarded this way, and a closed one keeps its retention.
- One address may hold 256 tunnels that never came up, the closed ones included.
  At that bound its oldest one whose setup runs makes way in the same manner, because
  an SCCRQ can carry the address of a real peer.
- A setup that waits for the peer with nothing left to retransmit is cleared with a
  StopCCN 1 minute after it began, and a closed tunnel leaves at the end of its retention.
- An SCCRQ with a Challenge, when Ze has no shared secret, is refused with a StopCCN
  and makes no tunnel.
- A call that waits 2 minutes for its ICCN or OCCN ends with a CDN.
- L2TPv3 messages, which Ze does not speak, log one line a minute.

<!-- source: internal/component/l2tp/setup_limits.go -- trackHalfOpenLocked, sourceFullLocked, endStalledTunnelLocked, evictHalfOpenLocked, endStalledSetupsLocked, warnL2TPv3Due -->

### Memory ownership

| Buffer | Owned by | Lifetime |
|--------|----------|----------|
| `Enqueue`'s `body` | Caller before Enqueue; copied into engine's rtms_entry | Caller may reuse after Enqueue returns |
| `Enqueue`'s return (when window open) | Engine (same slice as rtms_entry bytes) | Valid until next engine method call that mutates rtms_queue |
| `Tick`'s return slice | Engine (slices of rtms_entry bytes) | Valid until next Tick |
| `OnReceive`'s `payload` | Caller | Engine reads during call; copies into reorder buffer only if queued |
| `RecvEntry.Payload` for in-order delivery | Caller's OnReceive buffer | Caller must process before next engine call |
| `RecvEntry.Payload` for gap-fill delivery | Engine's reorder buffer copy | Valid until next engine call |
| `BuildZLB`'s `buf` | Caller | Engine writes, does not retain |

<!-- source: internal/component/l2tp/reliable.go — ownership contract in godoc -->

## Control message priority

RFC 2661 does not define priority within the control channel. Ze implements
queue-level priority as an implementation choice: tunnel-scoped messages
(StopCCN, HELLO) pass `priority=true` to `Enqueue`, which prepends them to
the send queue so they transmit before queued session messages when the
congestion window reopens. Priority messages are also exempt from the
send queue limit, ensuring that a StopCCN can always be enqueued
even under heavy session churn.

The limit is `MaxSendQueueDepth` (256) plus two messages for each session: the
reply that sets a call up and the CDN that ends it. It uses the highest session
count since the queue was last empty. After a mass reconnect, a LAC sends its
ICRQs faster than it acknowledges the ICRPs, and a fixed limit left the calls
above it with no ICRP and no CDN. The number of sessions a tunnel can hold
bounds the limit, and calls that come and go while the peer acknowledges
nothing do not raise it.

`send()` assigns Ns only when a message leaves the send queue or is sent
immediately. `L2TPTunnel.Process` emits queued messages released by an ACK before
fresh responses from the same receive operation. The reactor transmits those
datagrams in that order.
<!-- source: internal/component/l2tp/reliable.go -- Enqueue, send, drainSendQueue -->
<!-- source: internal/component/l2tp/tunnel_fsm.go -- Process -->
<!-- source: internal/component/l2tp/reactor.go -- handle -->

## Data messages the kernel passes up

The kernel's PPPoL2TP session takes data messages. Linux passes one up to the
tunnel socket when that session does not exist yet, or when the UDP payload is
shorter than 14 octets. A LAC can send PPP immediately after its ICCN, and Ze
creates the kernel session after that ICCN, so the first case is ordinary: the
frame is the subscriber's first LCP Configure-Request. The reactor hands such a
frame to the session's PPP side through `ppp.FrameQueue`, before or after the PPP
session starts. It drops a frame from an address that is not the tunnel's peer,
and a frame for a session that is not established or that Ze relays. The queue
holds four frames and never blocks the reactor.
<!-- source: internal/component/l2tp/reactor.go -- handleDataMessage, pppFramesFor -->
<!-- source: internal/component/l2tp/ppp/frame_queue.go -- FrameQueue -->

## Data message P bit (RFC 2661 Section 3.1)

The L2TP header P bit (bit 7) marks data messages for preferential
treatment. Control messages MUST have P=0 (header is always `0xC802`).

Ze's wire layer parses and encodes the P bit correctly
(`ParseMessageHeader`, `WriteDataHeader`). However, session PPP traffic
(including PPP LCP Echo used for CQM monitoring) is encapsulated by the
Linux kernel's `l2tp_ppp` module, which does not expose P-bit control via
generic netlink attributes or PPPoL2TP socket options. Ze userspace cannot
set P=1 on kernel-encapsulated data messages.

<!-- source: internal/component/l2tp/header.go — flagP, WriteDataHeader -->
<!-- source: internal/component/l2tp/genl_linux.go — L2TP generic netlink attributes -->
