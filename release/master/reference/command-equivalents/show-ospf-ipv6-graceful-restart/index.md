# `show ospf ipv6 graceful-restart`

Show OSPFv3 \(IPv6\) Graceful Restart state \(RFC 5187\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ospf ipv6 graceful-restart`
- Registry path: `show ospf ipv6 graceful-restart`
- Mode: Read\-only
- Wire method: `ze-ospf:show-ipv6-graceful-restart`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: address\-family\, instance\-id\, restarter\-enabled\, helper\-enabled\, restarting\, restart\-interval\, helpers
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit address-family <value>`: Narrow output to one running OSPFv3 address family
- Pipe aliases: none

The restarter state \(in\-restart or not\, grace end\, reason\) and the per\-neighbor helper sessions \(which neighbors are being helped and their remaining grace\)\. Narrow with \| limit address\-family \<af\>\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### OSPFv3 graceful restart in progress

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
- `show ipv6 ospfv3 graceful-restart helper` (verified, vyos\-src\-show\-ipv6\-ospfv3)
  - Intent: OSPFv3 graceful restart in progress
