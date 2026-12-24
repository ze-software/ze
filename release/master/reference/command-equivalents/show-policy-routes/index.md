# `show policy routes`

Show policy\-based routing rules\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show policy routes`
- Registry path: `show policy routes`
- Mode: Read\-only
- Wire method: `ze-policyroute:show-policy-routes`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, interfaces\, rules
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists PBR rules with match criteria and routing actions\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the policy\-based routing rules

Category: Firewall

Ze lists every policy\. The VyOS command lists the IPv4 policies\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show policy route` (verified, vyos\-src\-policy\-route)
  - Intent: Show the policy\-based routing rules
