# `show bgp irr check <peer> <prefix>`

Check if a prefix is accepted by the IRR filter\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show bgp irr check <peer> <prefix>`
- Registry path: `show bgp irr check`
- Mode: Read\-only
- Wire method: `ze-bgp:show-irr-check`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: prefix\, asn\, filter\, as\-set\, selected\-by\, accepted\, reason\, matched\-entry
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Answers whether the IRR filters of one peer accept a prefix\, with the filter and AS\-SET that decided\, the entry that matches\, and the reason for a refusal\. When several IRR filters apply to the peer\, all of them must accept the prefix\. Type the peer\, then the prefix\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `peer` | string | yes | any value of this type | Peer name or address\. | The name or address of one peer\: a configured peer\, or a member of a listen range the filter follows\. The prefix is judged by that session\'s own IRR filters\, never by those of another session with the same AS number\. A peer with no IRR filter and no AS\-SET is refused\. |
| `prefix` | string | yes | any value of this type | Prefix to check \(CIDR\)\. | An IPv4 or IPv6 prefix in CIDR form\, which Ze parses before the check\. The answer echoes it and reports accepted true or false\, with the entry that matched when one did\. |

## Examples

| Command | Summary |
| --- | --- |
| `show bgp irr check 192.0.2.1 198.51.100.0/24` | Check whether a peer\'s IRR filter accepts a prefix |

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
