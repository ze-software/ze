# `clear interface counters all`

Zero the Rx\/Tx counters for every managed interface\.

## Ze command

- Registry path: `clear interface counters all`
- Usage: `clear interface counters all`
- Mode: Daemon
- Wire method: `ze-iface:clear-interface-counters`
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

One call resets every interface the backend manages\, and the answer reports the scope as all\. Nothing else about the interfaces changes\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Clear interface counters

Category: Interfaces

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `clear interfaces ethernet <name> counters` (verified, vyos\-cli)
  - Intent: Clear interface counters
