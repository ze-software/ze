# `request bgp rib withdraw router <protocol> <router-prefix>`

Withdraw all routes of a router under a protocol\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp rib withdraw router <protocol> <router-prefix>`
- Registry path: `request bgp rib withdraw router`
- Mode: Daemon
- Wire method: `ze-bgp:rib-withdraw-router`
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

Removes every route a protocol filed under one router\, as BMP does when a monitored router goes away\. The protocol comes first\, then the router prefix\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `protocol` | string | yes | any value of this type | Protocol name | The protocol the routes were filed under\. |
| `router-prefix` | string | yes | any value of this type | Router key prefix | The prefix of the keys the protocol filed the router\'s routes under\. |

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
