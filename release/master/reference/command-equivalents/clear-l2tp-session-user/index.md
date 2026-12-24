# `clear l2tp session user <username>`

Disconnect the subscriber session of one user name\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear l2tp session user <username> [actor <actor>] [cause <cause>] [reason <reason>]`
- Registry path: `clear l2tp session user`
- Mode: Daemon
- Wire method: `ze-l2tp:session-teardown-user`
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

Clears the one live session whose user name equals the given name exactly\: clear l2tp session user \<name\> \[actor \<label\>\] \[reason \<text\>\] \[cause \<code\>\]\. When several sessions carry the name\, nothing is cleared and the refusal lists one clear l2tp session id command for each\, as a RADIUS Disconnect\-Request matching several sessions is refused\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `username` | string | yes | any value of this type | Subscriber user name\. | The user name of the session\, compared byte for byte\. |
| `actor` | string | no | any value of this type | Audit actor label for this disconnect request\. | The actor label recorded with the disconnect request\. Authorization continues to use the authenticated caller\. |
| `cause` | uint | no | any value of this type | RADIUS Disconnect\-Cause audit value\. | The RADIUS Disconnect\-Cause audit value\. |
| `reason` | string | no | any value of this type | Audit reason for clearing this session\. | The free\-text disconnect reason\. The handler reads it up to the next audit keyword\, so quote text that contains one\. |

## Mapping intents

### Disconnect the L2TP session of one user

Category: VPN and access

When several sessions carry the same name\, Ze clears none of them and lists the command that clears each one\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `reset vpn l2tp user <username>` (verified, vyos\-src\-reset\-vpn)
  - Intent: Disconnect the L2TP session of one user
