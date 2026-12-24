# `show l2tp session history`

Show state transitions for one L2TP session \(narrow with \| limit id \<id\>\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show l2tp session history [tunnel-id <tunnel-id>] [listener <listener>] [expected-id <expected-id>]`
- Registry path: `show l2tp session history`
- Mode: Read\-only
- Wire method: `ze-l2tp:session-history`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: assigned\-addr\, listener
- Column order: timestamp\, from\, to\, trigger
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit id <value>`: Narrow L2TP display output by local tunnel or session ID
- Pipe aliases: none

Read the timestamped FSM transition history of one captured original selected with \'\| limit id \<id\>\'\. Qualify an ambiguous session ID with tunnel\-id and listener\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `tunnel-id` | string | no | any value of this type | Original local tunnel ID\. | Restrict selection to the local tunnel carrying the original session\. A session ID shared by several tunnels requires this qualifier\. |
| `listener` | string | no | any value of this type | Configured listener name or bound IP\:port\. | Configured listener name or bound IP\:port from the listener inventory\. Equal session and tunnel IDs on different listeners require this qualifier\. |
| `expected-id` | string | no | any value of this type | Require the displayed immutable session reference\. | Require the displayed immutable original reference\. An ended original refuses instead of selecting a replacement with the same numeric IDs\. |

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
