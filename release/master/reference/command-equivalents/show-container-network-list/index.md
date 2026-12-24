# `show container network list`

Show every configured container network and its attachment count\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show container network list`
- Registry path: `show container network list`
- Mode: Read\-only
- Wire method: `ze-container:show-network-list`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, prefix\, gateway\, interface\, mtu\, masquerade\, attached
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

One row for each configured container network\: its name\, its prefixes\, its gateways\, the bridge interface name\, its MTU\, whether outbound traffic is masqueraded\, and how many container instances attach to it\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### List the container networks

Category: System

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show container network` (verified, vyos\-container)
  - Intent: List the container networks
