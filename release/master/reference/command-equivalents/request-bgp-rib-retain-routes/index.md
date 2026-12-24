# `request bgp rib retain-routes <selector>`

Retain the routes of a peer across its restart\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp rib retain-routes <selector> [on-down] [family <family>]`
- Registry path: `request bgp rib retain-routes`
- Mode: Daemon
- Wire method: `ze-bgp:rib-retain-routes`
- Backends: any backend
- Task support: forbidden: the MCP server never answers with a task handle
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

Graceful restart \(RFC 4724\) keeps a restarting peer\'s routes rather than removing them when its session drops\. The peers come first\, then on\-down\, then the families to keep\, each a word of its own\. on\-down hands the withdrawals of the routes not kept to the forwarding owner\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `selector` | string | yes | any value of this type | Peer address or selector | The peers whose routes are retained\. |
| `on-down` | flag | no | any value of this type | Delegate the withdrawals of unretained routes | Given\, the routes not retained are withdrawn by the forwarding owner\. |
| `family` | string | no | any value of this type | Address families\, such as ipv4\/unicast ipv6\/unicast | The families retained\, each a word of its own\. Absent\, every family\. |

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
