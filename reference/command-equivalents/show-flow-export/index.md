# `show flow export`

Show flow export \(NetFlow\/IPFIX\) collector status\.

## Ze command

- Registry path: `show flow export`
- Usage: `show flow export`
- Mode: Read\-only
- Wire method: `ze-flowexport:show-flow-export`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: address
- Column order: name\, protocol\, address\, port\, datagrams\-sent\, bytes\-sent\, errors\, sequence\, last\-export\-time
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Narrow flow\-export collectors by collector name
- Pipe aliases: none

Lists configured collectors wrapped in a collectors array\. Narrow to one collector with \'\| limit name \<name\>\'\. Returns not\-configured when no exporter is active\.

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
