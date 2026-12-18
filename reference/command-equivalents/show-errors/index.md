# `show errors`

Show recent errors across all subsystems\, newest first\.

## Ze command

- Registry path: `show errors`
- Usage: `show errors`
- Mode: Read\-only
- Wire method: `ze-cmd:show-errors`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: raised\, severity\, source\, code\, subject\, message\, fix\, operation\-id
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `first <value>`: Limit returned errors to the newest N entries; `limit <source|operation> <value>`: Filter errors by source subsystem or operation ID
- Pipe aliases: none

This is the first place to look when something goes wrong\. Narrow with \'\| limit source \<name\>\' or \'\| limit operation \<id\>\'\, and bound output with \'\| first \<N\>\'\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Logs\, warnings\, and errors

Category: Operations

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `show log` (verified, vyos\-cli)
  - Intent: Logs\, warnings\, and errors
