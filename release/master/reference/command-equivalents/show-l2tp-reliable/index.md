# `show l2tp reliable`

Show the reliable transport window for one L2TP tunnel \(narrow with \| limit id \<id\>\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show l2tp reliable`
- Registry path: `show l2tp reliable`
- Mode: Read\-only
- Wire method: `ze-l2tp:reliable`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: tunnel\-id\, ns\, nr\, peer\-nr\, outstanding\, retransmit\-count\, cwnd\, ssthresh\, peer\-rws
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit id <value>`: Narrow L2TP display output by local tunnel or session ID
- Pipe aliases: none

Returns send and receive sequence numbers\, window size\, and retransmit queue depth for the tunnel selected with \'\| limit id \<id\>\'\. Check here when tunnel control messages stop moving\.

## Arguments

No command-specific arguments listed.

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
