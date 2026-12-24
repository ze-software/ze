# `show capture`

Show captured control\-plane messages\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show capture [protocol <l2tp|bgp>] [tunnel-id <tunnel-id>]`
- Registry path: `show capture`
- Mode: Read\-only
- Wire method: `ze-diag:show-capture`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `interface`, `raw`
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, first
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `first <value>`: Limit the captured messages to the first N; `limit peer <value>`: Keep only the messages exchanged with one peer address
- Pipe aliases: none

Returns protocol messages you previously enabled capture for\. Without a protocol keyword\, shows all protocols\. Narrow with \'\| limit peer \<addr\>\' and \'\| first \<N\>\'\. Use this to debug session establishment issues\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `protocol` | enum | no | `l2tp`, `bgp` | Protocol filter\. | Restricts the answer to one protocol key\. Absent\, the answer carries an l2tp key and a bgp key\, each holding its messages or \'capture not enabled\'\. |
| `tunnel-id` | string | no | any value of this type | L2TP tunnel ID filter\. | Keeps only the L2TP messages of the tunnel with this local tunnel ID\. The BGP messages are not affected\. |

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
