# `clear l2tp tunnel all`

Tear down every L2TP tunnel on this box\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear l2tp tunnel all`
- Registry path: `clear l2tp tunnel all`
- Mode: Daemon
- Wire method: `ze-l2tp:tunnel-teardown-all`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Sends StopCCN for all tunnels\. Every subscriber session is disconnected\. Use with care during maintenance\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Tear down every L2TP tunnel

Category: VPN and access

Every session carried by the tunnels is disconnected too\.

## Vendor equivalents

### Junos MX
- `clear services l2tp tunnel all` (verified, junos\-clear\-services\-l2tp\-tunnel)
  - Intent: Tear down every L2TP tunnel

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
