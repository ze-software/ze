# `request bgp rpki validate <prefix> <origin-asn>`

Validate a prefix and its origin AS against the ROA cache\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp rpki validate <prefix> <origin-asn>`
- Registry path: `request bgp rpki validate`
- Mode: Daemon
- Wire method: `ze-bgp:rpki-validate`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The prefix and the origin AS are validated against the ROAs the RTR caches sent \(RFC 6811 Section 2\)\, and the answer names the state and the covering VRPs\. Nothing is announced or changed\. A not\-found answer while no cache has synchronized is no verdict about the prefix\, which the synced field says\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `prefix` | union | yes | any value of this type | Prefix to validate\. | The IPv4 or IPv6 prefix in CIDR notation\. |
| `origin-asn` | union | yes | any value of this type | Origin AS number\. | The origin AS number in plain decimal or in asdot notation\. |

## Mapping intents

### Validate a prefix and origin AS against RPKI

Category: BGP

Ze takes any prefix and origin AS and answers valid\, invalid or not\-found\. The vendor commands list the ROA records and leave the comparison to you\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
