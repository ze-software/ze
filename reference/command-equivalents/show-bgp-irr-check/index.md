# `show bgp irr check`

Check if a prefix is accepted by the IRR filter\.

## Ze command

- Registry path: `show bgp irr check`
- Usage: `show bgp irr check <peer> <prefix>`
- Mode: Read\-only
- Wire method: `ze-bgp:show-irr-check`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: prefix\, asn\, accepted\, matched\-entry
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Reports whether the prefix would be accepted or rejected\, and which entry matches\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `peer` | string | yes | any value of this type | Peer address\. | The address of an IRR\-filtered peer\, spelled as the configuration spells it\. The prefix is evaluated against the list of the ASN that peer is enrolled under\. An address no enrolled ASN carries is refused\. |
| `prefix` | string | yes | any value of this type | Prefix to check \(CIDR\)\. | An IPv4 or IPv6 prefix in CIDR form\, which Ze parses before the check\. The answer echoes it and reports accepted true or false\, with the entry that matched when one did\. |

## Examples

| Command | Summary |
| --- | --- |
| `show bgp irr check peer 192.0.2.1 prefix 198.51.100.0/24` | Check whether a peer\'s IRR filter accepts a prefix |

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
