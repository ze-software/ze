# `clear pppoe session id <session-id>`

Disconnect a PPPoE session by session ID\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear pppoe session id <session-id> [interface <interface>] [cause <cause>] [reason <reason>]`
- Registry path: `clear pppoe session id`
- Mode: Daemon
- Wire method: `ze-l2tp:pppoe-clear-session-id`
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

Disconnects the active PPPoE session matching the decimal session ID\: clear pppoe session id \<sid\> \[interface \<name\>\] \[cause \<code\>\] \[reason \<text\>\]\. When multiple access interfaces share the same session ID\, specify interface \<name\>\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `session-id` | string | yes | any value of this type | PPPoE session ID \(1\.\.65535\)\. | PPPoE session ID \(1\.\.65534 active sessions\; RFC 2516 reserves 0\)\. |
| `interface` | string | no | any value of this type | Access interface name\. | Optional access interface name when multiple interfaces use the same SID\. |
| `cause` | uint | no | any value of this type | RADIUS Acct\-Terminate\-Cause value\. | RFC 2866 Acct\-Terminate\-Cause value \(defaults to Admin Reset\)\. |
| `reason` | string | no | any value of this type | Teardown reason\. | Operator reason logged with the teardown\. |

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
