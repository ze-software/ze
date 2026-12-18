# `show system conntrack`

Show the kernel connection tracking table\.

## Ze command

- Registry path: `show system conntrack`
- Usage: `show system conntrack`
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
