# `resolve peeringdb max-prefix <asn>`

Get max\-prefix limits for an ASN from PeeringDB\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `resolve peeringdb max-prefix <asn>`
- Registry path: `resolve peeringdb max-prefix`
- Mode: Read\-only
- Wire method: `ze-resolve:peeringdb-max-prefix`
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

Returns IPv4 and IPv6 prefix limits\. Apply via the config editor\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `asn` | union | yes | any value of this type | AS number\. | Ze reads the AS number in plain decimal or dotted notation and converts it to a 32\-bit value before the lookup\. |

## Mapping intents

No vendor equivalent has been curated yet for this Ze command.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
