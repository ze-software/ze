# `clear l2tp session id <session-id>`

Disconnect one subscriber session\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear l2tp session id <session-id> [tunnel-id <tunnel-id>] [listener <listener>] [expected-id <expected-id>] [actor <actor>] [cause <cause>] [reason <reason>]`
- Registry path: `clear l2tp session id`
- Mode: Daemon
- Wire method: `ze-l2tp:session-teardown`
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

Captures one original session\, sends its CDN and confirms its local physical cleanup before reporting success\. Pass the local session ID\: clear l2tp session id \<id\> \[expected\-id \<birth\>\] \[tunnel\-id \<tid\>\] \[listener \<name\-or\-endpoint\>\] \[actor \<label\>\] \[reason \<text\>\] \[cause \<code\>\]\. The optional expected\-id is the canonical immutable reference from the displayed session\; a stale reference refuses before audit or mutation\. A listener name resolves to its original bound endpoint\. Unknown names and ambiguous selections are refused\. Quote reasons that contain another keyword\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `session-id` | string | yes | any value of this type | Local session ID \(1\.\.65535\)\. | The ID Ze assigned to the session\. Zero is refused because RFC 2661 reserves it\. |
| `tunnel-id` | string | no | any value of this type | Original local tunnel ID\. | Restrict selection to the local tunnel carrying the original session\. A session ID shared by several tunnels requires this qualifier\. |
| `listener` | string | no | any value of this type | Configured listener name or bound IP\:port\. | Configured listener name or bound IP\:port from the listener inventory\. Equal session and tunnel IDs on different listeners require this qualifier\. |
| `expected-id` | string | no | any value of this type | Require the displayed immutable session reference\. | Require the displayed immutable original reference\. An ended original refuses instead of selecting a replacement with the same numeric IDs\. |
| `actor` | string | no | any value of this type | Audit actor label for this disconnect request\. | The actor label recorded with the disconnect request\. Authorization continues to use the authenticated caller\. |
| `cause` | uint | no | any value of this type | RADIUS Disconnect\-Cause audit value\. | The RADIUS Disconnect\-Cause audit value\. |
| `reason` | string | no | any value of this type | Audit reason for clearing this session\. | The free\-text disconnect reason\. The handler reads it up to the next audit keyword\, so quote text that contains one\. |

## Mapping intents

### Close one L2TP session

Category: VPN and access

## Vendor equivalents

### Junos MX
- `clear services l2tp session local-session-id <session-id>` (verified, junos\-clear\-services\-l2tp\-session)
  - Intent: Close one L2TP session

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
