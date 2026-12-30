# PPPoE client interface kind

The client half of PPPoE, for the customer-premises case: dial an access
concentrator over a physical Ethernet interface, negotiate LCP, authentication
and IPCP (and IPv6CP when `ipv6 enabled` is true), and present the resulting PPP session as a routable interface with
server-assigned addresses.

<!-- source: internal/component/iface/pppoe_client.go -- PPPoEClient, PPPoEClientConfig, PPPoEDialer, reconcilePPPoEClients -->
<!-- source: internal/component/l2tp/pppoeclient/dialer.go -- Dialer.Dial, waitForPADO, waitForPADS -->
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateSession, negotiateLCP, negotiateIPCP -->
<!-- source: internal/component/l2tp/pppoeclient/network_phase.go -- keepaliveLoop -->
<!-- source: internal/component/l2tp/pppoeclient/auth.go -- client-mode authentication helpers -->

## RFC obligations carried by this code

RFC 2516 Section 5.3 requires the PADR to echo the Relay-Session-Id tag when one
was present in the PADO. It matters only where a relay agent is in the path, and
it is a MUST regardless.

## Decisions

**A separate package, because of an import cycle.** The pppoe package imports
the iface package for the backend lookup, so iface cannot import pppoe. The
`PPPoEDialer` interface is defined in iface and implemented in the pppoeclient
package, which imports both pppoe for the wire format and ppp for the state
machine and the kernel setup. Registration is an `init()` plus a blank import in
the hub.

**One negotiator answers a peer, whichever role ze is in.** `negotiateLCP`
calls `ppp.NegotiatePeerOptions`, the same function the LNS side calls, rather
than acknowledging every Configure-Request it can parse. That is a conformance
obligation and not a tidiness one: RFC 1661 Section 5.3 requires a
Configure-Nak when "every instance of the received Configuration Options is
recognizable, but some values are not acceptable", and Section 6.4 says a
Magic-Number of zero "MUST always be Nak'd, if it is not Rejected outright".
Two negotiators meant ze Nak'd that peer as an LNS and Acked it as a client.
Section 5.4 decides which answer wins when both apply: a reply is a
Configure-Reject or a Configure-Nak, never both.

The client retains its last transmitted Configure-Request and validates
Configure-Ack, Configure-Nak and Configure-Reject against it through
`ppp.ValidateLCPReply`. A stale Identifier or changed Ack/Reject options cannot
advance LCP. A valid reply changes the next request's Identifier, while an
unanswered timeout retransmits the same packet. The Restart timer (three
seconds by default) restarts on every Configure-Request sent, and the
Max-Configure Restart counter counts them (ten by default). A valid Ack in
Req-Sent, or a valid Nak or Reject in Req-Sent or Ack-Sent, renews that budget. When the timer expires
with no request left, LCP ends with an LCP timeout. The `lcp restart-timer`
and `lcp max-configure` leaves configure these values. A separate deadline,
twice the configured timer times Max-Configure, ends a negotiation that never
converges. The default is 60 seconds. The client adopts MRU Naks within
the receive bounds and redraws a nonzero Magic-Number after a Magic Nak. Rejected
options remain absent even if a later Nak suggests them again. The final
negotiated Magic-Number is passed to the authentication and keepalive phases.
Duplicate Acks and matching Naks or Rejects received in Ack-Rcvd trigger a fresh
request. A replacement peer request that draws a refusal cancels the peer's
earlier acceptance, so both directions must agree before LCP opens. Echo requests
receive no reply during negotiation.

The client also bounds the Configure-Naks it sends with `lcp max-failure`
(default five, range 1..255). Only a successfully written Nak spends this
budget. A successfully written Configure-Ack renews it. Further unacceptable
peer-requested options receive Configure-Reject with the original option
instance and bytes.
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateLCP -->
<!-- source: internal/component/iface/pppoe_client_timing.go -- parsePPPoEClientTiming -->

The shared PPP converter preserves first-instance
negotiation and malformed-option handling. A permitted earlier duplicate stays
permitted. The client's unsupported authentication-method Nak follows
the same limit. This setting uses the existing immutable session snapshot.
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateLCP -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- LCPRejectNakOptions -->
<!-- source: internal/component/iface/pppoe_client_timing.go -- parsePPPoEClientTiming -->

IPCP retains and correlates its request in the same way. Its Nak values use the
IPCP option parser rather than LCP's option widths. A timeout retransmits the
outstanding request unchanged; a valid Nak changes its Identifier and proposed
address. Unsupported peer options receive a verbatim Configure-Reject, and a
replacement proposal must be accepted before the client publishes its addresses.
Failed or short request and Ack writes abort negotiation. The client requires
usable local and peer IPv4 addresses before connecting the PPP unit.
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateIPCP, sendLCPAck, writeClientPacket -->

The request carries IP-Address, Primary-DNS-Address (129) and
Secondary-DNS-Address (131), each 0.0.0.0 and in that order (RFC 1877
Sections 1.1 and 1.3), written by `ppp.WriteIPCPOptions` into the outstanding
request buffer. A Nak's DNS value is adopted only when it is a unicast address,
so a Nak of 0.0.0.0 records nothing and the request keeps asking until the IPCP
timeout. A Configure-Reject of a DNS option removes it from every later request
of that negotiation (RFC 1661 Section 5.4), so an access concentrator with no
DNS to offer (accel-ppp without `[dns]` Rejects both) still brings the session
up; a Reject of IP-Address still ends it. On Ack the request's DNS values are
the learned servers, carried in `iface.PPPoESession` and in every change record
after a renegotiation.

`runSession` hands the learned servers, primary first, to the process
resolv.conf writer (`system.Resolvers`) as a lease keyed by the client's
configured name (`iface.PPPoEResolverSource`), replaces the lease when a
renegotiation changes only the servers, and withdraws it when the session
ends. Leases order by the rank their producer registered
(`system.RegisterResolverOrigin`): DHCPv4 100, DHCPv6 200, PPP 300, so PPP
servers list after DHCP ones, and a static `system name-server` still replaces
them all. `show interface pppoe-client` answers each client's state and its
`dns-servers` from the iface plugin's process (`iface.PPPoEClientCommand`).
Whether the LAN `dns-resolver` should also forward to learned servers is an
open owner decision: today it forwards only to its configured servers.
<!-- source: internal/component/l2tp/pppoeclient/session.go -- ipcpInitialRequest, adoptNakDNS, learnedDNS, sendIPCPRequest -->
<!-- source: internal/component/iface/pppoe_client.go -- runSession, leaseDNS, pppoeDNSServers, PPPoEResolverSource -->
<!-- source: internal/component/iface/pppoe_client_command.go -- PPPoEClientCommand, pppoeClientAnswer -->

**Client-mode PPP drives the FSM directly, it does not extend the PPP driver.**
The existing driver is server oriented: it sends the authentication challenge,
assigns addresses from a pool, and uses external authentication and address
event channels. Client mode reverses all of that. Adding client branches to
every server-side handler would put the L2TP and BNG path at risk, so the client
calls the ppp package's exported pure functions instead.

**One receive worker for the whole session lifetime.** Before `Dial` starts
`frameReader`, the shared `kernel.NewClientSession` consumes the original channel
and unit files. Its preparation sets both original files nonblocking. Each
requested read attempts the channel first. If the channel has no packet, the
reader attempts the unit only after IPCP opens and both `Connect` and
`SetReceiveMRU` succeed. The consumer dispatches each packet before requesting
another. Linux then queues IPCP on the unit, not the channel (`ppp_input` and
`ppp_receive_nonmp_frame`, `drivers/net/ppp/ppp_generic.c`).
<!-- source: internal/component/l2tp/pppoeclient/receive.go -- frameReader, next, run -->
<!-- source: internal/component/l2tp/pppoeclient/receive_linux.go -- readPacket -->
<!-- source: internal/component/l2tp/ppp/kernel/client.go -- NewClientSession, Connect, SetReceiveMRU -->
<!-- source: internal/component/l2tp/ppp/kernel/client_linux.go -- prepareOriginalClientPair -->
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateSession -->

In the network phase, while LCP is Opened (in `runIPCP` and `keepaliveLoop`),
any unsupported PPP protocol (such as CCP, an unknown protocol, or IPv6CP and
IPv6 when `ipv6 enabled` is false) is answered with an LCP Protocol-Reject
(`sendProtocolReject`, RFC 1661 Section 5.7) carrying a monotonically advancing
LCP Identifier, the two-octet Rejected-Protocol, and the Rejected-Information
truncated to the reply limit described below. Supported
protocols (LCP, PAP, CHAP, IPCP, IPv4, and IPv6CP/IPv6 when `ipv6 enabled` is
true) are never Protocol-Rejected; supported network-layer packets received
while their NCP is not Opened are silently discarded (RFC 1661 Section 3.6).

LCP packets received once LCP is Opened get one treatment in authentication,
IPCP and the network phase (`openedLCP`):

- An unknown LCP Code, meaning 0 or above 11, draws a Code-Reject (RFC 1661
  Section 5.6) with the next LCP Identifier, cut to the reply limit. LCP
  negotiation sends it too. It correlates replies with the Identifier inside the
  outstanding Configure-Request, because the Code-Reject has advanced the
  session's sequence.
- An Echo packet MUST carry the Magic-Number the peer negotiated, or zero when
  it negotiated none (Section 6.4). Any other is dropped and reported, and the
  report says when the number is Ze's own, which means a looped link. An
  Echo-Request is then not answered, and an Echo-Reply does not clear the
  failure count, so a looped link ends as a dead one does. Each LCP restart
  replaces the peer's number with the one it negotiates. An Echo-Reply read
  during an IPCP renegotiation clears the failure count too.
- An Echo-Reply is cut to the reply limit (Section 5).
- A Code-Reject of Echo-Request stops the keepalive and its failure count, and
  a Code-Reject of Echo-Reply stops the replies (Section 4.3), both for the
  rest of the session. With the keepalive stopped, only a PADT or a transport
  failure reports a dead access concentrator, and Ze warns about that once.
- A Code-Reject of Codes 1 to 8, or a Protocol-Reject of LCP, is fatal (Section
  4.3, RXJ-). The client stops IPv4 and IPv6, sends one Terminate-Request, and
  ends the session with an error that names what was rejected. It does not wait
  for the Terminate-Ack. `ppp.LCPFatalReject` makes this judgment for both PPP
  roles. During LCP negotiation a fatal Code-Reject ends the attempt with no
  Terminate-Request, and a Protocol-Reject is ignored (Section 5.7).
- A Configure-Ack, Configure-Nak, Configure-Reject or Terminate-Ack changes
  nothing. Section 4.1 has LCP negotiate again there, and this client restarts
  LCP only on the peer's Configure-Request.
<!-- source: internal/component/l2tp/pppoeclient/lcp_opened.go -- openedLCP, receive, rejectCode, answerEcho, magicIsPeers, stopRejectedCode, lcpFatalReject, terminate -->
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateLCP, runClientAuth, runIPCP, sendCodeReject -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- LCPFatalReject, TransmitMRU -->

The reply limit is `ppp.TransmitMRU`: the smaller of the peer's MRU, 1500 when
it negotiated none, and the client's own MTU. A Protocol-Reject follows it too.
A Configure-Ack, Configure-Nak or Configure-Reject of LCP, IPCP or IPv6CP
cannot be cut, so one above the limit is not sent, and Ze logs it. The request
was not acknowledged, so a negotiation in Ack-Sent returns to Req-Sent (Section
4.1, RCR-) and opens only on a later request that fits. Every other state stays:
an Opened IPCP or IPv6CP stays Opened. LCP is the exception, because its
Configure-Request restarts LCP before the reply is measured.

The limit binds the authentication too. A PAP Authenticate-Request or a CHAP
Response above it ends the attempt before any authentication packet is sent,
with an error that names the size, the limit and the command that changes the
setting (`credentialsTooLong`). PAP adds a limit of its own: the length of the
username and of the password is one octet each (RFC 1334 Section 2.2.1), so
neither can be longer than 255 octets. The YANG leaves allow 255 characters, and
a character outside ASCII takes two to four octets, so the check runs when LCP
has selected PAP (`papValueTooLong`). CHAP sends no such length.
<!-- source: internal/component/l2tp/pppoeclient/session.go -- credentialsTooLong -->
<!-- source: internal/component/l2tp/pppoeclient/auth.go -- papValueTooLong, buildPAPAuthRequest -->
<!-- source: internal/component/l2tp/pppoeclient/lcp_opened.go -- replyWithheld -->
<!-- source: internal/component/l2tp/pppoeclient/ipcp_independent.go -- ipcpReplyWithheld -->
<!-- source: internal/component/l2tp/pppoeclient/ipv6cp_client.go -- requestReplyWithheld -->

A Protocol-Reject of an NCP stops only that NCP (`protocolRejected`, Section
5.7). A rejected IPCP goes to Stopped with no further IPCP packet: IPv4 is
discarded and withdrawn, and IPv6CP keeps running. The access concentrator's
own IPCP Configure-Request starts it again. Before IPCP first opens, and during
an LCP restart, a Protocol-Reject of IPCP ends the session even when IPv6CP
runs, because a session is not admitted without an IPv4 address
(`newNegotiatedSession`). During authentication, a Protocol-Reject of the
protocol in use, PAP or CHAP, ends the attempt with an error that names it.
<!-- source: internal/component/l2tp/pppoeclient/ipcp_independent.go -- protocolRejected -->
<!-- source: internal/component/l2tp/pppoeclient/session.go -- authProtocolRejected -->
<!-- source: internal/component/l2tp/pppoeclient/connected_session.go -- newNegotiatedSession -->

An LCP Terminate-Request is answered with a Terminate-Ack, and the client then
waits one `lcp restart-timer` before it disconnects (`acknowledgeTerminate`,
Section 3.7). In the network phase and during an LCP restart, IPv4 and IPv6 are
discarded before the Ack, and the IPv4 addresses, default route and DNS servers
and the IPv6 link-local address are withdrawn (`networkDown`,
`withdrawForClosing`). DNS servers learned from Router Advertisements stay until
the session ends (`endSessionLeases`), which is at most this one wait later.
When the kernel refuses the discard, the Ack is still sent and the session ends
without the wait. During the wait the client answers a repeated Terminate-Request
and an unknown Code, sends no Echo-Request and discards everything else. The
timer runs from the first Ack and is never restarted. A local stop, a PADT or a
transport failure ends the wait at once.
<!-- source: internal/component/l2tp/pppoeclient/lcp_opened.go -- acknowledgeTerminate, receiveStopping -->
<!-- source: internal/component/l2tp/pppoeclient/ipcp_independent.go -- networkDown -->
<!-- source: internal/component/iface/pppoe_client.go -- endSessionLeases -->

A reject LCP cannot work without ends the session in every phase. The place
where the session ends reports it once, with a coded warning and an event in
`ze show errors` (`reportFatalReject`).
<!-- source: internal/component/l2tp/pppoeclient/lcp_opened.go -- lcpRejectedError, reportFatalReject -->

Three doctor codes separate the faults of an open session by where the operator
looks. Each is a warning in the log and an event in `ze show errors`, at most one
event a minute for each kind of fault:

| Code | Fault | Where to look |
|------|-------|---------------|
| `doctor-pppoe-client-peer-ppp` | The access concentrator rejected or limited something, IPCP included, stopped answering, or sent an Echo packet with a wrong Magic-Number | The access concentrator, or the loop the event names |
| `doctor-pppoe-client-lcp-write` | Ze could not write an LCP packet in the network phase | The uplink interface and the reconnect state |
| `doctor-pppoe-client-traffic-stop` | IPv4 or IPv6 could not be set to discard on the PPP unit when LCP closed or a protocol was rejected | The kernel of this router |
<!-- source: internal/component/l2tp/pppoeclient/register_peer_diagnostic.go -- reportPeerPPP -->
<!-- source: internal/component/l2tp/pppoeclient/register_lcp_diagnostic.go -- reportLCPWriteFailure -->
<!-- source: internal/component/l2tp/pppoeclient/register_traffic_diagnostic.go -- reportTrafficStopFailure -->
<!-- test: internal/component/l2tp/pppoeclient/network_phase_report_test.go TestClientNetworkPhaseProblemsCarryACode -->

In the network phase, the consumer answers
an IPCP packet with an unknown Code with a Code-Reject whose Identifier goes on
from the last one IPCP negotiation sent. A Configure-Request whose options do
not parse is discarded, whether IPCP is Opened or Stopped (Section 6), and so is
a Configure-Ack, Configure-Nak or Configure-Reject that does not match the last
Configure-Request sent (Sections 5.2 to 5.4, `ipcpRequest.answeredBy`). A
Configure-Request whose reply is above the reply limit leaves IPCP as it is. Any other
IPCP packet takes IPCP out of Opened on its own (RFC 7084 WLL-3, RFC 1661 Section 4.1): IPv4 is set to
discard on the unit and the next published result carries no IPv4 address,
peer or DNS server, while LCP and IPv6CP stay up. A Configure-Request,
Configure-Ack, Configure-Nak, Configure-Reject or Terminate-Ack starts IPCP
again at once on the same reader, with IPv6CP events still applied as they
arrive; a Terminate-Request is answered with a Terminate-Ack, and a
Code-Reject with a Terminate-Request, and IPCP then waits Stopped until the
access concentrator sends a Configure-Request. The request that follows a
repeated Configure-Nak carries its values, and the one that follows a repeated
Configure-Reject leaves out the rejected options; a rejected IP-Address stops
IPCP. Repeated replies start at most three renegotiations in a row
(`ncpRepeatsMax`, Section 4.5): Ze then ignores them and says so, and counts
again 30 seconds after the last one it acted on. A renegotiation that the peer
terminates, refuses the address for, or never completes leaves IPCP Stopped.
Closing the last Opened NCP does not end LCP immediately (RFC 1661 Section
3.7): the family is withdrawn and a bounded no-NCP idle-period timer (30
seconds by default, `defaultNoNCPIdleTimeout`) starts once and is not reset by
repeated no-NCP events. Reopening IPCP or IPv6CP, or starting an LCP restart,
cancels the timer; when the idle period expires with no NCP Opened, the client
transmits an LCP Terminate-Request (`closeIdleLCP`) and ends the session. An
LCP Configure-Request starts
in-session renegotiation of every phase. Cleanup disconnects the exact attached
pair while both original files remain live, then physically closes the channel
to stop transport/read waits. After the phase, discovery and receive workers
join, it captures a final counter snapshot from that same original unit, closes
the actual unit holds and waits for genuine passive unit and channel retirement.
Both original closes advance before either wait; a failed channel close must
not prevent unit close. A first actual file-close failure retains the original,
writer and backend even when the Go wrapper has stopped admitting operations.
Namespace or earlier operation errors remain separate from that physical result.
Only then does it settle and close the native writer and release its independent
backend. Cancellation releases
request and delivery waits. Each bounded pair read holds the lifecycle lock
for one attempt and releases it before retry. Original-file leases prevent
descriptor reuse during native operations.
Initial negotiation failures have no phase worker to join.
<!-- source: internal/component/l2tp/pppoeclient/dialer.go -- Dial, cleanupConnected -->
<!-- source: internal/component/l2tp/pppoeclient/session.go -- runIPCP, clientSupportsProtocol, sendProtocolReject, sendLCPTerminateRequest -->
<!-- source: internal/component/l2tp/pppoeclient/network_phase.go -- keepaliveLoop -->
<!-- source: internal/component/l2tp/pppoeclient/ipcp_request.go -- ipcpRequest, answeredBy, next, absorbIPCPReply -->
<!-- source: internal/component/l2tp/pppoeclient/ipcp_independent.go -- handleIPCP, reopenOnRepeatedReply, leaveOpenedIPCP, answerStoppedIPCP, renegotiateIPCP, syncNoNCPIdle, closeIdleLCP -->

### IPv6CP

When the `pppoe-client` sets `ipv6 enabled true`, the client runs IPv6CP
(RFC 5072). It runs beside IPCP and independently of it (RFC 7084 WLL-3). IPv6 is set
to discard on the unit (`PPPIOCSNPMODE` for protocol 0x57, `kernel.SetIPv6Mode`)
before negotiation starts. On entering the network phase the client sends its
IPv6CP Configure-Request right after IPCP's, carrying exactly one
Interface-Identifier, and answers IPv6CP on the same reader while IPCP
negotiates.
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateIPCP -->
<!-- source: internal/component/l2tp/ppp/kernel/npmode_ipv6_linux.go -- SetIPv6Mode -->

IPv6CP's configured one-shot Restart timer follows its automaton across IPCP
and the network phase. IPCP retains its separate three-second timer.
IPv6CP never waits for
IPCP to open: an access concentrator that holds IPv6CP passive (accel-ppp with
`ipv6=allow`) activates the session as soon as IPCP opens, and one that has not
seen IPv6CP by then brings the session up IPv4-only and never starts router
advertisements or DHCPv6. When IPCP opens, the connected session applies the
state IPv6CP reached, and the network-phase worker carries on any negotiation
still in progress.
<!-- source: internal/component/l2tp/pppoeclient/ipv6cp_client.go -- clientIPv6CP, applyIPv6CP -->
<!-- source: internal/component/l2tp/pppoeclient/network_phase.go -- keepaliveLoop -->

The tentative identifier is the modified EUI-64 of the source interface's MAC
(RFC 5072 Section 4.1 case 1), or a random value with the "u" bit clear when
there is none. The peer's request is answered by the Section 4.1 comparison:
a different non-zero identifier is Acknowledged, an equal or zero one is Naked
with a suggestion. A Nak adopts the suggested identifier, unless it equals the
client's own last Nak, when a new one is chosen. On Opened IPv6 passes on the
unit and the session result carries the link-local address `fe80::<id>`,
which the iface worker installs as a /64 on the device.
<!-- source: internal/component/l2tp/pppoeclient/ipv6cp_client.go -- clientIPv6CP, applyIPv6CP -->
<!-- source: internal/component/l2tp/ppp/ipv6cp_client.go -- TentativeIPv6CPInterfaceID, IPv6LinkLocal -->
<!-- source: internal/component/iface/pppoe_client_ipv6.go -- applyPPPoELinkLocal -->

A Configure-Ack, Configure-Nak or Configure-Reject that does not match the last
Configure-Request is discarded in every IPv6CP state (`answeredBy`, RFC 1661
Sections 5.2 to 5.4). While LCP is down no reply is valid. In Stopped a valid
reply draws a Terminate-Ack (Section 4.1). In Opened a valid reply is a repeat,
and IPv6CP leaves Opened: IPv6 is discarded and the link-local address
withdrawn, while IPv4 stays. A repeated Ack or Nak is followed by a new request,
which carries the identifier a Nak suggests. A repeated Reject of the identifier
stops IPv6CP. The bound is the one IPCP has (`repeatedReplies`), counted for
each protocol on its own: after three repeats in a row Ze ignores the next one,
keeps IPv6 up and reports it.

IPv6CP has no convergence deadline, as LCP and IPCP have, because it runs beside
an IPv4 session that stays up. Two bounds end the packet loops that Section 4.1
allows (Section 4.5). Neither stops a compliant server, whose own
Configure-Request opens IPv6CP after both:

- In Ack-Rcvd a second Ack, or a Nak after the Ack, is a repeat and spends the
  count of three above. The next one is ignored. Ze warns about the first ignored
  repeat of each count and logs the later ones at Debug. IPv6CP stays in Ack-Rcvd
  with its Restart timer running, so Ze then sends one request in each Restart
  period. Ze counts again 30 seconds after the last repeat it acted on, so three
  more requests can then follow at once, with one more warning. With a
  `restart-timer` of 30 seconds or more, that happens in every Restart period. A
  Reject there stops IPv6CP.
- From the tenth valid Configure-Nak since IPv6CP started or last opened, a Nak
  no longer draws a request at once and no longer renews the request budget
  (`receiveNak`). Ze keeps the suggested identifier, and the Restart timer sends
  it in the next request. Until that next request, a Configure-Ack of the refused
  one is discarded, and the access concentrator's own Configure-Request is
  answered. When ten requests are spent, IPv6CP stops. After the stop, the
  access concentrator's Configure-Request starts IPv6CP again with a new count.
  An access concentrator that Acks each request and then Naks it renews the
  budget with each Ack (RFC 1661 Section 4.1, RCA), so that exchange does not
  end. It stays at one request in each Restart period.

  This departs from the letter of RFC 5072 Section 4.1, which says that a new
  Configure-Request MUST be sent with the suggested identifier: a Configure-Nak
  of the tenth and last request gets no new request. The wait for the timer and
  the budget that is not renewed also differ from the RFC 1661 Section 4.1 table
  (RCN, `irc,scr`). The reason for all three is RFC 1661 Section 4.5, which says
  that implementors "SHOULD implement loop detection mechanisms or higher level
  timeouts": any bound on the exchange leaves its last Nak without a request.

Ze warns once that the access concentrator refuses every identifier, at the tenth
Configure-Nak (`warnedNaks`). It warns once that IPv6CP did not complete, when
the request budget is spent with no earlier warning (`warned`). Until IPv6CP
opens, it logs the later ones at Info. Both warnings are also events in
`ze show errors`.

IPCP and LCP answer a second Ack in Ack-Rcvd at once each time. The 30-second
IPCP deadline and the LCP convergence deadline end that exchange.
<!-- source: internal/component/l2tp/pppoeclient/ipv6cp_client.go -- answeredBy, receiveReply, receiveNak, warnNaks, tick -->
<!-- source: internal/component/l2tp/pppoeclient/ncp_repeated_reply.go -- repeatedReplies, firstRefusal, ncpRepeatsMax -->

A Protocol-Reject of
IPv6CP, a Configure-Reject of the identifier, a spent budget of ten requests or
a Terminate-Request stop IPv6CP only: IPCP and the IPv4
addresses stay. A matching valid Configure-Nak in Req-Sent or Ack-Sent, before
the tenth, renews the ten-request budget.
Ack-Rcvd keeps its existing budget, as its RCN transition carries no IRC. A
Protocol-Reject received while IPCP still negotiates stops IPv6CP the same way.
An LCP restart takes IPv6CP down with it and starts it again beside IPCP when
the network phase is reached again.
<!-- source: internal/component/l2tp/pppoeclient/ipv6cp_client.go -- clientIPv6CP, enableIPv6CP, applyIPv6CP, protocolRejected -->
<!-- source: internal/component/l2tp/pppoeclient/ipv6cp_client.go -- receiveNak -->
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateIPCP -->
<!-- source: internal/component/l2tp/pppoeclient/dialer.go -- Dial -->
<!-- source: internal/component/l2tp/ppp/ipv6cp_client.go -- TentativeIPv6CPInterfaceID, IPv6LinkLocal -->
<!-- source: internal/component/iface/pppoe_client_ipv6.go -- applyPPPoELinkLocal, applyPPPoEClientSysctls -->

The lifecycle lock remains held during each 100ms poll. Independently started
writes, IPv4 mode changes and Close can wait for that poll to finish.
The shared `kernel.ClientSession` owns the original files and performs one
bounded channel-first attempt; `sessionLink.readPacket` owns EAGAIN/EINTR
retry and releases the lifecycle lock between attempts. Unit input remains
disabled until the delayed original-unit Connect and receive-MRU both succeed.
This is the code-derived poll contribution, not a measured operation-latency bound:
scheduling and lock contention can add delay. An idle outstanding read requests
about ten timeout wakeups per second. Packet-triggered replies precede the next
read request and do not incur this idle-poll wait.
<!-- source: internal/component/l2tp/pppoeclient/receive_linux.go -- readPacket -->
<!-- source: internal/component/l2tp/ppp/kernel/client.go -- ReadPacket, Connect, SetReceiveMRU -->
<!-- source: internal/component/l2tp/pppoeclient/receive.go -- next, received, run -->

Initial negotiation requires a non-nil `sessionLink` before its first LCP write.
An unsupported transport returns an error instead of omitting lifecycle locking
or unit-read activation. Nil interfaces and typed-nil links also return errors.
The same checked link protects connection and unit-read activation.
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateSession -->

An unexpected network-phase receive failure logs a warning with the configured
client name, the cause, and the automatic reconnect action before the supervisor
closes the transport. A closed session stop signal suppresses this warning.
EOF alone does not mean intentional shutdown: a zero-byte raw read also produces
EOF, so an active session reports it, including UnexpectedEOF.
<!-- source: internal/component/l2tp/pppoeclient/network_phase.go -- keepaliveLoop, warnReceiveFailure -->
<!-- source: internal/component/l2tp/pppoeclient/receive.go -- run -->
<!-- source: internal/component/l2tp/pppoeclient/dialer.go -- superviseNetworkPhase, Close -->

The reader and negotiation buffers allow a 1500-octet Information field
plus its two-octet Protocol field. The kernel receive MRU remains 1500;
the outgoing IP MTU is bounded by both the peer's MRU and the configured
PPPoE MTU, including when the peer omits its MRU option.
`Dial` takes the session MTU from `pppoeSessionMTU`: 1492 when none is
configured, and a refusal for anything outside 68..1492 before discovery
starts. The iface config refuses the same range, and the check is repeated
here because RFC 2516 Section 7 forbids negotiating an MRU above 1492, and
the session MTU is the MRU the client proposes.
<!-- source: internal/component/l2tp/pppoeclient/dialer.go -- Dial, pppoeSessionMTU -->
<!-- source: internal/component/l2tp/pppoeclient/receive.go -- run -->
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateSession -->

**The session device carries the configured name.** The client captures a
creator from its original independently retained backend before allocating
native resources. `Dial` passes its `pppoe-client` key to shared setup, which
returns the original attached channel and unit owners. The unit is created by
an exclusive rtnetlink `RTM_NEWLINK` of kind `ppp`, carrying the original
`IFLA_PPP_DEV_FD`. Its creation echo supplies the actual interface identity;
`PPPIOCGUNIT` reads the native unit number as an immutable label. Delayed
Connect uses the original unit file; its number is never attachment authority.
Every reconnect therefore gets `pppoe0` for `pppoe-client pppoe0`, whichever
unit number the kernel selects. Static routes, firewall matches and masquerade
rules naming `pppoe0` continue to reach that interface. Shared setup retries a
named `EBUSY` or `EEXIST` collision at most five times, waiting20ms between
attempts, only after the original socket's definite negative acknowledgment
and successful closure of its rejected original file. An uncertain send,
receive, partial echo or cleanup failure never authorizes another attempt.
The LNS and access concentrator use the same creation route without a name,
letting the kernel select `pppN`; they do not use a separate unobserved unit
allocation path.
<!-- source: internal/component/l2tp/ppp/kernel/devppp_linux.go -- DevPPPSetup, devPPPSetup -->
<!-- source: internal/component/l2tp/ppp/kernel/created_unit_linux.go -- NewUnitCreator -->
<!-- source: internal/component/l2tp/pppoeclient/client_native_owner.go -- prepareClientDial, clientNativeOwner.setup -->
<!-- source: internal/component/l2tp/pppoeclient/dialer.go -- Dial -->

Before allocating its native backend or transport, the client checks the
[compiled original-resource PPP support](../../research/l2tpv2-ze-integration.md).
An unavailable dependency names the runtime kernel build commands; an unknown
result directs the operator to `ze show doctor` with its original cause.
<!-- source: internal/component/l2tp/pppoeclient/client_native_owner.go -- prepareClientDial -->

**Session loss stops transport, not unit ownership.** A PADT or keepalive failure
stops PPP and closes `Done` immediately. The unit descriptor remains open until
the caller invokes `Cleanup`, because interface setup may still be using the
device. If the asynchronous watcher released that descriptor, the device would
disappear while the old caller was still applying its MTU, address or route
changes. The pair's `CloseChannel` leaves the original unit reserved. Cleanup
joins the phase worker, discovery worker and sole frameReader before
`CloseUnit`. The same owner waits for genuine original-unit retirement, then
settles and closes its retained native facet before closing the independent
backend. A failed Dial returns nonnil `Cleanup` whenever partial custody
remains. The caller MUST invoke it even with an error and retain it while
`ErrNativePPPPending` is reported; a later call retries cleanup without
resubmitting a native mutation. Only terminal cleanup allows the next admission.
<!-- source: internal/component/l2tp/pppoeclient/dialer.go -- Dial, sessionLink.Close -->
<!-- source: internal/component/l2tp/pppoeclient/client_native_owner.go -- clientNativeOwner.close -->
<!-- source: internal/component/l2tp/pppoeclient/client_native_counters.go -- captureFinalCounters -->
<!-- source: internal/component/l2tp/pppoeclient/client_native_retirement.go -- waitNativeOriginals -->
<!-- source: internal/component/l2tp/ppp/kernel/created_channel_retirement.go -- WaitNativePPPChannelRetired -->
<!-- source: internal/component/l2tp/ppp/kernel/client.go -- CloseChannel -->
<!-- source: internal/component/l2tp/ppp/kernel/session_pair_linux.go -- disconnectOriginalPairLocked -->
<!-- source: internal/component/l2tp/ppp/kernel/created_unit_operations.go -- CloseNativeOperations, NativeOperationsPending -->
<!-- source: internal/component/iface/pppoe_client.go -- PPPoEClient.runSession -->

Before any phase ends, `requestLCPReentry` validates the option boundaries.
Truncated options are silently discarded in authentication, IPCP and keepalive,
without resetting the current exchange or ending the session. Contained options
that require a Nak or Reject still enter renegotiation.
<!-- source: internal/component/l2tp/pppoeclient/session.go -- requestLCPReentry, runClientAuth, negotiateIPCP -->
<!-- source: internal/component/l2tp/pppoeclient/network_phase.go -- keepaliveLoop -->

An admitted LCP Configure-Request during authentication or initial IPCP negotiation
returns the pending request to `negotiatePhases`. Its iterative phase loop
restarts LCP with a fresh local Magic-Number. It sends its own Configure-Request
before judging the pending request through the existing option negotiator.
Authentication and IPCP start afresh with the new LCP result. LCP, PAP and IPCP
retain their Identifier sequences for the session lifetime, including retries and
restarts. An immediately preceding epoch's reply cannot complete the new exchange.
The IPCP Code-Reject sequence also belongs to the session. Negotiation and
network handling advance the same counter, even when negotiation is interrupted.
Publishing a negotiated result does not replace that counter.
One attempt permits ten LCP epochs, each with the existing phase deadlines.
Repeated reentry without completed IPCP exhausts that attempt and ends the session.
Completed, separated network-phase restarts each receive a new attempt budget.
<!-- source: internal/component/l2tp/pppoeclient/phases.go -- negotiatePhases -->
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateSession, negotiateIPCP -->
<!-- source: internal/component/l2tp/pppoeclient/connected_session.go -- newConnectedSession, restart -->
<!-- source: internal/component/l2tp/pppoeclient/network_phase.go -- keepaliveLoop -->

The phase functions consume the same ordered reader. LCP and authentication
discard premature IPCP before requesting another packet. Initial negotiation
reads only the channel because the unit is not connected yet.
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateLCP, runClientAuth, negotiateIPCP -->

There is no userspace read-ahead queue. One pending request prevents timer or
stop selection from authorizing a second read. Terminal delivery uses the same
cancellation-aware handoff. The descriptor API supplies no arrival timestamp,
so channel-first consumption does not claim a global packet arrival sequence.
<!-- source: internal/component/l2tp/pppoeclient/receive.go -- next, received, run -->
<!-- source: internal/component/l2tp/pppoeclient/receive_linux.go -- readPacket -->

The preceding independent-reader implementation discarded eager IPCP while
authentication Success waited in the channel queue. The deterministic test
reproduced this for CHAP, PAP and no-auth, and the real-kernel test missed the
first request's Ack. The original ordered-reader tests passed with race
instrumentation on `7.2.9-ze` on 2026-11-03. The later
[closure record](https://github.com/ze-software/ze/blob/d6aba7a688/plan/release/fixes/spec-home-cpe-12-pppoe-client-lcp-renegotiation.md)
records the first-Ack and kernel-renegotiation tests passing on Ze 7.3.
It also records the external review fixes in `a02374d9ad`. The committed
`RFC1661-3.6-2` discrimination record contains the kernel forwarding proof,
including its failing run under the forwarding-mode break (`30fc41f279`).
These are historical records. The old session scratch logs are not retained
proof, and the records do not claim a new kernel or interop run.
<!-- source: internal/component/l2tp/pppoeclient/eager_ipcp_test.go -- TestClientEagerIPCPReaders -->
<!-- source: internal/component/l2tp/pppoeclient/eager_ipcp_integration_linux_test.go -- TestDialAcknowledgesFirstEagerIPCP -->
<!-- source: internal/component/l2tp/pppoeclient/receive_order_integration_linux_test.go -- TestOrderedDescriptorDispatch -->
<!-- source: standards/rfc/discrimination/rfc1661/RFC1661-3.6-2.json -- TestDialRenegotiatesLCPInNetworkPhase -->

On 2026-11-14, the configured-timing tests passed on `7.3.0-ze`:
`TestPPPoEClientLCPConfiguredInitialBudgetEndToEnd`,
`TestPPPoEClientLCPConfiguredRestartBudgetEndToEnd`, and
`TestPPPoEClientLCPConfiguredBudgetAllowsSuccess`. Forcing `Dial` to use a
three-second Restart timer made both budget tests fail waiting for the second
Configure-Request. Restoring the configured timer made all three tests pass.
The peer was the scripted test access concentrator.
<!-- source: internal/component/iface/rfc1661_pppoe_lcp_timing_integration_linux_test.go -- TestPPPoEClientLCPConfiguredInitialBudgetEndToEnd, TestPPPoEClientLCPConfiguredRestartBudgetEndToEnd, TestPPPoEClientLCPConfiguredBudgetAllowsSuccess -->
<!-- source: internal/component/l2tp/pppoeclient/dialer.go -- Dialer.Dial -->

Network-phase reentry uses a constructed connected owner with the existing
reader, retained credentials and the session's LCP, PAP and IPCP Identifier sequences.
It sets IPv4 mode to DROP before sending any restart packet. The shared phase
owner reruns LCP, authentication and IPCP. Once IPCP reaches Opened the worker
publishes the new result and keeps IPv4, and IPv6 when IPv6CP opened, at DROP
until the interface worker reports that result applied; only then does it set
PASS, so no packet leaves with the replaced address or MTU. An IPCP-only
renegotiation (`renegotiateIPCP`) waits the same way.
The same result constructor admits initial and restarted negotiation before connection
or PASS. It refuses an unusable IPv4 address or a negotiated MTU outside
68..configured MTU, also bounded by the peer MRU.
Before admission, the shared LCP option negotiator Naks a peer MRU less than 68
with 68. A corrected request can complete on the same session. The client sets
`LCPNegPolicy.MinMRU` from its existing IPv4 minimum. Other callers retain the
shared negotiator's 64-octet local policy floor, which RFC 1661 does not specify.
<!-- source: internal/component/l2tp/pppoeclient/session.go -- clientLCPPolicy -->
<!-- source: internal/component/l2tp/ppp/lcp_options.go -- negotiatePeerOption -->
Keepalive replaces its complete negotiated result and resets echo timing and failure
counts. The Echo Identifier sequence continues across restarts.
Failure ends the transport, while Cleanup retains sole ownership of unit release.
<!-- source: internal/component/l2tp/pppoeclient/network_phase.go -- keepaliveLoop -->
<!-- source: internal/component/l2tp/pppoeclient/connected_session.go -- newConnectedSession, restart -->

The connected worker does not mutate Dial's initial result. Dial snapshots the
returned addresses and MTU before starting that worker. Cleanup uses the stable
descriptor and reader references from initial negotiation. IPv4 mode changes
share the transport lifecycle lock and refuse operations after transport closure.
After every completed restart, the worker sends the complete interface result,
including when its values did not change. The one-slot channel replaces an unread
result with the newest result, so publishing never blocks on interface operations.
Each result carries a `Seq` that increases per session. The interface worker
calls `PPPoESession.Applied` with it after applying the result, including one that
changed nothing or whose route install only warned. A restart waits for that
report, or for the session to stop, before it passes forwarding. An apply error
ends the session through Cleanup, which stops the wait.
<!-- source: internal/component/l2tp/pppoeclient/dialer.go -- Dial, setIPv4Mode -->
<!-- source: internal/component/l2tp/pppoeclient/connected_session.go -- restart -->

The interface worker consumes each result on the existing device. It changes
only the MTU, address pair or default gateway that differs from its successful
application state. New addresses and routes precede removal of their old values.
MTU and address errors end the session through Cleanup and reconnect backoff.
A failed route install logs the destination, gateway and device, keeps PPP up,
and retries on the next complete result. Failed installs do not claim ownership.
A failed old-route cleanup retries without blocking installation of the current
desired gateway. A netlink route replaces the fixed default-route prefix and metric slot,
so the worker retains one cleanup request rather than a backlog of replaced gateways.
An unchanged record makes no backend call when every field is already applied.
It can retry a previously failed route install or removal.

A result without IPv4 (IPCP Stopped while IPv6CP holds the session, RFC 7084
WLL-3) withdraws IPv4 alone: the worker removes the default route it installed
and any retired route still awaiting cleanup, then the point-to-point address
pair, and the empty DNS server list withdraws the resolv.conf lease. The MTU
and the IPv6CP link-local stay as they are. A failed route removal keeps its
ownership for the next result to retry; a failed address removal ends the
session. When IPCP opens again, the next complete result installs the pair and
the default route as on a new session: there is no old pair left to remove.
<!-- source: internal/component/iface/pppoe_client.go -- runSession, withdrawPPPoEIPv4, applyPPPoEIPv4, warnRouteApply, warnRouteRemoval -->

`ze_pppoe_client_renegotiations_total` counts network-phase LCP restarts by
configured client `name`, including attempts that fail. The registration hook
binds when telemetry becomes available, including after the client starts.
<!-- source: internal/component/l2tp/pppoeclient/metrics.go -- bindClientMetrics, countRenegotiation -->
<!-- source: internal/component/l2tp/pppoeclient/register.go -- init -->

**PAP starts with the client's Authenticate-Request.** The client retries on
the same PPP session every three seconds, for at most five requests, and changes
the Identifier on each attempt. Only a well-formed Ack or Nak matching the latest
request completes authentication; stale replies and malformed Message lengths
are discarded. A failed or short write aborts immediately, including on a retry.
<!-- source: internal/component/l2tp/pppoeclient/session.go -- runClientAuth -->

The client accepts PAP or CHAP-MD5 during LCP and Naks another authentication
method with a CHAP-MD5 proposal. For CHAP, a malformed or empty Challenge
produces no Response. Only a result whose Identifier matches a successfully
written Response completes authentication; an unsolicited Success or an old
result is discarded. The result's Message remains advisory.

Authentication does not end at the first Success. In the network phase the
access concentrator may challenge again at any time (RFC 1994 Section 4.1), so
when LCP negotiated CHAP, the client answers every Challenge with a fresh
Response built the same way. The network phase starts with IPCP negotiation,
so `negotiateIPCP` answers a Challenge too, and the same `networkPhaseCHAP`
state then passes to `keepaliveLoop`, which answers for the rest of the
session. A Success for that Response is logged, a result for another
Identifier is discarded, and a Failure for it ends the session, or ends IPCP
negotiation with an error: the authenticator SHOULD terminate the link after a
Failure (Section 4.2), and the client stops using it rather than wait.
<!-- source: internal/component/l2tp/pppoeclient/network_phase.go -- keepaliveLoop, networkPhaseCHAP.handle -->
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateLCP, runClientAuth, buildCHAPResponse, negotiateIPCP -->

**Reconciliation follows the DHCP shape.** Desired against active map diffing, a
config-change check that restarts affected clients, and a shutdown loop that
stops all of them. `pppoeClientConfigChanged` compares every
`PPPoEClientConfig` field except `Timing`, so a new field restarts the client
on change with no edit to the check. A change to `Timing` alone keeps the
running session: the reconcile hands it to `setTiming`, which stores it under
`c.mu`. `runSession` snapshots the config under the same lock before each
`Dial`, and the next redial wait reads the stored timing.

A client also starts again when its network instance changes, or the table of that instance
(`pppoeNeedsRestart`). A session cannot move: its device joins the instance before it is up.
So the client stops before the commit moves any device (`stopMovedPPPoEClients`), and starts
again after the apply, or at the end of a reload that is undone. When its native cleanup is
pending, the commit is refused, because the session device can still be there.
At the end of each reload the running session looks at its device (`recheckInstance`). If
the device is in another instance, the session ends and the next one joins again. If the
device went away and came back in an undone reload, the session puts its IPv6 link-local
address and its default route back.
<!-- source: internal/component/iface/pppoe_instance.go -- pppoeNeedsRestart, stopMovedPPPoEClients, recheckInstance -->
<!-- test: internal/component/iface/pppoe_instance_test.go TestPPPoEClientRestartsForInstance -->
<!-- test: internal/component/iface/engine_learned_test.go TestSessionEndsBeforeItsDeviceMoves -->

**Keepalive and reconnect timing come from the config.** The parse applies the
YANG defaults of the `keepalive` and `reconnect` containers (an interval of
10 s, 3 failures, and a redial wait of 1 to 60 s), then validates the result.
`Dial` validates the same `PPPoEClientTiming` again, and `newConnectedSession`
refuses a zero interval or a zero failure count, so no session can start with
a ticker of zero or end at its first tick. `keepaliveLoop` ends the session one
interval after the Nth unanswered Echo-Request in a row, N being the failure
count, so each request has a full interval to be answered, and an Echo-Reply
with the peer's Magic-Number resets the count. When the last interval ends with
a received frame not yet read, or while the interface applies a renegotiated
address, the session reads for one more interval first, once for each count
(`extendEcho`). After a session ends or a dial fails, the
wait before the next discovery starts at `delay-min` and doubles on each
further failure up to `delay-max`.

The separate `ipv6cp restart-timer` leaf accepts whole milliseconds from 100
to 60000, defaulting to 3000 from YANG. The existing timing carrier passes it
to the IPv6CP automaton at Dial. A timing-only reload keeps the current session's
snapshot and changes the next Dial. IPv6CP owns one Restart timer across IPCP
negotiation and the established phase. Each successfully written
Configure-Request resets it, and Opened, Stopped or LCP-down stops it. Session
cleanup stops it too. IPCP retains its own three-second timer.
<!-- source: internal/component/iface/pppoe_client_timing.go -- parsePPPoEClientTiming -->
<!-- source: internal/component/l2tp/pppoeclient/ipv6cp_client.go -- newClientIPv6CP, sendRequest, lowerDown -->

<!-- source: internal/component/iface/pppoe_client.go -- pppoeClientConfigChanged, setTiming, run -->
<!-- source: internal/component/iface/pppoe_client_timing.go -- PPPoEClientTiming.Validate, reconnectDelay -->
<!-- source: internal/component/l2tp/pppoeclient/network_phase.go -- keepaliveLoop -->

**The discovery wait blocks rather than polls.** `Dial` sets `SO_RCVTIMEO` to
~100ms on the discovery socket before `waitForPADO` or `waitForPADS` ever runs,
so their `select`'s `default` arm blocks on that timeout when no frame arrives
rather than returning at once. That is what paces both loops: neither adds a
wait of its own, and neither calls `runtime.Gosched()` to yield between
attempts, because a call that already blocks has nothing to yield from.
`readDiscoveryFrame` (`dialer.go`) is a package variable over
`pppoe.ReadDiscoveryFrame` precisely so a test can swap in a fake without a
real AF_PACKET socket and prove the loop returns promptly on stop and does not
retry far more often than the blocking read allows.

Discovery stays active after PADS. `watchPADT` owns that socket's reads
through negotiation and keepalive, and accepts termination only for the
established interface, peer MAC, local MAC and session ID. A matching PADT
closes the PPP channel and kernel transport before publishing session Done.
`sessionLink` serializes writes against closure, so a queued Echo-Reply or
Terminate-Ack cannot use a released channel descriptor. Cleanup waits for
the discovery reader before closing its descriptor, and outbound PADT is
sent only after PPP has stopped.
<!-- source: internal/component/l2tp/pppoeclient/dialer.go -- watchPADT, sessionLink, sendPADT -->

RFC 2516 Section 7 prohibits ACCM, ACFC and FCS Alternatives. The client
sets `LCPNegPolicy.PPPoE`, so the shared negotiator rejects those options
even when their lengths and values are well formed. PFC is only
NOT RECOMMENDED and retains its existing negotiation behavior.
<!-- source: internal/component/l2tp/ppp/lcp_options.go -- LCPNegPolicy, negotiatePeerOption -->

## Scripted kernel tests

`internal/test/pppoeac` supplies the AF_PACKET peer for client integration tests.
`OpenVeth` creates a pair inside the test's user namespace. `Accept` completes
discovery, and the synchronous `LCP`, `CHAP` and `IPCP` steps let a test pause
between phases or request a restart. `SendControl` and `ReadControl` give the
script control over Echo packets. `SendPacket` and `ReadPacket` share the session
encoder and reader for IPv4 probes. The caller owns cancellation and joins its
script before socket cleanup. The older unit-ownership and unit-descriptor tests
use the same transport with `ServeNoAuth`.
<!-- source: internal/test/pppoeac/script_linux.go -- OpenVeth, Accept, LCP, CHAP, IPCP, ReadControl -->
<!-- source: internal/test/pppoeac/peer_linux.go -- ServeNoAuth, SendControl -->

`ReadExpectedControl` and `ReadExpectedPacket` answer complete Echo requests in
the caller's sole read loop, without extending its context deadline. Both
Magic-Numbers come from observed LCP requests and exact successful Acks. A wrong
client Magic-Number returns an error before any reply. Omitted Magic requires
zero. New requests replace the observed epoch, including revised proposals after
Nak or Reject. Before both exchanges complete, Echo requests receive no reply.
Other packets, including malformed Echo, termination and reentry, reach the caller.
Raw reads remain available for explicit wire assertions.
<!-- source: internal/test/pppoeac/expect_linux.go -- ReadExpectedControl, ReadExpectedPacket -->
<!-- source: internal/test/pppoeac/echo_state_linux.go -- observe, replyMagic -->

The installed-state test loads operator configuration through `LoadConfig`.
The plugin coordinator carries its tree to the production server, which selects
the interface plugin from its registered config root and delivers its config.
The registered runner starts the PPPoE reconciler, dialer and kernel backend.
Both scenarios require exactly one parsed PPPoE entry and one active client,
read from the first startup delivery through an integration-only observer.
The test reads the kernel's
local address, peer, default gateway, route metric, route protocol and MTU.
It checks both authenticated epochs on the same PPP device. The route observer
recognizes the explicit zero prefix returned by the netlink route decoder.
<!-- source: internal/component/iface/pppoe_config_integration_linux_test.go -- startPPPoEConfig -->
<!-- source: internal/component/iface/pppoe_startup_observation_integration_linux.go -- observePPPoEStartup -->
<!-- source: internal/component/iface/pppoe_kernel_integration_linux_test.go -- TestPPPoEConfigRenegotiatesKernelState, pppoeKernelState -->

The packet test sends UDP through the kernel in both directions before and after
renegotiation. It withholds the LCP, PAP and IPCP replies to measure discard in
each phase, then checks resumed traffic and the changed installed state.
Both tests exercise registered startup config delivery inside their isolated
test processes; they do not launch the full daemon CLI.
<!-- source: internal/component/iface/rfc1661_pppoe_packets_integration_linux_test.go -- TestDialRenegotiatesLCPInNetworkPhase, packetProbe -->

The configured LCP budget tests require 350--900 ms between the first two
Configure-Request receipts, both initially and after a peer-triggered restart.
They retain a two-second missing-request deadline and require exactly three
requests before PADT. The answering-peer control must complete LCP,
authentication and IPCP with a one-request budget.
<!-- source: internal/component/iface/rfc1661_pppoe_lcp_timing_integration_linux_test.go -- checkConfiguredLCPBudget, TestPPPoEClientLCPConfiguredBudgetAllowsSuccess -->

The configured IPv6CP timer test loads a 500 ms interval through registered
startup and Dial, leaving IPCP unanswered. It requires unchanged request options
and 350--900 ms between the first two IPv6CP request receipts, with a two-second
deadline for a missing retry. The receipt bounds allow scheduling delay.
Both a fixed 100 ms timer and the three-second default fail those bounds.
<!-- source: internal/component/iface/pppoe_ipv6cp_timing_integration_linux_test.go -- TestPPPoEClientIPv6CPConfiguredTimerEndToEnd -->

On 2026-11-03, both scenarios passed with race instrumentation on `7.2.9-ze`.
Omitting interface sections in `Server.deliverConfigRPC` made both fail with
`parsed 0 PPPoE clients, want one`. Duplicating the parsed entry before
reconciliation made both fail with `parsed 2 PPPoE clients, want one`.
Omitting startup reconciliation made both fail with
`reconciler started 0 clients, want one`. Both passed after all three temporary
changes were removed.
<!-- source: internal/component/plugin/server/startup.go -- deliverConfigRPC -->
<!-- source: internal/component/iface/register.go -- runEngine -->
<!-- source: internal/component/iface/pppoe_config_integration_linux_test.go -- startPPPoEConfig -->

The scoped command used `CGO_ENABLED=1 ./le job run label child12-production-entry
command go test -race -count=1 -timeout 90s -tags "$tags" -v
-run '^(TestPPPoEConfigRenegotiatesKernelState|TestDialRenegotiatesLCPInNetworkPhase)$'
./internal/component/iface`. Here, `tags` contains `ze_core integration` and
the feature tags declared in `feature-gates.txt`. Each mutation run used the
same selector and flags. This proves startup config delivery and the retained
cardinality checks, not an independent mutation of each packet assertion.
<!-- source: internal/component/iface/pppoe_kernel_integration_linux_test.go -- TestPPPoEConfigRenegotiatesKernelState -->
<!-- source: internal/component/iface/rfc1661_pppoe_packets_integration_linux_test.go -- TestDialRenegotiatesLCPInNetworkPhase -->

## Original native writer and retained cleanup

The independent backend captured before discovery creates the original PPP unit
and binds its native writer in that unit's original network namespace. The same
`iface.NativePPPWriter` is returned in `PPPoESession`; the iface worker uses it
for MTU, admin-up, full IPv4 /32 pairs, default routes with the configured metric
and `rtproto.Iface`, and IPv6CP's exact LOCAL=ADDRESS /64 pair. The configured
name remains a diagnostic label and the selector for the separate IPv6 sysctls.
No later native mutation looks up an active backend, device name or unit number.
<!-- source: internal/component/l2tp/pppoeclient/client_native_owner.go -- clientNativeOwner.setup -->
<!-- source: internal/component/iface/pppoe_native_write.go -- nativeWrite, addNativePair, addNativeRoute -->
<!-- source: internal/component/iface/pppoe_client_ipv6.go -- applyPPPoELinkLocal -->

For a client in a named network instance, the worker first joins the session device to the
VRF device (`joinInstance`), before MTU, admin-up and the address. A failed join ends the
session, so the uplink of one instance never carries a packet in another. The default route
goes to the table of the instance through `iface.NativePPPInstanceWriter`, which the native
writer also offers: the request names the table in RTA_TABLE, placed before the owner
attribute, because the kernel wants that one last. A writer without it gets no route in the
main table instead. The servers that IPCP supplied are shown in the status, and are not used
for the router's own name lookups.
<!-- source: internal/component/iface/pppoe_instance.go -- joinInstance, instanceWriter -->
<!-- source: internal/plugins/iface/netlink/native_ppp_request_linux.go -- nativePPPTableRouteRequest -->
<!-- test: internal/plugins/iface/netlink/native_ppp_table_linux_test.go TestNativePPPRouteNamesTable -->

A settled route failure still warns, keeps retryable ownership and continues.
An explicitly Pending or Unavailable native result stops before another write
or Applied. Terminal channel shutdown disconnects the exact pair before
physically closing that original channel. After all consumers join, cleanup
samples the same original unit's counters before closing it, advances both
original closes and waits for genuine retirement of both original files, then
settles and closes the same writer. `WaitNativePPPChannelRetired` and
`WaitNativePPPUnitRetired` observe their original producers; neither initiates
close or derives release from a descriptor label, namespace observation or
completed Go wrapper. A first actual channel close failure keeps cleanup
Pending even when the unit has already retired. A failed final reading is
retained with its cause as unavailable, never a valid zero measurement. This
is a retained CPE counter snapshot; it introduces no separate billing backend.
`ClosePending` and `NativeOperationsPending` report current custody independently
of retained historical errors. An error from a completed operation is never
read as permission to release a still-owned unit or to submit another request.
<!-- source: internal/component/l2tp/pppoeclient/client_native_owner.go -- clientNativeOwner.close -->
<!-- source: internal/component/iface/pppoe_cleanup.go -- finishCleanup -->

Each existing iface worker has one retained cleanup slot. A partial Dial fills
it before its error is examined; the next Dial first resolves that slot. Stop
fences future starts, joins the worker, returns cleanup causes and can retry a
pending original with a fresh bounded context. Reconciliation snapshots the
existing map, stops outside its mutex and removes only the same terminal client
pointer. The process keeps that same registry across engine restart, so a new
engine cannot overwrite the only reference to unresolved original custody.
A retained pending owner blocks all new native admissions, bounding the owner
backlog. Desired clients can be published without native resources; their
existing bounded retry workers wait rather than dropping config entries during
transient native work. The existing registry mutex orders actual Dial admission
against publication of native calls, cleanup in flight and current outcomes. An
in-flight call already blocks native admission before it can become Pending;
the fresh check at actual Dial also closes the publication-to-Start window.
This state belongs to the existing clients/map and creates no retired-owner
ledger. An unresolved same-name original can never be overwritten.
No registry or status lock spans native I/O or callbacks.
<!-- source: internal/component/iface/pppoe_client.go -- Start, Stop, reconcilePPPoEClients -->
<!-- source: internal/component/iface/pppoe_admission.go -- beginNativeDial, pppoeRegistryBlockedLocked, publishNativeCleanup -->
<!-- source: internal/component/iface/register.go -- runEngine -->

The `pppoe-client-cleanup` runtime doctor check runs in the interface plugin,
including when it runs in another process. It reads retained cleanup outcomes
without retrying native work. It distinguishes an original removal that is
still unconfirmed from completed cleanup with an earlier error. The ready SDK
also sends bounded cleanup error events to the daemon under
`doctor-pppoe-client-cleanup`; healthy cleanup never clears another original's
event. Reading doctor or the client status does not confirm retirement.
<!-- source: internal/component/iface/pppoe_cleanup_diagnostic.go -- configurePPPoECleanupDiagnostics, cleanupDoctor, reportCleanupFailure -->

If the original owner cannot confirm its first close, reconnecting cannot
release that uncertainty. Inspect the reported cause before restarting Ze's
process with `ze request restart`; this ends its sessions. Systemd and gokrazy
start the replacement process. A foreground daemon must be started again after
it exits. This is process recovery, not a retry against a descriptor number or
a replacement device.
<!-- source: internal/component/iface/pppoe_cleanup_diagnostic.go -- pppoeCleanupFix, pppoeCleanupRecovery, pppoeCleanupMessage -->
<!-- source: internal/component/plugin/server/daemon_restart.go -- handleDaemonRestart -->
<!-- source: cmd/ze/hub/infra_setup.go -- infraSetup -->

The explicit `NewDialer` factory captures a distinct successful backend owner per
attempt before discovery; it preserves the same original creation, counter and
native binding contracts. A factory refusal cleans its own partial allocation.
The established zero Dialer uses the registered kernel factory. No mutable
current-backend lookup selects a session's native target.

Native fault tests drive actual CPE Dial and iface workers with their same
CreatedUnit and backend, real peer exchanges and real kernel syscall refusals.
They distinguish terminal partial-bind history from retained failed-close
custody, test actual namespace restoration failure, settle a genuine late ACK
without resend, and drive registered config reload and engine restart. The
integration-only registry observer reports diagnostic identity and current
state; its busy result is unknown, never absence or release authority.
Irreversible close refusals live only in isolated native test children whose
process exit finally releases intentionally retained files.
<!-- source: internal/component/l2tp/pppoeclient/dialer_backend.go -- NewDialer -->
<!-- source: internal/component/iface/pppoe_native_observation_integration_linux.go -- ObserveNativePPPoERegistryForTest -->
<!-- source: internal/plugins/iface/netlink/native_cpe_fault_integration_linux_test.go -- actual native faults -->
<!-- source: internal/plugins/iface/netlink/native_cpe_registry_integration_linux_test.go -- actual reload and restart -->
<!-- source: internal/component/l2tp/pppoeclient/native_cpe_setup_fault_integration_linux_test.go -- actual restore and channel close -->

## Traps this code exists to avoid

**An empty `default:` in a select is refused by a repository hook.** The
non-blocking read shape has to be restructured into a reader goroutine plus a
channel.

**`strconv.FormatInt` is refused in production code.** MAC formatting uses
`net.HardwareAddr.String()`.

**A YANG leaf gated on Linux is pruned on macOS.** The config walker removes the
whole PPPoE client list on a non-Linux host, so `ze config validate` rejects it
as an unknown path. The functional parse test skips that operating system.

## Review findings worth remembering

Every one of these was found by review before the code shipped. They are the
failure shapes a new interface kind repeats:

| Finding | Root cause |
|---------|-----------|
| No shutdown cleanup for the clients | copied the DHCP reconcile and left out the shutdown loop |
| Channel and unit descriptors leaked in the cleanup closure | the PPPoE server closes them through the PPP driver, and the client has no driver |
| Two reader goroutines on the same channel descriptor | negotiation started one and the keepalive loop started another |
| Echo failure fired at four losses, not three | `>` against `>=` with a post-increment |
| A reload did not detect a changed parameter | the DHCP reconcile detects it and this one did not |
| The source interface was not validated | other interface kinds validate their key name |
| The discovery socket read blocked | it needs a receive timeout to stay responsive to the stop signal |
