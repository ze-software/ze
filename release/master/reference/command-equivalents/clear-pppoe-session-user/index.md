# `clear pppoe session user <username>`

Disconnect a PPPoE session by user name\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear pppoe session user <username> [cause <cause>] [reason <reason>]`
- Registry path: `clear pppoe session user`
- Mode: Daemon
- Wire method: `ze-l2tp:pppoe-clear-session-user`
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

Disconnects the single live PPPoE session matching username byte for byte\: clear pppoe session user \<username\> \[cause \<code\>\] \[reason \<text\>\]\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `username` | string | yes | any value of this type | Subscriber user name\. | Subscriber user name\, matched byte for byte\. |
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
