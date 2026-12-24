# `clear l2tp session all`

Disconnect every L2TP session on this box\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear l2tp session all`
- Registry path: `clear l2tp session all`
- Mode: Daemon
- Wire method: `ze-l2tp:session-teardown-all`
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

Sends CDN for all sessions across all tunnels\. The tunnels stay up\. Use with care\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Disconnect every L2TP session

Category: VPN and access

Ze leaves the tunnels up\.

## Vendor equivalents

### Junos MX
- `clear services l2tp session all` (verified, junos\-clear\-services\-l2tp\-session)
  - Intent: Disconnect every L2TP session

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `reset vpn l2tp all` (verified, vyos\-src\-reset\-vpn)
  - Intent: Disconnect every L2TP session
