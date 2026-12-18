# `show l2tp session`

List L2TP sessions \(narrow to one with \| limit id \<id\>\)\.

## Ze command

- Registry path: `show l2tp session`
- Usage: `show l2tp session [expected-id <expected-id>] [listener <listener>] [tunnel-id <tunnel-id>]`
- Mode: Read\-only
- Wire method: `ze-l2tp:session`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `history`, `traffic`
- Answer shape: tab
- Address fields: assigned\-addr\, listener
- Column order: local\-sid\, remote\-sid\, tunnel\-local\-tid\, state\, username\, assigned\-addr\, family\, mru\, mtu\, auth\-method\, proxy\-lcp\, listener\, subscriber\-id\, created\-at
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit id <value>`: Narrow L2TP display output by local tunnel or session ID
- Pipe aliases: none

Without a pipe\, one row per session\, flattened across tunnels\: local\/remote ID\, parent tunnel\, subscriber login\, and uptime\. Capture one original by session ID with \'\| limit id \<id\>\'\, adding tunnel\-id\, listener\, or expected\-id qualifiers when the ID is shared\, for its PPP state and assigned addresses\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `expected-id` | string | no | any value of this type | Require the displayed immutable session reference\. | Require the displayed immutable original reference\. An ended original refuses instead of selecting a replacement with the same numeric IDs\. |
| `listener` | string | no | any value of this type | Configured listener name or bound IP\:port\. | Configured listener name or bound IP\:port from the listener inventory\. Equal session and tunnel IDs on different listeners require this qualifier\. |
| `tunnel-id` | string | no | any value of this type | Original local tunnel ID\. | Restrict selection to the local tunnel carrying the original session\. A session ID shared by several tunnels requires this qualifier\. |

## Mapping intents

### L2TP tunnel and session state

Category: VPN and access

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
