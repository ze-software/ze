# `show l2tp tunnel`

List L2TP tunnels \(narrow to one with \| limit id \<id\>\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show l2tp tunnel`
- Registry path: `show l2tp tunnel`
- Mode: Read\-only
- Wire method: `ze-l2tp:tunnel`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `history`
- Answer shape: tab
- Address fields: peer
- Column order: local\-tid\, remote\-tid\, peer\, peer\-hostname\, state\, session\-count\, max\-sessions\, peer\-framing\, peer\-bearer\, peer\-recv\-window\, created\-at\, last\-activity\, sessions
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit id <value>`: Narrow L2TP display output by local tunnel or session ID
- Pipe aliases: none

Without a pipe\, one row per tunnel\: local\/remote ID\, peer address\, session count\, and uptime\. Narrow by local tunnel ID with \'\| limit id \<id\>\' for its control channel state\, peer endpoint\, hello interval\, and all assigned sessions\. Zero is refused because RFC 2661 reserves it\, and an unknown ID is refused with \'no tunnel with local\-tid\'\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### List the L2TP tunnels

Category: VPN and access

## Vendor equivalents

### Junos MX
- `show services l2tp tunnel` (verified, junos\-show\-services\-l2tp\-tunnel)
  - Intent: List the L2TP tunnels

### IOS XR
- `show l2tpv2 tunnel` (verified, iosxr\-l2tp)
  - Intent: List the L2TP tunnels

### SR OS
- `show router l2tp tunnel` (verified, nokia\-cmst\-t)
  - Intent: List the L2TP tunnels

### VyOS

No equivalent listed.
