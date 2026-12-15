# draft-walton-bgp-hostname-capability - FQDN Capability for BGP

## Meta

| Field | Value |
|-------|-------|
| Draft | draft-walton-bgp-hostname-capability-02 |
| Title | Hostname Capability for BGP |
| Status | Internet Draft (expired 2016-07-09) |
| Date | 2016-01-06 |
| Depends | RFC 5492 (BGP capability advertisement) |
| Enrolment | enrolled |
| Enrolment reason | FQDN capability for BGP (code 73). The draft states NO MUST-level obligation: its only RFC 2119 keyword outside the Section 2 key-words paragraph is one SHOULD in Section 4, so the summary declares zero gated rows and standards/rfc/extraction/draft-walton-bgp-hostname-capability.json signs off under 'manual-walk' with the register-reason that says why zero is a property of the document. Ze sends the capability from per-peer config (encodeValue, internal/component/bgp/plugins/hostname/hostname.go), encodes it with (*FQDN).WriteTo and parses a received one with parseFQDN (internal/core/bgp/capability/capability.go). |
| Implementation | ze |
| Implementation reason | Ze's own Go implements this document; each requirement row cites its producer. |
| Support | drafts |
| Support area | BGP FQDN capability code 73 |
| Use cases | - |
| Optional use cases | - |

**Purpose:** Defines BGP capability code 73, which carries a speaker's hostname
and domain name so an operator sees a name beside a peer address when
troubleshooting.

**Scope:** Capability (OPEN message) only. The draft defines no UPDATE behavior,
no negotiation rule of its own, and no error handling; RFC 5492 Section 3
governs an unrecognized code 73.

## Wire Format

Capability Code: 73 (0x49). Capability Length: variable.

```
+--------------------------------+
|  Hostname Length (1 octet)     |
+--------------------------------+
|  Hostname (variable)           |
+--------------------------------+
|  Domain Name Length (1 octet)  |
+--------------------------------+
|  Domain Name (variable)        |
+--------------------------------+
```

| Field | Size | Semantics |
|-------|------|-----------|
| Hostname Length | 1 byte | "The number of characters in the Hostname" (§3) |
| Hostname | variable | "The hostname encoded via UTF-8" (§3) |
| Domain Name Length | 1 byte | "The number of characters in the Domain Name" (§3) |
| Domain Name | variable | "The domain name encoded via UTF-8" (§3) |

## Ze Implementation

- Capability code: `capability.CodeFQDN` (73), `internal/core/bgp/capability/capability.go`.
- Receive: `parseFQDN` (same file) decodes both length-prefixed strings and
  refuses a truncated value with `ErrShortRead` or trailing bytes with
  `ErrInvalidLength`.
- Negotiation & display sanitization: `capability.Negotiate`
  (`internal/core/bgp/capability/negotiated.go`) records a peer's advertised
  code 73 unilaterally on `Negotiated.PeerFQDN` and `SessionCaps.PeerFQDN`
  without affecting any session, family, or routing decision and without
  recording mismatches. `sanitizeFQDN` validates UTF-8 (§3) and rejects Unicode
  control (`Cc`) and format (`Cf`) runes so peer strings cannot inject terminal
  escapes or BiDi overrides into operator displays.
- Send: `(*FQDN).WriteTo` (same file) writes the four fields, clamping each
  string at 255 bytes.
- Advertisement: the `bgp-hostname` plugin builds the payload from per-peer
  config in `encodeValue` and `extractHostnameCapabilities`
  (`internal/component/bgp/plugins/hostname/hostname.go`), and the reactor
  injects it into the OPEN through `Peer.getPluginCapabilities`
  (`internal/component/bgp/reactor/peer.go`), wired at
  `internal/component/bgp/reactor/peer_run.go` `session.SetPluginCapabilityGetter`.
- Status & display: `reactor.NegotiatedCapabilities.PeerFQDN`
  (`internal/component/bgp/reactor/negotiated.go`) feeds `plugin.PeerInfo`
  (`PeerHostname`, `PeerDomainName`, `NegotiationComplete`;
  `internal/component/bgp/reactor/reactor_api.go`), cleared on session
  teardown. `format.NegotiatedToDecoded` and `(*JSONEncoder).Negotiated`
  (`internal/component/bgp/format/`) emit `"fqdn"` on `negotiated` events when
  present. Every peer row of `show bgp` and `show bgp peer`
  (`internal/component/bgp/plugins/cmd/peer/`, `addPeerFQDNRowFields`) displays
  `hostname` and `domain`, and the row's one capabilities branch
  (`buildPeerCapabilitiesBranch`, reached by `show bgp peer | capabilities`)
  displays `fqdn`, for troubleshooting when present; each is omitted when
  absent.
- Config: `session > capability > hostname > host` and `> domain`.

## Compliance Checklist

- [ ] [DRAFT-WALTON-BGP-HOSTNAME-CAPABILITY-4-1] [SHOULD] The FQDN Capability SHOULD only be used for displaying the hostname and/or domain name of a speaker in order to make troubleshooting easier. (§4)

## Notes

The draft states no MUST, MUST NOT, SHALL, SHALL NOT or REQUIRED obligation.
Its only RFC 2119 keyword outside the Section 2 key-words paragraph is the
Section 4 SHOULD above. Section 3 describes the wire format in indicative
prose, Section 5 records the IANA assignment of code 73, and Section 6 states
that the document "introduces no new security concerns". The zero MUST-level
count is therefore a property of the document, which is what
`standards/rfc/extraction/draft-walton-bgp-hostname-capability.json` records as its
`register-reason`.
