# `show ospf graceful-restart`

Show OSPFv2 \(IPv4\) Graceful Restart state \(RFC 3623\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ospf graceful-restart`
- Registry path: `show ospf graceful-restart`
- Mode: Read\-only
- Wire method: `ze-ospf:show-graceful-restart`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: interface\, router\, remaining\-seconds\, was\-dr
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The restarter state \(in\-restart or not\, grace end\, reason\) and the per\-neighbor helper sessions \(which neighbors are being helped and their remaining grace\)\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### OSPFv2 graceful restart in progress

Category: Routing protocols

Ze shows whether this router is restarting and which neighbors it is helping\. VyOS shows the helper side only\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show ip ospf graceful-restart helper` (verified, vyos\-src\-show\-ip\-ospf)
  - Intent: OSPFv2 graceful restart in progress
