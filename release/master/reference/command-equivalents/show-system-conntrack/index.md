# `show system conntrack`

Show the kernel connection tracking table\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system conntrack`
- Registry path: `show system conntrack`
- Mode: Read\-only
- Wire method: `ze-firewall:show-system-conntrack`
- Backends: `kernel`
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

Returns conntrack entry count\, table size\, timeouts\, and loaded modules\. Requires the kernel backend\. Check this when you suspect conntrack table exhaustion is dropping traffic\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show how full the connection tracking table is

Category: Firewall

Ze reports the entry count\, the table size\, the timeouts and the loaded modules\. The Junos command only counts the flows of its stateful firewall service\.

## Vendor equivalents

### Junos MX
- `show services stateful-firewall flows count` (verified, junos\-show\-services\-stateful\-firewall\-flows)
  - Intent: Show how full the connection tracking table is

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
