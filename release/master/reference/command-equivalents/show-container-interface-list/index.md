# `show container interface list`

Show every container attachment\, its address and its link state\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show container interface list`
- Registry path: `show container interface list`
- Mode: Read\-only
- Wire method: `ze-container:show-interface-list`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: address
- Column order: instance\, network\, interface\, address\, mac\-address\, state
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

One row for each configured container network attachment\: the instance\, the network\, the host\-end interface name while running\, the assigned addresses\, the hardware address\, and the link state \(up or stopped\)\.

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
