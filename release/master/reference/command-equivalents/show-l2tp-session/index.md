# `show l2tp session`

List L2TP sessions \(narrow to one with \| limit id \<id\>\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show l2tp session [tunnel-id <tunnel-id>] [listener <listener>] [expected-id <expected-id>]`
- Registry path: `show l2tp session`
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
| `tunnel-id` | string | no | any value of this type | Original local tunnel ID\. | Restrict selection to the local tunnel carrying the original session\. A session ID shared by several tunnels requires this qualifier\. |
| `listener` | string | no | any value of this type | Configured listener name or bound IP\:port\. | Configured listener name or bound IP\:port from the listener inventory\. Equal session and tunnel IDs on different listeners require this qualifier\. |
| `expected-id` | string | no | any value of this type | Require the displayed immutable session reference\. | Require the displayed immutable original reference\. An ended original refuses instead of selecting a replacement with the same numeric IDs\. |

## Mapping intents

### List the L2TP sessions

Category: VPN and access

## Vendor equivalents

### Junos MX
- `show services l2tp session` (verified, junos\-show\-services\-l2tp\-session)
  - Intent: List the L2TP sessions

### IOS XR
- `show l2tpv2 session` (verified, iosxr\-l2tp)
  - Intent: List the L2TP sessions

### SR OS
- `show router l2tp session` (verified, nokia\-cmst\-25\-7\-s2)
  - Intent: List the L2TP sessions

### VyOS
- `show l2tp-server sessions` (verified, vyos\-l2tp)
  - Intent: List the L2TP sessions
