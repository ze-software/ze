# Text Format Specification

The text format is the high-performance IPC encoding for engine-to-plugin event delivery.
It is used by bgp-rs on the route-server hot path. Other plugins can use JSON or structured in-process callbacks.

Source of truth: text formatters in `internal/component/bgp/format/`, parser functions in `internal/component/bgp/plugins/rs/server_text.go`, and shared token definitions in `internal/component/bgp/textparse/`.
<!-- source: internal/component/bgp/format/text.go -- AppendOpen, AppendNotification, AppendKeepalive, AppendRouteRefresh -->
<!-- source: internal/component/bgp/format/text_human.go -- appendFilterResultText, appendAttributesText -->
<!-- source: internal/component/bgp/plugins/rs/server_text.go -- quickParseTextEvent, parseTextNLRIOps -->
<!-- source: internal/component/bgp/textparse/keywords.go -- keyword constants and aliases -->

## Current Format

### Message Headers

All parsed text events start with `peer <address> remote as <asn>`. State events dispatch directly on `state`; BGP message events include direction, type, and message ID after the ASN.
<!-- source: internal/component/bgp/format/text.go -- AppendOpen, AppendNotification, AppendKeepalive, AppendRouteRefresh -->
<!-- source: internal/component/bgp/format/text_human.go -- appendFilterResultText -->
<!-- source: internal/component/bgp/format/text_human.go -- appendStateChangeText -->

| Shape | Layout | Used by |
|-------|--------|---------|
| State | `peer <address> remote as <asn> state <state> [reason <reason>] [initial-replay <receipt>] [session-generation <n>]` | State change events |
| Message | `peer <address> remote as <asn> <direction> <type> <msgid> <body...>` | UPDATE, OPEN, NOTIFICATION, KEEPALIVE, REFRESH, BORR, EORR |
<!-- source: internal/component/bgp/format/text_human.go -- appendStateChangeText, appendFilterResultText -->
<!-- source: internal/component/bgp/format/text.go -- AppendOpen, AppendNotification, AppendKeepalive, AppendRouteRefresh -->

Direction is `received` or `sent`. Message ID is a monotonically increasing integer per peer session for BGP wire messages.

`remote as` always names the peer's AS, in every event and in both directions.
A dynamic peer's AS is known only once its OPEN is negotiated, so an event of
its OPEN exchange (the sent OPEN, a NOTIFICATION sent in OpenSent) reads
`remote as unknown`, never AS 0. The OPEN body's `asn` is the OPEN's own My
Autonomous System, the sender's: Ze's own AS on a sent OPEN, the peer's on a
received one.
<!-- source: internal/component/bgp/format/session_events.go -- appendRemoteASText -->
<!-- source: internal/component/bgp/reactor/reactor_api.go -- OnPeerEstablished, OnPeerClosed -->

`initial-replay` is an opaque nonzero Session receipt captured when the state
event is produced. A peer-up readiness reporter carries that same decimal value
in `request peer <address> plugin session ready session <receipt>`, even when it
has no routes to replay. It must not fetch a replacement Session's receipt when
its work finishes. Readers that do not report readiness read the value after
`state`; the state is not necessarily the last token. The suffix is omitted
when no Session receipt exists.

`session-generation` appears on a down only. It is the nonzero decimal forward
generation of the session the down ended, captured when that session closed,
so a down read after a reconnect still names the old session. A forwarding
plugin (`bgp-rs`, `bgp-rr`) stamps the departure it sends for that down with
the same value as `recovery-generation` route metadata, and the engine owes
only routes written by that session or an older one of the source
(`docs/architecture/plugin/rib-storage-design.md`, "Source-DOWN replacement and sent ordering").
The engine refuses a departure that names no generation rather than reading
it as any session.
<!-- source: internal/component/bgp/reactor/peer_close.go -- sessionClose -->
<!-- source: internal/component/bgp/plugins/cmd/update/recovery.go -- recoveryFromMeta -->
<!-- source: internal/component/bgp/format/text_human.go -- appendStateChangeText -->

This is Ze's native IPC format, not the ExaBGP script protocol. The ExaBGP
bridge consumes Ze JSON events and uses its own compatibility encoder to write
`neighbor <address> up` or `neighbor <address> down - <reason>`; it does not
forward this bookkeeping suffix.

### BNF Grammar

```
<message>       ::= <state-event> | <message-event>
<state-event>   ::= "peer" <address> "remote" "as" <remote-as> "state" <state-value> [<reason>] [<initial-replay>] [<session-generation>] LF
<message-event> ::= "peer" <address> "remote" "as" <remote-as> <direction> <type> <msgid> <body> LF

<direction>     ::= "received" | "sent"
<type>          ::= "update" | "open" | "notification" | "keepalive" | "refresh" | "borr" | "eorr"
<state-value>   ::= "up" | "down"
<reason>        ::= "reason" <token>
<initial-replay> ::= "initial-replay" <uint64-decimal>
<session-generation> ::= "session-generation" <uint64-decimal>

<update-body>   ::= <attribute>* (<nlri-section> | <nlri-error>)* | <empty>
<nlri-section>  ::= ["next" <address>] "nlri" <family> [<path-info>] <action> <nlri-token>+
<nlri-error>    ::= ["next" <address>] "nlri-error" <family> <action> <reason-token> "raw" <hex>
<path-info>     ::= "info" <path-id>
<action>        ::= "add" | "del"
<family>        ::= <afi> "/" <safi>
<reason-token>  ::= <non-whitespace-token>

<attributes>    ::= <attribute>*
<attribute>     ::= <origin> | <as-path> | <next-hop> | <med> | <local-pref>
                   | <community> | <large-community> | <extended-community> | <unknown-attr>

<origin>        ::= "origin" ("igp" | "egp" | "incomplete")
<as-path>       ::= "path" <asn> ("," <asn>)*
<next-hop>      ::= "next" <address>
<med>           ::= "med" <integer>
<local-pref>    ::= "pref" <integer>
<community>     ::= "s-com" <community-value> ("," <community-value>)*
<large-community>    ::= "l-com" <lc-value> ("," <lc-value>)*
<extended-community> ::= "x-com" <hex> ("," <hex>)*
<unknown-attr>  ::= "attr-" <code> <space> <hex>

<remote-as>     ::= <asn> | "unknown"
<open-body>     ::= "asn" <asn> "router-id" <address> "hold-time" <seconds> <capability>*
<capability>    ::= "cap" <code> <name> [<value>]

<notification-body> ::= "code" <integer> "subcode" <integer> "code-name" <name> "subcode-name" <name> "data" <hex>

<keepalive-body> ::= (nothing after msgid)

<refresh-body>  ::= "family" <family>
```
<!-- source: internal/component/bgp/format/text.go -- AppendOpen, AppendNotification, AppendKeepalive, AppendRouteRefresh -->
<!-- source: internal/component/bgp/format/text_human.go -- appendFilterResultText, appendTextNLRIError, appendAttributesText -->
<!-- source: internal/component/bgp/textparse/keywords.go -- KWOrigin, ShortPath, ShortNext, ShortPref, ShortSCom, ShortLCom, ShortXCom, ShortInfo, KWNLRIError, KWRaw -->
<!-- source: internal/component/bgp/plugins/rs/server_text.go -- parseTextNLRIOps, consumeTextNLRIError -->

### Attribute Formats

All verified against `appendAttributeText` in `internal/component/bgp/format/text_human.go`. Text output uses short aliases.

| Attribute | Keyword (output) | Long form | Format | Delimiter |
|-----------|-------------------|-----------|--------|-----------|
| ORIGIN | `origin` | — | `origin igp` | scalar |
| AS_PATH | `path` | `as-path` | `path 65001,65002` | comma-separated |
| NEXT_HOP | `next` | `next-hop` | `next 192.0.2.1` | scalar |
| MED | `med` | — | `med 100` | scalar |
| LOCAL_PREF | `pref` | `local-preference` | `pref 200` | scalar |
| COMMUNITY | `s-com` | `community` | `s-com 65001:100,65002:200` | comma-separated |
| LARGE_COMMUNITY | `l-com` | `large-community` | `l-com 65001:1:2,65002:3:4` | comma-separated |
| EXT_COMMUNITY | `x-com` | `extended-community` | `x-com 0002000a0b0c0d0e` | comma-separated hex |
| Unknown | `attr-<code>` | — | `attr-42 deadbeef` | scalar hex |
<!-- source: internal/component/bgp/format/text_human.go -- appendAttributeText, appendAttributesText -->

Note: keywords are singular (`s-com`, not `communities`). Lists use comma separation (no brackets, no spaces in values).
Shared keyword constants defined in `textparse/keywords.go`. The alias `e-com` is accepted as input but the formatter always outputs `x-com`.
<!-- source: internal/component/bgp/textparse/keywords.go -- ShortXCom, aliasToCanonical -->

### NLRI String Formats

Each NLRI type implements `String()` for display. The table below describes
those display strings, read from the named methods. Native UPDATE events use
`appendTextFamilyNLRIs` instead: plain INET routes keep compact prefixes,
ADD-PATH identifiers use the section's `info` pair, and complex routes use
`raw <hex>` for one native payload without its Path Identifier.
<!-- source: internal/component/bgp/format/text_human.go -- appendTextFamilyNLRIs, appendTextNativeNLRI -->

| Type | Format | Optional Fields | Source |
|------|--------|-----------------|--------|
| IPv4/IPv6 unicast | `10.0.0.0/24` | none | `nlri/inet.go` |
| IPv4/IPv6 unicast, ADD-PATH negotiated | `10.0.0.0/24` | none: the path identifier is not printed | `nlri/inet.go` |
| VPN | `rd 65000:100 prefix 10.0.0.0/24 label 1000` | label, path-id | `nlri/vpn/types.go` |
| Labeled unicast | `prefix 10.0.0.0/24 label 1000` | label, path-id | `nlri/labeled/types.go` |
| EVPN Type1 | `ethernet-ad rd X esi Y etag Z` | label | `nlri/evpn/types.go` |
| EVPN Type2 | `mac-ip rd X mac Y ip Z` | ip, etag, label | `nlri/evpn/types.go` |
| EVPN Type3 | `multicast rd X ip Y` | etag | `nlri/evpn/types.go` |
| EVPN Type4 | `ethernet-segment rd X esi Y ip Z` | none | `nlri/evpn/types.go` |
| EVPN Type5 | `ip-prefix rd X prefix Y` | esi, etag, gateway, overlay-index, label | `nlri/evpn/types.go` |
| EVPN unknown | `evpn-type<N>` | none | `nlri/evpn/types.go` |
| FlowSpec | `flow destination-ipv4 10.0.0.0/24 port ==80` | varies by components | `nlri/flowspec/types.go` |
| VPLS | `rd X ve-id Y label Z` | none | `nlri/vpls/types.go` |
| MVPN | `source-active rd 65000:100` | rd (conditional) | `nlri/mvpn/types.go` |
| RTC | `origin-as X rt Y` or `default` | default case has no sub-keys | `nlri/rtc/types.go` |
| MUP | `isd rd 65000:100` | rd (conditional) | `nlri/mup/types.go` |
<!-- source: internal/core/bgp/nlri/inet.go -- INET.String -->
<!-- source: internal/component/bgp/plugins/nlri/vpn/types.go -- String -->
<!-- source: internal/component/bgp/plugins/nlri/evpn/types.go -- String -->
<!-- source: internal/core/bgp/nlri/flowspec/types.go -- String -->
<!-- source: internal/component/bgp/plugins/nlri/labeled/types.go -- String -->
<!-- source: internal/component/bgp/plugins/nlri/vpls/types.go -- String -->
<!-- source: internal/component/bgp/plugins/nlri/mvpn/types.go -- String -->
<!-- source: internal/component/bgp/plugins/nlri/rtc/types.go -- String -->
<!-- source: internal/component/bgp/plugins/nlri/mup/types.go -- String -->

A field name is followed by a space and then its value. No `set` keyword sits between the two. FlowSpec match operators (`==`, `>=`, `!=`) pass through as part of the value token.

A label stack of more than one label prints as a comma-separated list, `label 1000,2000`. VPN and labeled unicast carry RFC 3032 Section 2.1 stack entries. EVPN Type 2 carries one or two label fields; Type 5 carries exactly one. `String()` prints the 20-bit label of each entry through `nlri.LabelValue`. The traffic class and bottom-of-stack bits are kept on the wire and are not printed. EVPN Type 1 carries exactly one three-octet label field, including the zero value required for per-ES routes; its received low bits are preserved without requiring a bottom-of-stack bit.
<!-- source: internal/core/bgp/nlri/rd.go -- LabelValue -->

`path-id <id>` appears in VPN and labeled-unicast display strings only when
the NLRI carries a Path Identifier. RFC 7911 Section 3 gives the field four
octets and reserves no value, so zero is an identifier like any other. The
types record presence independently of the identifier's value. `INET.String`
prints the prefix alone; native UPDATE events preserve an INET route's
identifier in `nlri <family> info <id> add|del <prefix>`, including zero.
<!-- source: internal/component/bgp/format/text_human.go -- appendTextFamilyNLRIs -->
<!-- source: internal/core/bgp/nlri/inet.go -- INET.String -->

MVPN prints a route type name from RFC 6514 Section 4, such as `source-active` or `shared-tree-join`, and `type(<N>)` for a route type it does not name. It adds `rd <rd>` for route types whose RFC 6514 wire layout carries a leading Route Distinguisher (types 1, 2, 3, 5, 6, and 7) when the route body holds a valid Route Distinguisher. Route types 1 to 3 keep their body as octets and ze still reads the Route Distinguisher at the front of it; Leaf A-D route type 4 opens with a variable Route Key and carries no Route Distinguisher of its own (RFC 6514 Section 4.4), so it prints `leaf-ad` with no `rd`.
<!-- source: internal/component/bgp/plugins/nlri/mvpn/types.go -- MVPN.String, MVPN.parseBody -->

MUP prints a route type name from draft-ietf-bess-mup-safi, one of `isd`, `dsd`, `t1st` and `t2st`, and `type(<N>)` for any other route type. It adds `rd <rd>` only for a route type ze decodes, which is these four under architecture type 3gpp-5G. Every other pair of architecture type and route type prints the route type name alone. Ze keeps the octets of such a route and does not read them.
<!-- source: internal/component/bgp/plugins/nlri/mup/types.go -- MUP.String, MUP.parseBody -->
<!-- source: internal/component/bgp/plugins/nlri/mup/rfc7606.go -- MUPRouteType.Implemented -->

The MUP plugin supplies a BGP control-plane role: explicit route origination,
NLRI decoding, and received-route propagation. It does not instantiate N3RAN
routing instances or perform the user-plane PE's Type 2 ST resolution. The
DSD/ISD selection rules in draft-ietf-bess-mup-safi Section 3.3.12 apply to a
speaker acting as that PE: Direct Segment communities select matching DSD
routes, Interwork Segment communities select matching ISD routes, and routes
without a MUP community select the default ISD segment. These procedures are
not supplied by the control-plane role; MUP non-CIDR routes do not enter the
system IP FIB.

On the decoding path, extension TLV applicability remains route-specific.
ST2-only Session, Interwork Endpoint, and Source Endpoint TLVs do not override
the mandatory fields of an ST1 route, nor are their values interpreted as ST1
addresses. Their enclosing TLV framing must still be valid.
<!-- source: internal/component/bgp/plugins/nlri/mup/types.go -- MUP.parseBody -->
<!-- source: internal/component/sysrib/sysrib.go -- processEvent -->

The Source column above is relative to `internal/component/bgp/plugins/`, and `nlri/inet.go` is relative to `internal/core/bgp/`.

### Address Family Names

Format: `<afi>/<safi>` — always slash-separated, lowercase.

| Family | String |
|--------|--------|
| IPv4 Unicast | `ipv4/unicast` |
| IPv6 Unicast | `ipv6/unicast` |
| IPv4 VPN | `ipv4/mpls-vpn` |
| IPv6 VPN | `ipv6/mpls-vpn` |
| IPv4 FlowSpec | `ipv4/flowspec` |
| IPv6 FlowSpec | `ipv6/flowspec` |
| L2VPN EVPN | `l2vpn/evpn` |
| L2VPN VPLS | `l2vpn/vpls` |
| IPv4 Labeled | `ipv4/nlri-mpls` |
| IPv6 Labeled | `ipv6/nlri-mpls` |
| IPv4 RTC | `ipv4/rtc` |
<!-- source: internal/component/bgp/message/family.go -- builtinFamilies -->
<!-- source: internal/component/bgp/message/register_families.go -- registerBuiltinFamilies -->

### Complete Current Format Examples

All examples below use the current uniform header and UPDATE body shape.

```
peer 10.0.0.1 remote as 65001 state up initial-replay 42

peer 10.0.0.1 remote as 65001 state down

peer 10.0.0.1 remote as 65001 state down reason tcp-failure session-generation 3

peer 10.0.0.1 remote as 65001 received update 1 origin igp path 65001,65002 pref 100 next 10.0.0.1 nlri ipv4/unicast add 192.168.1.0/24

peer 10.0.0.1 remote as 65001 received update 2 nlri ipv4/unicast del 172.16.0.0/16

peer 10.0.0.1 remote as 65001 received update 3

peer 10.0.0.1 remote as 65001 sent open 42 asn 65000 router-id 1.1.1.1 hold-time 90

peer 10.0.0.1 remote as 65001 received open 5 asn 65001 router-id 10.0.0.1 hold-time 180 cap 1 multiprotocol ipv4/unicast cap 65 asn4 65001 cap 2 route-refresh

peer 10.0.0.1 remote as 65001 sent notification 42 code 6 subcode 2 code-name Cease subcode-name Administrative-Shutdown data 0a0b0c0d

peer 10.0.0.1 remote as 65001 sent keepalive 42

peer 10.0.0.1 remote as 65001 received refresh 5 family ipv4/unicast

peer 10.0.0.1 remote as 65001 received borr 1 family ipv6/unicast
```
<!-- source: internal/component/bgp/format/text_human.go -- appendStateChangeText, appendFilterResultText -->
<!-- source: internal/component/bgp/format/text.go -- AppendOpen, AppendNotification, AppendKeepalive, AppendRouteRefresh -->

### Multi-Family UPDATE

A single UPDATE can carry multiple address families. Each NLRI section follows the previous one:

```
peer 10.0.0.1 remote as 65001 received update 1 origin igp path 65001 next 10.0.0.1 nlri ipv4/unicast add 10.0.0.0/24 next 2001:db8::1 nlri ipv6/unicast add 2001:db8:1::/48
```

Announce and withdraw operations can appear in the same UPDATE line when both are present in the wire UPDATE:

```
peer 10.0.0.1 remote as 65001 received update 1 origin igp next 10.0.0.1 nlri ipv4/unicast add 10.0.0.0/24 nlri ipv4/unicast del 172.16.0.0/16
```
<!-- source: internal/component/bgp/format/text_human.go -- appendFilterResultText -->

### Unsplit NLRI Errors

When an announced or withdrawn NLRI field fails to split into individual routes (`fam.SplitErr != nil`), the text formatter emits a top-level `nlri-error` section rather than silently omitting the family, and logs a warning under `doctor-bgp-text-nlri-unsplittable`. Announced errors include `next <address>` when a valid next hop is present; withdrawn errors omit it. `<reason-token>` is a single non-whitespace token and `<hex>` is lowercase hex of the raw NLRI bytes (or `-` when empty):

```
peer 10.0.0.1 remote as 65001 received update 7 origin igp next 2001:db8::1 nlri-error ipv6/unicast add truncated-prefix raw 8020010db8
```
<!-- source: internal/component/bgp/format/text_human.go -- appendFilterResultText, appendTextNLRIError, appendTextNLRIErrorReason -->
<!-- source: internal/component/bgp/format/register_doctor_codes.go -- CodeDoctorBGPTextNLRIUnsplittable -->
<!-- source: internal/component/bgp/textparse/keywords.go -- KWNLRIError, KWRaw -->
<!-- source: internal/component/bgp/plugins/rs/server_text.go -- parseTextNLRIOps, consumeTextNLRIError -->

---

## Current and Remaining Text Grammar Work

The unified text protocol work already landed the pieces used by the current formatter and parser:

| Change | Status |
|--------|--------|
| Uniform event header with `remote as` on parsed text messages | Implemented |
| Short keyword aliases (`path`, `next`, `pref`, `s-com`, `l-com`, `x-com`) | Implemented in formatter, command parser, and event parser |
| Alias resolution for long, short, and selected legacy forms | Implemented in `textparse/keywords.go` |
| Shared keyword tables across formatter, command parser, and event parser | Implemented in `textparse/keywords.go` |
| Event UPDATE operations as `nlri <family> add\|del` | Implemented in formatter and route-server parser |
| Unsplit NLRI fields as `nlri-error <family> add\|del <reason-token> raw <hex>` | Implemented in formatter and route-server parser |
<!-- source: internal/component/bgp/format/text_human.go -- appendFilterResultText, appendTextNLRIError -->
<!-- source: internal/component/bgp/plugins/rs/server_text.go -- parseTextNLRIOps, consumeTextNLRIError -->
<!-- source: internal/component/bgp/textparse/keywords.go -- ShortPath, ShortNext, ShortPref, ShortSCom, ShortLCom, ShortXCom, KWNLRIError, KWRaw, aliasToCanonical -->

### Still Proposed: Complex NLRI Dict Mode

Complex NLRIs in native UPDATE events use `raw <hex>` for one payload, with
the negotiated Path Identifier held separately in `info`. The route-server
event parser uses the registered family framer and key function to retain that
identity. Display strings are not retained route keys.
<!-- source: internal/component/bgp/format/text_human.go -- appendTextFamilyNLRIs, appendTextNativeNLRI -->
<!-- source: internal/component/bgp/plugins/rs/server_text.go -- buildNLRIEntries, parseTextNLRIOps -->

Dict mode remains proposed for any future parser that needs to understand complex NLRI sub-fields. Such a parser would need a family-specific sub-key table and would read sub-key-value pairs after `nlri <family> add|del` until the next top-level keyword.
<!-- source: internal/component/bgp/textparse/keywords.go -- NLRITypeKeywords, IsTopLevelKeyword -->

### Token Invariants

The event parser is whitespace-based. Comma-separated lists are one token, for example `path 65001,65002` or `add 10.0.0.0/24,10.0.1.0/24`. Do not insert spaces after commas in text-format event output.
<!-- source: internal/component/bgp/textparse/scanner.go -- Scanner, Next -->
<!-- source: internal/component/bgp/plugins/rs/server_text.go -- buildNLRIEntries -->