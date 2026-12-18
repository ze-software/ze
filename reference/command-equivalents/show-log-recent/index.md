# `show log recent`

Show recent log entries from the in\-memory ring\.

## Ze command

- Registry path: `show log recent`
- Usage: `show log recent`
- Mode: Read\-only
- Wire method: `ze-log:bgp-log-recent`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: timestamp\, level\, component\, message\, operation\-id\, attributes
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `first <value>`: Limit returned log entries to the newest N; `limit <level|component|plugin|operation> <value>`: Narrow recent log entries by level\, component\, plugin endpoint \(its own process log\)\, or operation ID
- Pipe aliases: none

Returns newest log entries first from the in\-memory ring\. Narrow with \'\| limit level \<lvl\>\'\, \'\| limit component \<name\>\'\, \'\| limit plugin \<name\>\'\, \'\| limit operation \<id\>\'\, and \'\| first \<N\>\'\. Useful when you cannot access the log file directly\.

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
