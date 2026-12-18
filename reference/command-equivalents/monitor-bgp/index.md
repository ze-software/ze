# `monitor bgp`

Live BGP peer dashboard that refreshes automatically\.

## Ze command

- Registry path: `monitor bgp`
- Usage: `monitor bgp`
- Mode: Read\-only
- Wire method: `ze-bgp:monitor`
- Backends: any backend
- Task support: required: the MCP server always answers with a task handle
- Subcommands: none: this command takes no subcommand
- Answer shape: map
- Address fields: address\, next\-hop
- Column order: type\, bgp
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit <peer|event|direction> <value>`: Stream only the events of the peers\, BGP event types or direction named
- Pipe aliases: none

Shows all peers with state\, uptime\, and prefix counts\. State changes highlight as they happen\. Ctrl\-C to stop\. The event stream is narrowed with \| limit peer \<selector\>\, \| limit event \<types\> and \| limit direction received or sent\; one word after the command is the peer\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Stream live BGP events or updates

Category: BGP

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
