# RADIUS subscriber-profile attributes

A broadband network gateway provisions subscribers from RADIUS. Ze's auth
handler once rejected any Access-Accept that carried a profile attribute, which
made it unusable in that role. Each attribute now reaches its consumer:
Framed-IP-Address, Framed-Pool, Framed-MTU, Session-Timeout, Idle-Timeout,
Filter-Id and Acct-Interim-Interval.

<!-- source: internal/component/l2tp/plugins/authradius/extract.go -- extractAuthMetadata, extractFramedRoutes, isValidSubscriberIP -->
<!-- source: internal/component/l2tp/plugins/authradius/extract_mtu.go -- extractFramedMTU -->
<!-- source: internal/component/l2tp/session_metadata.go -- AuthMetadata, StoreSessionMetadata, LoadSessionMetadata, ClearSessionMetadata -->
<!-- source: internal/component/l2tp/session_timeout.go -- startSessionTimeouts, runSessionTimeout, runIdleTimeout, cancelSessionTimeouts -->
<!-- source: internal/component/traffic/filterid_rate.go -- ParseFilterIDRate -->

## Decisions

**A `sync.Map` metadata store, not a wider auth result.** The pool, the reactor,
the shaper and the accounting path all need the same data. Extending the auth
respond callback signature would have changed a contract that four independent
consumers depend on.

L2TP profile readers use the original supplied subscriber ID. The actor caches
it before publication and carries it on lifecycle events. Pool allocation,
timeouts, shaping, accounting and CoS use that ID for their metadata lookup;
they do not rebuild it from the tunnel and session numbers. PPPoE keeps its
existing supplied identity.
<!-- source: internal/component/l2tp/session.go -- SubscriberID -->
<!-- source: internal/component/l2tp/session_metadata.go -- StoreSessionMetadata, LoadSessionMetadata, ClearSessionMetadata -->
<!-- source: internal/component/l2tp/session_timeout.go -- startSessionTimeouts -->
<!-- source: internal/component/l2tp/plugins/shaper/shaper.go -- onSessionUp -->
<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- onSessionIPAssigned -->
<!-- source: internal/component/l2tp/plugins/pool/register.go -- handle, handlePrefix -->
<!-- source: internal/plugins/cos/handler.go -- onSessionUp -->

**Framed-IP-Address carries two special values alongside a static assignment.**
RFC 2865 Section 5.8 gives `0xFFFFFFFE` (`255.255.255.254`) the meaning "the NAS
should select an address for the user" and `0xFFFFFFFF` (`255.255.255.255`) the
meaning "the NAS Should allow the user to select an address (e.g. Negotiated)".
`extractAuthMetadata` leaves `AuthMetadata.FramedIP` unset for both so RFC 2866
Section 4.1 accounting never reports a sentinel as the subscriber's address, and
sets `AuthMetadata.FramedIPNegotiated` for `0xFFFFFFFF` alone. The pool handler
allocates from the pool for `0xFFFFFFFE` or an absent attribute, pins the
address for a unicast `FramedIP`, and for `FramedIPNegotiated` skips pool
allocation while supplying the selected pool's gateway, DNS, and
`CheckPeerIPv4`/`AdmitPeerIPv4`/`ReleasePeerIPv4` callbacks with
`PeerNegotiated: true`. IPCP evaluates peer-proposed IP-Address options and
builds Configure-Rejects read-only via `CheckPeerIPv4` (rejecting unusable,
in-pool, already-held, or conflicting duplicate IP-Address options without
reserving any slot), and atomically reserves the accepted unicast IPv4 address
via `AdmitPeerIPv4` only when the FSM transition is about to transmit
Configure-Ack (`LCPActSCA`). Admitted peer-negotiated addresses are recorded
exclusively in `sessionAddrs` (`fromPool: false`), carried safely across pool
reloads, preserved across Opened IPCP renegotiation to a replacement address,
kept through an established session's LCP renegotiation, and released on IPCP
This-Layer-Down, an LCP reset that ends the network lifetime, or session
teardown. When IPCP reopens after that LCP renegotiation, a `0xFFFFFFFF` peer
may propose the kept address or another usable one, which `AdmitPeerIPv4`
reserves in place of the old one as for a replacement address, while a pool or
unicast session is offered the address it holds (`renegotiateNCP`). Unusable,
in-pool, already-held, or conflicting duplicate proposals draw a
Configure-Reject because Ze holds no pool address to Nak with; an omitted
IP-Address option draws a Configure-Nak carrying `0.0.0.0` per RFC 1332 Section
3.3. The negotiated address is what programs `pppN` and reaches
`EventSessionIPAssigned` and RADIUS accounting.

<!-- source: internal/component/l2tp/plugins/authradius/extract.go -- extractAuthMetadata, framedIPUserSelects, framedIPNASSelects -->
<!-- source: internal/component/l2tp/session_metadata.go -- AuthMetadata -->
<!-- source: internal/component/l2tp/plugins/pool/register.go -- handle -->
<!-- source: internal/component/l2tp/plugins/pool/radius.go -- peerNegotiatedAnswer, checkPeerAddress, admitPeerAddress, releasePeerAddress, addressInAnyPoolLocked -->
<!-- source: internal/component/l2tp/ppp/ncp.go -- requestIPCPAddresses, handleNCPPacket, evalIPCPRequest, buildNakOrReject, copyRejectedIPCPOptions, validateNegotiatedPeerIPv4Options, isValidNegotiatedPeerIPv4, renegotiateNCP -->

**Framed-MTU lowers the interface MTU, never the LCP MRU.** RFC 2865 Section
5.12 gives the MTU "to be configured for the user, when it is not negotiated by
some other means (such as PPP)". In PPP, LCP opens before authentication, so
the Access-Accept arrives after the link is agreed. Renegotiating LCP on an
established session no longer restarts authentication: Ze's renegotiated
Configure-Request names no Authentication-Protocol (RFC 1661 Section 3.5), so
the renegotiated link has no authentication phase, no Access-Request is sent
and the session keeps the Access-Accept it was admitted under; a session under
`reauth-interval` keeps its Authentication-Protocol and runs one periodic
round that keeps the admitted profile, and a session not yet established
still authenticates anew (`renegotiatedAuthMethod`). Framed-MTU still lowers
the interface MTU rather than renegotiating LCP, because a renegotiation
restarts both NCPs and stops the subscriber's traffic until IPCP reopens. The
value is staged on the authentication request with
the framed routes, and the session configures `pppN` with the smaller of the
LCP transmit limit and the Framed-MTU. A larger value cannot raise the
interface past what the peer agreed to receive. RFC 2865 allows 64 to 67, but
IPv4 needs 68 (RFC 791 Section 3.2), so those are raised to 68, the floor LCP
already Naks a smaller peer MRU to. accel-ppp, the implementation operators
usually migrate from, does not read Framed-MTU at all: its Access-Accept
attribute handler (`rad_proc_attrs`, `radius/radius.c`) has no case for it, and
its `pppN` MTU comes only from its `[ppp]` settings and LCP. FRR and BIRD
terminate no PPP and hold no RADIUS client, so they have no behaviour to follow.
<!-- source: internal/component/l2tp/ppp/request.go -- StageFramedMTU -->
<!-- source: internal/component/l2tp/ppp/framed_mtu.go -- interfaceMTU -->
<!-- source: internal/component/l2tp/ppp/auth.go -- renegotiatedAuthMethod -->

**A goroutine per session timer, not a central timer wheel.** The expected
session count is in the low thousands. A shared wheel costs complexity that the
count does not justify.

**Idle detection reads the Linux sysfs interface statistics.** The receive-byte
counter under the interface's statistics directory needs no socket and is
readable from any goroutine. Netlink link statistics were rejected for that reason.

**The idle timer reads the counter every second and counts from the last
interval in which it moved.** Idle-Timeout is a maximum: RFC 2865 Section
5.28 sets "the maximum number of consecutive seconds of idle connection
allowed to the user before termination of the session or prompt." The timer
keeps accel-ppp's shape, a last-activity time that the receive counter moves
and that is compared with the limit (see Facts), and reads every second where
accel-ppp reads every minute, because a minute's overrun exceeds a limit
counted in seconds. An Idle-Timeout of 1 is read every half second, so the
limit always spans two reads. A read that finds the counter moved since the
previous good read places the last packet somewhere in the interval between
them, so the timer keeps the start of that interval. The first good read at
which the counter has not moved, once Idle-Timeout has passed since the start
of the last moving interval, ends the session with cause Idle-Timeout. Whatever
instant in that interval the last packet arrived at, the connection was idle
no longer than the limit and at most one read interval less, and a counter
that moves in every interval keeps the session up, Idle-Timeout 1 included.
The count starts at the timer's first good reading: no time before it counts
as idle. The read instants are the ticks of a `time.Ticker`, which carry the
instant each tick was due, so the elapsed time the timer compares is a whole
number of intervals however late a read runs. The clock is a seam
(`idleClock`), and the tests drive it with scripted instants rather than
waiting.
<!-- source: internal/component/l2tp/session_timeout.go -- watchIdleTimeout, idleReadInterval, idleActivity, idleClock, systemIdleClock -->
<!-- test: internal/component/l2tp/rfc2865_session_timeout_test.go TestIdleTimeoutNeverExceedsLimit -->
<!-- test: internal/component/l2tp/rfc2865_session_timeout_test.go TestIdleTimeoutTrafficWithinLimitKeepsSession -->

**A counter that cannot be read is never idle time.** `ReadIfaceRXBytes`
answers the reading or an error: an interface that is gone, a name that is
missing, content that does not parse, and the non-Linux build all answer an
error, never a zero reading. A zero would read as no traffic, and the timer
would disconnect a healthy subscriber with Idle-Timeout. A failed read ends
nothing and keeps the last good reading, so the next good read compares
against it, and only a good read ends a session as idle. The first failed
read of a run logs one warning and raises one warning under
`doctor-l2tp-idle-counter-unread`, with the session as subject, the interface
and the read error, and `ze show warnings` as the fix. Later failed reads of
the same run add nothing, so a counter that stays unreadable for an hour
writes one line, not one per read. The next good read logs one Info line and
clears the warning, and the session's end clears it too:
`cancelSessionTimeouts` clears it under `tunnelsMu`, and the timer raises and
clears only while its context is live, under the same lock, so a timer whose
session ended cannot raise again or clear the warning of a later timer of the
same session.

<!-- source: internal/component/l2tp/iface_stats_linux.go -- interface byte counters from sysfs -->
<!-- source: internal/component/l2tp/iface_stats_other.go -- non-Linux stub -->
<!-- source: internal/component/l2tp/session_timeout.go -- runIdleTimeout, idleCounter, cancelSessionTimeouts -->
<!-- source: internal/component/l2tp/register_idle_counter_diagnostic.go -- reportUnread, reportReadable, clearIdleCounterUnread -->
<!-- test: internal/component/l2tp/rfc2865_session_timeout_test.go TestIdleTimeoutReadFailureIsNotIdle -->
<!-- test: internal/component/l2tp/session_timeout_test.go TestIdleTimeoutReadFailureLogsOncePerRun -->

**The accounting interval is clamped to 60 to 3600 seconds.** A misconfigured
RADIUS server would otherwise drive an accounting storm.

**A configured `acct-interval` beats the Access-Accept, and the leaf carries no
YANG default.** RFC 2869 Section 2.1 puts the NAS in charge: "Note that a locally
configured value on the NAS MUST override the value found in an Access-Accept."
That rule needs the absent case to survive the parse. The parser wrote 300
seconds into every config that named no leaf, so every deployment looked locally
configured. That default moved into `acctIntervalDefault`, which applies only
after the Access-Accept is silent too.

The leaf lost its own `default 300` in the same change, because a schema states
what the code does. Measured on 2026-08-31, the YANG default was inert on this
path: `ParseTreeWithYANG` and `ToPluginMap` do not materialize a leaf nobody
wrote.

<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- acctInterval, acctIntervalDefault -->
<!-- source: internal/component/l2tp/plugins/authradius/yang/ze-l2tp-auth-radius-conf.yang -- acct-interval -->
<!-- source: standards/rfc/short/rfc2869.md -- RFC2869-2.1-2 -->

**A local value is not clamped twice.** The clamp above applies to the
Access-Accept value alone. The `acct-interval` leaf carries its own YANG range,
which is the same 60 to 3600 seconds. A configured value arrives inside the
range, or the commit fails.

**Accounting has its own destination port and its own client.** RFC 2866
Section 3 sends the accounting packet where "the UDP Destination Port field
indicates 1813 (decimal)", and a standard server listens for accounting there
alone: FreeRADIUS 3.2.7 refused ze's Accounting-Request on 1812 with "Invalid
packet code 4 sent to authentication port". Each `server` entry therefore
carries `accounting-port`, default 1813, beside `port`. The parser builds two
lists from the entries, in the same failover order, and the accountant gets a
`radius.Client` built on the accounting list. A `radius.Client` sends every
packet to its configured destination, and the plugin builds the separate
lists. The transport requires an Accounting-Response for that exchange and
keeps waiting after a reply of another kind. The parser writes the
1813 default itself, because the YANG default is inert on this path (see
`acct-interval` above).

<!-- source: internal/component/l2tp/plugins/authradius/config.go -- parseConfigFromTree, serverPort, accountingPortDefault -->
<!-- source: internal/component/l2tp/plugins/authradius/register.go -- activateRadiusConfig, retireAuthClient -->

**One task per session sends its Start, its Interims and its Stop.** The Stop
was once sent from the session-down callback, which waited up to 10 seconds
for the server. That callback runs on the publisher of the Down, which is the
L2TP reactor when a peer sends a CDN, so one silent accounting server stopped
the control traffic of every tunnel. The callback now records the end of
service (cause, session time, Event-Timestamp instant) and hands the Stop to
the session's accounting task, which awaits the network's terminal counters
from the original PPP unit, within 10 seconds, before it sends the Stop. One sender per session also
keeps the Stop behind an unacknowledged Start or Interim. Each record is
bounded at 10 seconds.

**A session keeps the endpoint it started under.** The client, the NAS identity
and the server address are pinned to the session at its Start, so every record
of one session reaches the server that holds its Start. A reload installs a new
endpoint for new sessions, and the replaced client closes when its last
session has sent its Stop. Shutdown and the removal of the RADIUS
configuration send an Admin Reboot Stop for every live session and wait for
every owed Stop, those already handed over included, within one shared
10-second bound. At the bound the waiting clients close, and each abandoned
Stop is logged with its Acct-Session-Id.

**A record no server acknowledged is a doctor finding, not only a log line.**
The runtime check `l2tp-radius-accounting` reports
`doctor-radius-accounting-unacknowledged` per session, named by its
Acct-Session-Id, and a later acknowledged record of the session clears it.

**Records are keyed by the canonical subscriber ID.** The accountant reads the
subscriber session events both transports publish, and keys every record by
`subscriber.Session.ID`, which embeds the L2TP Birth for an L2TP session and
the full access ifindex and PPPoE session ID for a PPPoE one. A tunnel reuses
session IDs, and an L2TP and a PPPoE session can carry equal numeric labels
while both are live; the ID keeps their records apart, and a Down for one
cannot end the other's. The labels a record carries (the Acct-Session-Id
prefix, NAS-Port, the NAS-Port-Id template's `{tunnel-id}` and
`{session-id}`) are the two its Access-Request carried, read from
`Session.PPPKey()`: an L2TP session's tunnel and session IDs, a PPPoE
session's access ifindex (its low 16 bits) and PPPoE session ID. They select
nothing. A PPPoE session's findings and log lines name it by its access
interface and PPPoE session ID (`pppoe:<interface>-<sid> <acct-session-id>`).

<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- runAccounting, onSessionIPAssigned, onSessionDown, acctSession.end, acctEndpoint, setClient, stopDetached -->
<!-- source: internal/component/l2tp/plugins/authradius/acct_health.go -- acctHealthSubject, logLabels -->
<!-- source: internal/component/l2tp/plugins/authradius/acct_health.go -- recordAccountingOutcome, acctHealthDeclaration -->

**The issued Acct-Session-Id lives on the registry entry, and nowhere else.**
`genSessionID` issues `tunnelID-sessionID-boottag-sequence` from the same two
labels. A CoA-Request or a Disconnect-Request names its session by its
session identification attributes (RFC 5176 Section 3), and the Acct-Session-Id
a RADIUS server can name is the one the Start carried, so the accountant
records that id on the session's subscriber registry entry (`Registry.SetAcctSessionID`, the field's only writer) before
the Start leaves, and clears it in `detach` for every live session whose
accounting it retires while the session stays up. `Registry.Add` never takes
the field from a transport's copy, so a re-publication cannot restore a
retired id, and a session's end removes its entry and the id with it. The
CoA listener reads the id from that entry on both of its routes: the registry
lookup (`findSubscriberSession`) for a CoA-Request of either transport and a
PPPoE Disconnect-Request, and the walk over the L2TP sessions (`findSessions`
through `issuedIDMatches`) for a request with no Acct-Session-Id and every
L2TP Disconnect-Request. The canonical subscriber ID keys the records and is
never an Acct-Session-Id: a request naming it, an unknown id or a retired one
selects nothing and draws NAK 503. `show subscriber | limit id <id> | extensive` prints the
entry's id as `acct-session-id`. An L2TP entry carries no access interface, so
a CoA-Request asking it for a CoS profile is refused with NAK 506 on either
route, and a rate change alone is applied.

<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- genSessionID, recordIssuedID, onSessionIPAssigned, detach -->
<!-- source: internal/component/l2tp/subscriber/registry.go -- Add, SetAcctSessionID, LookupByAcctSessionID -->
<!-- source: internal/component/l2tp/plugins/authradius/coa.go -- handleCoA, applySubscriberCoA, findSubscriberSession, findSessions, issuedIDMatches -->
<!-- source: internal/component/l2tp/plugins/authradius/coa_disconnect.go -- handleDisconnect -->
<!-- source: internal/component/l2tp/subscriber/cmd/subscriber.go -- sessionFull -->

**The subscriber's resolvers are read from the Access-Accept, and the pool
decides whether to offer them.** `extractMSDNSServers` reads
MS-Primary-DNS-Server and MS-Secondary-DNS-Server (RFC 2548 Sections 2.7.6
and 2.7.7: vendor 311, types 28 and 29, a four-octet address) into
`AuthMetadata.DNSPrimary` and `DNSSecondary`. The first attribute of
each type wins, and one whose value is not four octets refuses the login, as
below.
A server can pack both in one Vendor-Specific attribute (`Packet.VSAs`).
The pool's `radius` source reads the two fields; its `dns-source` list,
`radius` first by default, decides what IPCP carries
(`docs/features/dns-resolver.md`). IPv6 subscriber DNS (RFC 6911 attribute
169) is not read yet.

<!-- source: internal/component/l2tp/plugins/authradius/extract_dns.go -- extractMSDNSServers -->
<!-- source: internal/component/l2tp/session_metadata.go -- AuthMetadata -->

**A profile that requires PPP encryption refuses the login.** Ze has no MPPE, so
an Access-Accept with MS-MPPE-Encryption-Policy 2 (RFC 2548 Section 2.4.4)
authorizes a service Ze cannot offer, and RFC 2865 Section 1.1 makes that an
Access-Reject. The check runs before the session metadata is stored, for every
authentication method, because the attribute is about the link and not about how
the subscriber logged in. Two more cases are refused, because Ze cannot tell what
the profile requires: a policy that is not four octets, and a Microsoft
attribute that does not decode, which can hold the policy. RFC 2865 Section 5
allows an Access-Accept with an invalid attribute length to be treated as an
Access-Reject. A malformed attribute of another vendor cannot hold the policy
and is skipped. `DecodeVSAs` yields the Vendor-Id beside its error, which is how
the check tells the two apart. Each case has its own problem, fix and subscriber
text, and all are logged and raised under `doctor-radius-encryption-required`.

<!-- source: internal/component/l2tp/plugins/authradius/encryption_policy.go -- refuseForEncryption, reportEncryptionRefusal -->
<!-- source: internal/component/radius/attr.go -- DecodeVSAs -->

**An attribute of a wrong length refuses the login.** RFC 2865 Section 5: "If an
Attribute is received in an Access-Accept, Access-Reject or Access-Challenge
packet with an invalid length, the packet MUST either be treated as an
Access-Reject or else silently discarded." Ze treats the Access-Accept as an
Access-Reject, because a dropped answer would tell nobody which attribute is
wrong. The check runs before Ze reads the profile, so none is stored. It judges
every instance of each attribute type Ze knows, whether or not Ze reads it from
an Access-Accept, because Section 5 excuses only an unknown type.

`attributeLengths` in the RADIUS component is the one table of those lengths. It
has a row for each type `dict.go` declares, taken from the section of the RFC
that defines the attribute, and a test refuses a type with no row. The operator
login uses the same table ([AAA](../aaa-tacacs.md)). Most attributes carry four
octets, or one octet or more. The others are:

| Attribute | Octets of value | Length given by |
|-----------|-----------------|-----------------|
| User-Password | 16 to 128 | RFC 2865 Section 5.2 |
| CHAP-Password | 17 | RFC 2865 Section 5.3 |
| Vendor-Specific, of any vendor | 5 or more | RFC 2865 Section 5.26 |
| CHAP-Challenge | 5 or more | RFC 2865 Section 5.40 |
| Message-Authenticator | 16 | RFC 3579 Section 3.2 |
| NAS-IPv6-Address | 16 | RFC 3162 Section 2.1 |
| Framed-Interface-Id | 8 | RFC 3162 Section 2.2 |
| Framed-IPv6-Prefix | 2 to 18 | RFC 3162 Section 2.3 |

Chargeable-User-Identity is not judged. The repository does not hold the text of
RFC 4372, which defines it, so its row states no length.

The subscriber login also judges MS-Primary-DNS-Server and
MS-Secondary-DNS-Server, four octets each (RFC 2548 Sections 2.7.6 and 2.7.7).
They are sub-attributes of a Vendor-Specific attribute, so the plugin holds their
lengths. MS-MPPE-Encryption-Policy and MS-CHAP2-Success have checks of their own.

A route text that has a right length and does not parse is another matter: Ze
skips that route and accepts the login. An attribute type Ze does not know, such
as Port-Limit or Delegated-IPv6-Prefix, refuses nothing, whatever its length. The
refusal is logged and raised under `doctor-radius-attribute-invalid`, with the
attribute, the length it had and the change to the RADIUS profile.

<!-- source: internal/component/radius/attribute_length.go -- attributeLengths, InvalidAttributeLength -->
<!-- source: internal/component/l2tp/plugins/authradius/attribute_length.go -- refuseForAttributeLength, msDNSLengths -->
<!-- test: internal/component/radius/rfc2865_attribute_length_test.go TestEveryAttributeTypeHasALength -->
<!-- test: internal/component/l2tp/plugins/authradius/rfc2865_attribute_length_test.go TestFramedIPv6PrefixOfAWrongLengthRefusesTheLogin -->
<!-- source: internal/component/l2tp/plugins/authradius/handler.go -- doRADIUS, reportAttributeRefusal -->
<!-- test: internal/component/l2tp/plugins/authradius/rfc2865_attribute_length_test.go TestAttributeOfAWrongLengthRefusesTheLogin -->
<!-- test: internal/component/l2tp/plugins/authradius/rfc2865_attribute_length_test.go TestUnreadAttributeOfAWrongLengthIsAccepted -->
<!-- test: internal/component/l2tp/plugins/authradius/rfc2865_empty_attribute_test.go TestEmptyAttributeRefusesTheLogin -->

**A PAP password over 128 octets refuses the login before a request exists.** RFC
2865 Section 5.2 limits User-Password to 128 octets. The handler answers in
`handle`, before it counts a request or starts one, so no server is asked and
none is marked down.

<!-- source: internal/component/l2tp/plugins/authradius/handler.go -- handle -->

## What every Accounting-Request carries

Ze emits the session attributes below on every subscriber Accounting-Request.
The owner ruled them unconditional by DEFAULT on 2026-09-03. An operator who
does not want one of them holds it back with `attributes exclude`, which the
next section describes; nothing turns one on, because each is already sent.

| Attribute | Type | Records | Value |
|-----------|------|---------|-------|
| Event-Timestamp | 55 | Start, Interim, Stop | Four octets, seconds since 1970-01-01 00:00 UTC (RFC 2869 Section 5.3). On the Stop, the instant service ended, even when the Stop is sent later |
| Calling-Station-Id | 31 | Start, Interim, Stop | The L2TP Calling Number AVP, or the subscriber MAC on the PPPoE relay path, or, for a PPPoE session Ze terminates, the subscriber MAC as lower-case colon-separated octets (RFC 2865 Section 5.31). Omitted when the producer has none |
| Acct-Terminate-Cause | 49 | Stop ONLY | Why the session ended, as an RFC 2866 Section 5.10 integer |
| Acct-Delay-Time | 41 | Start, Interim, Stop | How many seconds the client has been trying to send this record (RFC 2866 Section 5.2). Zero on the first attempt, updated on every retransmission |

<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- buildAcctPacket, acctSession.eventTime -->

**Acct-Delay-Time makes the accounting retransmit re-encode.** RFC 2866
Section 4.1: "if Acct-Delay-Time is included in the attributes of an
Accounting-Request then the Acct-Delay-Time value will be updated when the
packet is retransmitted, changing the content of the Attributes field and
requiring a new Identifier and Request Authenticator." So the client stamps the
delay at send time, and each retry takes a fresh Identifier and recomputes the
authenticator, which Section 3 derives from the attributes. The Access-Request
path is untouched and still replays its first buffer byte for byte, because RFC
2865 Section 2.5 asks for a new Identifier only when the attributes change and
none of an Access-Request's do.

The delay is measured from the first send attempt rather than from the session
event, which is what Section 5.2 defines: "how many seconds the client has been
trying to send this record". A constant zero becomes incorrect once a retry is
at least one second after the first attempt.

<!-- source: internal/component/radius/client.go -- Client.exchange, encodeRequest, setAcctDelayTime -->

**Acct-Terminate-Cause is on the Stop record and nowhere else.** RFC 2866
Section 5.10: "This attribute indicates how the session was terminated, and can
only be present in Accounting-Request records where the Acct-Status-Type is set
to Stop." Juniper's attribute table lists it on Interim as well. The RFC
outranks a vendor's table, so ze sends it on Stop alone.

**Class is echoed, never read.** RFC 2865 Section 5.25: the Class attribute
"SHOULD be sent unmodified by the client to the accounting server as part of
the Accounting-Request packet if accounting is supported", and "The client
MUST NOT interpret the attribute locally." `extractClass` copies every
non-empty Class of a subscriber's Access-Accept, in order, onto
`AuthMetadata.Class`, and no code reads what they say. The accountant copies
them once, when it builds the session's accounting at its first address
assignment, and `buildAcctPacket` writes each one, octets unmodified, into the
Start, every Interim-Update and the Stop. The copy is taken once because the
auth handler stores the metadata of every Access-Accept it does not refuse, a
periodic re-authentication round's included: the session keeps the Class values of the
Access-Accept it was admitted under, across a renegotiation and a
re-authentication alike. A session whose Access-Accept carried no Class sends
none. Class is not among the attributes `attributes exclude` can hold back.

<!-- source: internal/component/l2tp/plugins/authradius/extract.go -- extractClass, extractAuthMetadata -->
<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- onSessionIPAssigned, buildAcctPacket -->
<!-- source: internal/component/l2tp/session_metadata.go -- AuthMetadata -->

### The operator can hold six of them back

The owner's 2026-09-03 ruling settled the DEFAULT, not the absence of a switch.
Junos exposes `exclude` under `[edit access profile <name> radius attributes]`,
and ze copies that shape at its own profile-shaped scope, `l2tp auth radius`.
An `attributes exclude` container names an attribute and the record types it is
held back from, and an attribute nobody names is sent.

Six attributes are excludable: Calling-Station-Id (31), Event-Timestamp (55),
Acct-Delay-Time (41), Acct-Terminate-Cause (49), NAS-Port-Id (87) and
Framed-IP-Address (8). Three attributes are NOT, and the schema does not name
them: Acct-Status-Type (40) and Acct-Session-Id (44), which RFC 2866
Section 5.13 counts as "1  Exactly one instance of this attribute MUST be
present", and the NAS identity pair its Note 1 governs.

**The enum is curated, and that is the decision.** Junos 18.1R1 added a numeric
form, `standard-attribute <number>`, whose unsupported configurations "have no
effect". A number therefore accepts a line that suppresses a mandatory attribute
and answers nothing either way. A closed enum refuses the word at configuration
load, which is where the operator can still fix it.

**Each attribute's legal record types are in the SCHEMA, not in a runtime
check.** Junos does the same: its `accounting-terminate-cause` leaf accepts only
`accounting-off`. Acct-Terminate-Cause is Stop-only in ze under RFC 2866
Section 5.10, so its `packet-type` leaf-list enumerates `accounting-stop` alone
and the configuration load refuses anything else. No packet builder ever asks
whether an exclusion was permitted.

**The filter runs once per builder, on the finished list.** `buildAcctPacket`
and `buildAccessRequestAttrs` each call `attributeExclusions.filter` after the
list is assembled, rather than guarding each append. A condition per append
grows with the attribute list and lets an attribute added later miss the feature
with nothing to say so.

**Acct-Delay-Time is the exception, because ze does not append it.** RFC 2866
Section 5.2 counts the seconds the CLIENT has been trying to send, so
`radius.Client.Exchange` writes the attribute and rewrites it on each
retransmission. Its exclusion therefore travels on the packet, as
`radius.Packet.OmitAcctDelayTime`, and a record that carries the field is
replayed byte for byte the way an Access-Request is: RFC 2866 Section 4.1 asks
for a new Identifier only "if Acct-Delay-Time is included in the attributes".

<!-- source: internal/component/l2tp/plugins/authradius/exclude.go -- attributeExclusions, filter, parseAttributeExclusions -->
<!-- source: internal/component/l2tp/plugins/authradius/yang/ze-l2tp-auth-radius-conf.yang -- attributes container -->

### What each teardown path reports

The cause is a typed value on the session-down event, never text. Each teardown
site names the cause that is TRUE of its own path.

| Teardown path | Cause | RFC 2866 Section 5.10 value |
|---------------|-------|------------------------------|
| LCP reaching Closed or Stopped without an authentication-policy refusal or a no-NCP bound expiry, including the Stopped a peer's Terminate-Request leads to | User Request | 1 |
| The LCP Close Ze drives when a session that came up holds no NCP Opened for one no-NCP bound (`ncp timeout` on L2TP, 30 seconds on PPPoE), RFC 1661 Section 3.7 "the expiration of an idle-period timer", reaching Closed | Idle Timeout | 4 |
| LCP echo probes unanswered past the limit | Lost Carrier | 2 |
| A CDN whose Result Code is 1, "Call disconnected due to loss of carrier" | Lost Carrier | 2 |
| The dead-peer keepalive timeout and the exhausted retransmit budget, which are both the peer no longer answering | Lost Carrier | 2 |
| A StopCCN the peer sent, which takes every session on the tunnel with it | Lost Service | 3 |
| Idle-Timeout expired (RFC 2865 Section 5.28) | Idle Timeout | 4 |
| Session-Timeout expired (RFC 2865 Section 5.27) | Session Timeout | 5 |
| Operator `clear l2tp session`, `clear l2tp tunnel id <tid>`, `clear l2tp tunnel all`, and RADIUS Disconnect-Request (RFC 5176) | Admin Reset | 6 |
| A CDN whose Result Code is 3, "Call disconnected for administrative reasons" | Admin Reset | 6 |
| The accounting plugin stopping, or its RADIUS configuration removed, which ends service on the NAS | Admin Reboot | 7 |
| Any failure the NAS detected: negotiation timeout, auth rejection, NCP refusal, an ioctl error, a channel fd that closed or failed to read, a refused StartSession, a message ze refused during tunnel or session setup, a kernel setup failure | NAS Error | 9 |
| A CDN carrying any other Result Code, and a CDN ze could not parse | NAS Error | 9 |
| A PADT the PPPoE subscriber sent: `handlePADT` records the cause on the admission before it stops PPP | User Request | 1 |
| The PPP driver stopping a running session on purpose, including an authentication-policy refusal before LCP Opened (not a received PADT, which the row above reports) | NAS Request | 10 |

These are session-down event causes. The pre-Opened policy-refusal row does
not imply an Accounting-Stop record before authentication. The two Idle
Timeout rows are different timers: the RADIUS Idle-Timeout attribute, and the
no-NCP bound, which ends a session that carries no network protocol. The same
bound expiring before the session came up is a negotiation timeout, NAS Error.
<!-- source: internal/component/l2tp/ppp/session_run.go -- applyTransition -->
<!-- source: internal/component/l2tp/ppp/ncp_bound.go -- closeIdleLink -->

**A peer's LCP Terminate-Request reaches that row since 2026-09-20.** RFC 1661
puts Opened plus RTR into Stopping with the Restart counter zeroed, and ze's
FSM table says exactly that. The counter and its one-shot Restart timer now
exist: `applyTransition` performs irc and zrc, and the timer's expiry raises
TO-, which runs tlf and carries the session to Stopped. There tlf is what RFC
1661 Section 4.4 says it is: "the lower layer is no longer needed for the
link." The session emits its one down event at that moment, with User Request,
so the L2TP reactor sends the CDN (or the PPPoE subsystem the PADT) and the
Stop record carries User Request. The session goroutine does not end yet:
until the lower layer's teardown closes the channel, it still answers a new
Configure-Request, because RFC 1661 Section 4.3 says of RTR: "The
implementation MUST be prepared to receive a new Configure-Request without
network administrator intervention." A renegotiation that reaches Opened in
that window ends the session instead of starting authentication over a
transport being torn down, and no path reports a second down event, so the
wait in Stopped is bounded by the teardown ze itself started. The echo timer
no longer decides a peer-driven teardown, so the cause it used to report, Lost
Carrier, is gone from that path.

<!-- source: internal/component/l2tp/ppp/session_run.go -- applyTransition, handleRestartTimeout, sessionEndedAt, signalLayerFinished, sendEvent -->

**A path ze cannot attribute reports NAS Error, never a guess.** RFC 2866
Section 5.10 defines eighteen causes; ze names the nine above and no others,
because a cause it cannot source would land in an operator's billing store as a
fact. A cause of zero reaching the encoder is reported as NAS Error for the
same reason.

**Two of the twelve CDN Result Codes translate, and the rest report NAS
Error.** RFC 2661 Section 4.4.2 defines the CDN codes, and only its 1 and its 3
state something RFC 2866 Section 5.10 also states. Every other code describes a
call the LAC could not place: "Invalid destination", "Call failed due to
detection of a busy signal", "Call was not established within time allotted by
LAC". Code 2 defers its reason to an Error Code AVP whose values are protocol
and message-format errors. None of those is a Section 5.10 cause, so ze reports
the general value rather than picking the nearest-looking specific one.

**A peer StopCCN reports Lost Service whatever Result Code it carried.** RFC
2866 Section 5.10 defines Lost Service as "Service can no longer be provided;
for example, user's connection to a host was interrupted", and that is a
statement about ze rather than about the peer's intent: the tunnel those
sessions were carried on is gone. Reading the peer's StopCCN Result Code into
the subscriber's billing record would claim to know why the far end went away.

**The event fires on both teardown halves now.** A locally initiated teardown
used to remove the session from the tunnel map and emit nothing, so the PPP
event that followed found no session and returned. RADIUS then sent no
Accounting-Stop for a session-timeout, an idle-timeout, an operator clear or a
CoA-Disconnect, and the pool and the shaper never heard either. Exactly one of
the two paths emits, because both look the session up under `tunnelsMu` before
they emit.

**One removal point queues the event, so no teardown path can be silent.**
`removeSession` is the only place a session leaves a tunnel, and it performs
every obligation the removal carries: it cancels the two timers, drops the
session metadata, queues the kernel teardown when the session held kernel
resources, fails a call still waiting on an RPC, and queues the session-down
with the username and the cause read off the session struct it is about to
drop. `clearSessions` runs it for every session on a tunnel that ended. The
reactor drains both lists with `drainPendingTeardowns` while it still holds
`tunnelsMu`, and the drain takes the tunnel's order ticket for the batch. The
reactor delivers the batch after it unlocks, in that ticket's turn: a reader
runs on the delivering goroutine, and a reader run under the lock would hold
every state change of the reactor behind it. A reader must not cause a
publication for the same tunnel from its handler, because that publication
would wait behind the ticket its caller holds
(`subscriber-session-model.md`, "The order of one L2TP session's
notifications").

The username is read at removal rather than after, because it lives only on the
session struct the removal drops: a read taken later returns an empty string,
which reaches RADIUS as a Stop record with no User-Name.

This replaced three rounds of per-site collection. The PPP-driven teardown
emitted and the operator session teardowns did not; the operator session
teardowns were fixed and the operator tunnel teardown was not; the operator
paths were all fixed and the peer-driven ones were not. Each round left the
route observer working, which is why each round looked correct
(`plan/journal/guard-added-to-one-half-of-a-pair.md`, 2026-09-04).

<!-- source: internal/component/l2tp/events/terminate_cause.go -- TerminateCause -->
<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- acctRetirement.stopDetached -->
<!-- source: internal/component/l2tp/session.go -- removeSession, clearSessions, drainPendingTeardowns -->
<!-- source: internal/component/l2tp/session_fsm.go -- terminateCauseForCDN, handleCDN -->
<!-- source: internal/component/l2tp/teardown.go -- teardownTunnelByID, teardownSessionOnTunnel, teardownCapturedSession, deliverSessionDowns -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- fail, the LCP and echo emitters -->

**Calling-Station-Id crosses three boundaries, and it used to cross none.**
`parseICRQ` read attribute 22 off the wire and dropped it. The value now lands
on the L2TP session, rides the session-ip-assigned event, and is stored on the
accounting session, which repeats it in every record of that session.

An absent value sends NO attribute. RFC 2865 Section 5: "Text of length zero
(0) MUST NOT be sent; omit the entire attribute instead." `AppendTextAttr` is
the one place that rule is written, so every text attribute obeys it.

<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- buildAcctPacket, acctNow, acctSession -->
<!-- source: internal/component/l2tp/session_fsm.go -- handleICRQ, parseICRQ -->
<!-- source: internal/component/l2tp/events/events.go -- SessionIPAssignedPayload -->

**Framed-IP-Netmask is not applied to the PPP interface.** PPP is point to
point, so the netmask only matters for delegated-prefix routing. That belongs
with the IPv6 pool work, not here.

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| accel-ppp 1.14.0 sends NAS-Port-Type Virtual in the RADIUS requests of a PPPoE, L2TP or PPTP session, and Ethernet only for an IPoE session. | https://github.com/accel-ppp/accel-ppp 1.14.0 accel-pppd/radius/req.c __rad_req_alloc | verified: read the `CTRL_TYPE_IPOE` branch and its else branch at tag 1.14.0 | 2026-11-28 |
| accel-ppp 1.14.0 checks Idle-Timeout once a minute: when a session has an idle timeout, ap_session_activate arms ap_session_timer with a 60000 ms period; ap_session_read_stats moves the session's last-activity time to now whenever its receive byte count changed since the previous read; and ap_session_timer ends the session once that last-activity time is at least the Idle-Timeout old, so a session can stay idle up to about a minute past the limit. | https://github.com/accel-ppp/accel-ppp 1.14.0 accel-pppd/session.c ap_session_activate, https://github.com/accel-ppp/accel-ppp 1.14.0 accel-pppd/session.c ap_session_timer, https://github.com/accel-ppp/accel-ppp 1.14.0 accel-pppd/session.c ap_session_read_stats | verified: read the three functions at tag 1.14.0 | 2026-11-29 |
| accel-ppp sets a PPPoE session's Calling-Station-Id to the client's MAC address from its discovery frame, written as six colon-separated hex octets in lower case unless `sid-uppercase` is set and prefixed with the interface name only when `ifname-in-sid` asks for it, and sends it in every RADIUS request of the session. | https://github.com/accel-ppp/accel-ppp master 06f64b1 (2026-03-16, CMakeLists.txt version 1.14.0) accel-pppd/ctrl/pppoe/pppoe.c allocate_channel, accel-pppd/radius/req.c __rad_req_alloc | verified: read the `calling_station_id` formatting in allocate_channel, the defaults `conf_sid_uppercase = 0` and `conf_ifname_in_sid`, and the Calling-Station-Id attribute __rad_req_alloc adds, at 06f64b1 | 2026-11-29 |
| accel-ppp ends a PPPoE session whose client sent a PADT with Acct-Terminate-Cause User-Request: pppoe_recv_PADT schedules disconnect for the connection whose session id and MAC match, disconnect calls ap_session_terminate with TERM_USER_REQUEST, and rad_acct_stop writes TERM_USER_REQUEST as User-Request. | https://github.com/accel-ppp/accel-ppp master 06f64b1 (2026-03-16, CMakeLists.txt version 1.14.0) accel-pppd/ctrl/pppoe/pppoe.c pppoe_recv_PADT and disconnect, accel-pppd/radius/acct.c rad_acct_stop | verified: read the three functions at 06f64b1 | 2026-11-29 |
| accel-ppp labels a PPPoE session's RADIUS requests with fields of its own session record: __rad_req_alloc sends NAS-Port as the session's PPP unit index (`ses->unit_idx`) when the session has one, and NAS-Port-Id as the session's interface name (`ses->ifname`) when `conf_nas_port_id_in_req` is set and the name is not empty; rad_req_acct_fill sends Acct-Session-Id as the session's `ses->sessionid` with no condition. | https://github.com/accel-ppp/accel-ppp master 06f64b1 (2026-03-16, CMakeLists.txt version 1.14.0) accel-pppd/radius/req.c __rad_req_alloc and rad_req_acct_fill | verified: read the NAS-Port, NAS-Port-Id and Acct-Session-Id attribute additions and their conditions at 06f64b1; how `unit_idx`, `ifname` and `sessionid` are assigned was not read | 2026-11-29 |

## Native accounting wire proof

`test/l2tp/radius-acct-wire.ci` uses real kernel PPPoL2TP, CHAP and IPCP.
The peer compares the RADIUS server's decoded Accounting-Start address with
the address it negotiated, `10.99.7.10`. It keeps answering LCP echo probes
while waiting for the configured 60-second Interim-Update. Only after checking
that record does it deliberately stop answering, so the Stop must report Lost
Carrier. Every record's timestamp, calling number and delay are checked, and
Start and Interim must carry no termination cause.

The fixture's SCCRQ exchange releases its socket deadlines before returning a
successful reply. Those deadlines bound the handshake, not the subscriber
session. Leaving its 250-millisecond write deadline installed lets fast CHAP and
IPCP exchanges succeed but prevents subsequent echo replies from reaching ze,
tearing the call down before the accounting checks reach Interim.

<!-- source: internal/test/fixture/tunnel_fixture_l2tp.go -- tunnelL2TPExchange -->
<!-- source: internal/test/fixture/tunnel_fixture_l2tp_ppp.go -- tunnelL2TPRadiusAccountingPeer, checkRadius, handleAccountingPacket -->

## Consequences worth knowing

- `AuthMetadata` is the canonical carrier for RADIUS profile data. A new
  attribute such as Delegated-IPv6-Prefix extends that struct, as Class did.
- Named pools are available to any feature that needs pool selection, not only
  to Framed-Pool.
- The pool handler's from-pool flag names a current bitmap reservation.
  A RADIUS address inside a configured range reserves that pool and returns
  its slot at teardown. An external assignment consumes no bitmap slot.
<!-- source: internal/component/l2tp/plugins/pool/radius.go -- reserveRADIUSAddressLocked -->
<!-- source: internal/component/l2tp/plugins/pool/reload.go -- releaseAddressLocked -->

## Traps this code exists to avoid

**The metadata key is the canonical subscriber ID.** An L2TP tunnel/session
pair and a PPPoE interface/session pair can be numerically equal. The existing
subscriber ID keeps those transports separate. Transports supply it through
PPP authentication and address requests; metadata readers and teardown use
the same ID. Missing identities are refused and reported through doctor.
<!-- source: internal/component/l2tp/session_metadata.go -- StoreSessionMetadata, LoadSessionMetadata, ClearSessionMetadata -->
<!-- source: internal/component/l2tp/subscriber/id_required.go -- RequireID -->

The RADIUS provider also checks identity when called directly, before its
no-auth shortcut. A missing ID receives a synchronous refusal without invoking
the response callback. A no-auth request with a valid opaque ID remains
accepted synchronously.
<!-- source: internal/component/l2tp/plugins/authradius/handler.go -- handle -->
<!-- source: internal/component/l2tp/subscriber/session.go -- PPPKey -->

**The two timeout entry points have opposite locking rules.** Cancelling must
happen while the tunnel lock is held, inside teardown. Starting must NOT hold
that lock, because the new goroutine can immediately call teardown by session
id, which deadlocks.

**A repeated start keeps the running timers.** RFC 2865 Section 5.27 names no
start point, and Ze counts Session-Timeout from the session's first
activation. `startSessionTimeouts` arms each timer once per network lifetime:
a second call for the same lifetime keeps the goroutine already running, and
with it the deadline, so a session holds at most one session timer and one
idle timer. An established session's LCP renegotiation keeps its network
lifetime, so it restarts neither. `cancelSessionTimeouts` ends both timers
with the lifetime, and the next lifetime arms its own.
<!-- source: internal/component/l2tp/session_timeout.go -- startSessionTimeouts, cancelSessionTimeouts -->

**A PPPoE session runs the same Session-Timeout and Idle-Timeout timers.** The
PPPoE subsystem arms them at the session's first activation through
`StartSubscriberTimeouts`, which runs the `expireSessionTimeout` and the
`watchIdleTimeout` the L2TP reactor runs, and stops them when the subscriber
session is withdrawn. The idle timer reads the receive counter of the
session's pppN through `ReadIfaceRXBytes`, which `onSessionUp` passes in. A
counter it cannot read is handled as on L2TP: it ends nothing and raises
`doctor-l2tp-idle-counter-unread` once per run of failed reads. On expiry PPP
stops with the timer's cause recorded, so the Accounting-Stop carries Session
Timeout (5) or Idle Timeout (4). On both transports the idle timer reads the
counter every second (every half second for an Idle-Timeout of 1), so no
connection stays idle past the limit. The timers are keyed by the canonical
subscriber ID, so an L2TP and a PPPoE session with equal numeric labels each
arm the timers of their own Access-Accept, and stopping one leaves the
other's running.
<!-- source: internal/component/l2tp/subscriber_timeout.go -- StartSubscriberTimeouts, expireSessionTimeout -->
<!-- test: internal/component/l2tp/rfc2865_session_timeout_test.go TestSessionTimeoutsKeyedOnSubscriberSession -->
<!-- source: internal/component/l2tp/session_timeout.go -- watchIdleTimeout, idleCounter -->
<!-- source: internal/component/l2tp/pppoe/subsystem.go -- onSessionUp -->

**Metadata must be cleared on BOTH teardown paths.** Session teardown and tunnel
teardown each reach the store. Missing either one leaks map entries.

**A late Access-Accept stores no profile.** A subscriber can disconnect while
the RADIUS server decides, and teardown clears the profile only once. A PPPoE
session ID is free again as soon as its session ends, so a profile stored after
that clear would reach the next subscriber on the same ID: its rate and CoS,
its addresses and pool, its timeouts and its Class. `StoreProfile` stores only
while the login still waits for its answer, and holds the two mutexes that end
that wait: PPP retires the wait before it publishes the end of the session, and
the L2TP reactor cancels the attempt before it clears. A profile is therefore
either stored before the clear or refused, and the handler logs the refusal.
<!-- source: internal/component/l2tp/ppp/request.go -- StoreProfile -->
<!-- source: internal/component/l2tp/ppp/session_control.go -- whileNotCanceled, Cancel -->
<!-- source: internal/component/l2tp/plugins/authradius/handler.go -- doRADIUS -->
<!-- test: internal/component/l2tp/plugins/authradius/late_accept_test.go TestLateAcceptStoresNoProfile -->
<!-- test: internal/component/l2tp/ppp/profile_store_test.go TestStoreProfileHoldsOffTheEndOfTheSession -->

**An original login starts with no profile.** LCP can restart after an
Access-Accept and before the network phase starts. The session then logs in
again, perhaps under another name, and no teardown ran in between.
`l2tp.RegisterAuthHandler` therefore wraps every login handler, RADIUS and the
local users alike, and clears the stored profile when an original login arrives,
before the handler reads it. The new Access-Accept can carry no profile, a
session that now has no authentication asks no server, and a reload can have
removed RADIUS since the first login. Without the clear, the session would keep
the address, rate, time limit and Class of the first login. A PPPoE login that a
realm relay takes reaches no handler, because its LNS decides it. A periodic
re-authentication is not an original login, so it keeps the profile when its
answer carries none or refuses it. `EventAuthRequest.OriginalLogin` tells the
two apart: PPP sets it while no network phase has started and the session has
never been up.
<!-- source: internal/component/l2tp/ppp/request.go -- OriginalLogin -->
<!-- source: internal/component/l2tp/ppp/auth.go -- awaitAuthDecision -->
<!-- source: internal/component/l2tp/handler_registry.go -- RegisterAuthHandler, clearEarlierProfile -->
<!-- test: internal/component/l2tp/ppp/original_login_test.go TestLoginAfterLCPRestartBeforeSessionUpIsOriginal -->
<!-- test: internal/component/l2tp/plugins/authradius/relogin_profile_test.go TestOriginalLoginWithoutRADIUSClearsTheEarlierProfile -->
<!-- test: internal/component/l2tp/plugins/authradius/relogin_profile_test.go TestOriginalLoginClearsTheEarlierProfile -->
<!-- test: internal/component/l2tp/plugins/authradius/relogin_profile_test.go TestPeriodicLoginKeepsTheProfile -->

**Filter-Id rate accepts two spellings.** RADIUS servers vary, so both
`rate:20mbit/5mbit` and the bare `20mbit/5mbit` parse. The prefix is optional.

**One function reads them, for every caller.** `traffic.ParseFilterIDRate` is
that function. The shaper reads the Access-Accept Filter-Id through it and the
CoA listener reads the CoA-Request Filter-Id through it, so a value the NAS
accepts at login is a value it accepts in a change of authorization. The CoA
listener open-coded a `ParseRateBps` call over the whole string until
2026-09-06, which accepted `rate:10mbit` and answered CoA-NAK to
`rate:20mbit/5mbit`. Named `policy shaper` selection via multi-valued
`Filter-Id = "shaper:<name>"` (through `coreshaper.ParseFilterID`) coexists
with `"cos:<profile>"`, while direct WISPr attributes use standard FreeRADIUS
`dictionary.wispr` numbering under Vendor 14122 (`WISPr-Bandwidth-Max-Up` Type
7 and `WISPr-Bandwidth-Max-Down` Type 8, 4-octet `uint32` bps) in both
Access-Accept and CoA-Request.

<!-- source: internal/component/traffic/filterid_rate.go -- ParseFilterIDRate -->
<!-- source: internal/component/l2tp/plugins/authradius/extract_vsa.go -- extractWISPrRates -->
<!-- source: internal/component/l2tp/plugins/authradius/coa.go -- readCoAChange, validateCoAShaperMode -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| RADIUS Access-Accept and CoA select a named subscriber rate policy via multi-valued `Filter-Id` `"shaper:<name>"` (coexisting with `"cos:<profile>"`) or pass direct speeds via existing `Filter-Id` `"rate:..."`, `Mikrotik-Rate-Limit` VSA, or `WISPr-Bandwidth-Max-Down` (Vendor 14122, Type 7) and `WISPr-Bandwidth-Max-Up` (Vendor 14122, Type 8) VSAs. Unknown policy names, backend-incompatible modes, and conflicting rate/shaper attributes in one packet are refused (CoA-NAK 407; Access-Accept rate install refused before forwarding opens). | Requiring a named `policy shaper` for every subscriber speed when RADIUS passes direct speeds; omitting `WISPr-Bandwidth-Max-Down`/`WISPr-Bandwidth-Max-Up` support from Access-Accept or CoA; accepting an unknown policy name, an incompatible backend mode, or both `shaper:<name>` and an explicit rate in the same RADIUS packet; or letting a failed Access-Accept shaper policy forward unpoliced. | plan/records/ruling-policy-shaper-subscriber-rates.md, plan/post-release/features/spec-pppoe-vpp-dataplane.md | 2026-12-30 |
