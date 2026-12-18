# `show l2tp tunnel`

List L2TP tunnels \(narrow to one with \| limit id \<id\>\)\.

## Ze command

- Registry path: `show l2tp tunnel`
- Usage: `show l2tp tunnel`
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
