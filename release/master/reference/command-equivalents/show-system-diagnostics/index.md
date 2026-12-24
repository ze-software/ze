# `show system diagnostics`

Show daemon health\, recent errors\, crashes\, and runtime statistics\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system diagnostics`
- Registry path: `show system diagnostics`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-diagnostics`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: version\, health\, doctor\, errors\, warnings\, crashes\, plugins\, reload\, recent\-logs\, runtime
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns a single bounded JSON snapshot combining build identity\, component health\, daemon doctor findings\, recent errors\, active warnings\, crash records\, unhealthy plugins\, reload status\, recent warning\/error logs\, and runtime vitals\. Start here when investigating a runtime bug\.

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
