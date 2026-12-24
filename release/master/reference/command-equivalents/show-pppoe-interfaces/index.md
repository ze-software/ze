# `show pppoe interfaces`

Show which interfaces are accepting PPPoE sessions\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show pppoe interfaces`
- Registry path: `show pppoe interfaces`
- Mode: Read\-only
- Wire method: `ze-l2tp:pppoe-interfaces`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, ifindex\, sessions\, max\-sessions\, service\-names
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists each PPPoE\-enabled interface with its service name\, session limit\, and how many sessions are active now\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Interfaces that accept PPPoE subscribers

Category: VPN and access

Ze lists the service names\, session limit and active session count of each interface\. IOS XR answers for one line card\.

## Vendor equivalents

### Junos MX
- `show pppoe underlying-interfaces detail` (verified, junos\-show\-pppoe\-underlying\-interfaces)
  - Intent: Interfaces that accept PPPoE subscribers

### IOS XR
- `show pppoe summary per-access-interface location <node>` (verified, iosxr\-pppoe)
  - Intent: Interfaces that accept PPPoE subscribers

### SR OS

No equivalent listed.

### VyOS
- `show pppoe-server interfaces` (verified, vyos\-src\-pppoe\-server)
  - Intent: Interfaces that accept PPPoE subscribers
