# `show health`

Show the health of every component and the overall status of this box\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show health`
- Registry path: `show health`
- Mode: Read\-only
- Wire method: `ze-cmd:show-health`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, status\, reason
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns per\-component health \(bgp\, fib\, iface\, plugins\, l2tp\, etc\.\) plus an overall status\. Each component reports healthy\, degraded\, or unhealthy with a reason\. Start here when troubleshooting\. This runs a probe NOW and reports what the daemon is doing at this moment\. \'show plugin list\' answers the other question\, by replaying the setup outcome each plugin recorded once\, before main\(\)\, when it set itself up\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Health of each component at this moment

Category: System

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
