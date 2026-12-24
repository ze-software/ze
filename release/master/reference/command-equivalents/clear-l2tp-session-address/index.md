# `clear l2tp session address <assigned-address>`

Disconnect the subscriber session holding one IPv4 address\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear l2tp session address <assigned-address> [actor <actor>] [cause <cause>] [reason <reason>]`
- Registry path: `clear l2tp session address`
- Mode: Daemon
- Wire method: `ze-l2tp:session-teardown-address`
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

Clears the one live session that IPCP assigned the given IPv4 address\: clear l2tp session address \<ipv4\> \[actor \<label\>\] \[reason \<text\>\] \[cause \<code\>\]\. When several sessions hold the address\, nothing is cleared and the refusal lists one clear l2tp session id command for each\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `assigned-address` | string | yes | any value of this type | Assigned IPv4 address\. | The IPv4 address IPCP assigned to the session\. The handler refuses any other address\, an IPv6 one included\. |
| `actor` | string | no | any value of this type | Audit actor label for this disconnect request\. | The actor label recorded with the disconnect request\. Authorization continues to use the authenticated caller\. |
| `cause` | uint | no | any value of this type | RADIUS Disconnect\-Cause audit value\. | The RADIUS Disconnect\-Cause audit value\. |
| `reason` | string | no | any value of this type | Audit reason for clearing this session\. | The free\-text disconnect reason\. The handler reads it up to the next audit keyword\, so quote text that contains one\. |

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
