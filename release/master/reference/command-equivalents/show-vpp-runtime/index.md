# `show vpp runtime`

Show VPP graph node processing statistics\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show vpp runtime`
- Registry path: `show vpp runtime`
- Mode: Read\-only
- Wire method: `ze-iface:show-vpp-runtime`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns per\-node packet counts\, vectors\, clocks\, and suspends\. Helps you find which node is the bottleneck\. Requires the VPP backend\.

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
