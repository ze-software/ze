# `request bgp rib release-routes <selector>`

Release a peer\'s retained routes\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp rib release-routes <selector>`
- Registry path: `request bgp rib release-routes`
- Mode: Daemon
- Wire method: `ze-bgp:rib-release-routes`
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

Ends the retention graceful restart asked for\, so the peer\'s routes are treated as any other peer\'s again\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `selector` | string | yes | any value of this type | Peer address or selector | The peers whose retained routes are released\. |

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
