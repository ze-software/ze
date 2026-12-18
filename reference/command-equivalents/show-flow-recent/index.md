# `show flow recent`

Show recent conntrack flow records from the bounded recent\-flow ring\.

## Ze command

- Registry path: `show flow recent`
- Usage: `show flow recent`
- Mode: Read\-only
- Wire method: `ze-flowexport:show-flow-recent`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: src\-addr\, dst\-addr
- Column order: src\-addr\, dst\-addr\, protocol\, src\-port\, dst\-port\, packets\, bytes\, tcp\-state\, src\-as\, dst\-as\, first\-ms\, last\-ms
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit dst <value>`: Narrow recent flows by destination prefix or address
- Pipe aliases: none

Returns recent conntrack flow records from the bounded recent\-flow ring wrapped in a flows array \(oldest to newest\, up to the configured recent\-flow\-ring capacity\)\. Narrow by destination prefix or address with \'\| limit dst \<prefix\>\'\. The ring is fed only while conntrack export is enabled\; the filter is by destination prefix \(conntrack is host\-global and carries no ingress interface\)\.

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
