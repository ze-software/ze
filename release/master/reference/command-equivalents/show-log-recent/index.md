# `show log recent`

Show recent log entries from the in\-memory ring\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show log recent`
- Registry path: `show log recent`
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
- Command pipes: `first <value>`: Limit returned log entries to the newest N; `limit <level|component|plugin|operation|state|host> <value>`: Narrow recent log entries by level\, component\, plugin endpoint\, operation ID\, pending syslog state\, or syslog target host
- Pipe aliases: none

Returns newest log entries first from the in\-memory ring\. Narrow with \'\| limit level \<lvl\>\'\, \'\| limit component \<name\>\'\, \'\| limit plugin \<name\>\'\, \'\| limit operation \<id\>\'\, \'\| limit state pending\'\, \'\| limit host \<addr\>\'\, and \'\| first \<N\>\'\. Includes pending\-count and dropped\-count when syslog targets are configured or pending state is requested\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Recent log messages

Category: Operations

Ze answers from memory\, with the newest message first\.

## Vendor equivalents

### Junos MX
- `show log messages` (verified, junos\-show\-log)
  - Intent: Recent log messages

### IOS XR
- `show logging` (verified, iosxr\-logging\-commands)
  - Intent: Recent log messages

### SR OS
- `show log log-id <log-id>` (verified, nokia\-cmst\-l)
  - Intent: Recent log messages

### VyOS
- `show log` (verified, vyos\-src\-show\-log)
  - Intent: Recent log messages
