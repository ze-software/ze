# `show traffic feature`

Show neutral per\-source traffic feature signals\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show traffic feature`
- Registry path: `show traffic feature`
- Mode: Read\-only
- Wire method: `ze-trafficfeature:show-traffic-feature`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: address
- Column order: address\, fan\-out\, out\-in\-ratio\, port\-entropy\, new\-peer\, rare\-port\, beaconing
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Narrow traffic feature signals to one source address
- Pipe aliases: none

The signals are fan\-out \(distinct destinations\)\, out\/in byte ratio \(exfiltration\)\, destination\-port entropy\, new\-peer\, rare\-port\/proto\, and coarse beaconing\. Shows the top source entities\. Narrow to one source address with \'\| limit name \<address\>\'\.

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
