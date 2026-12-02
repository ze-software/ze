# `show system triage`

Show a single\-call live runtime triage snapshot of the daemon\.

## Ze command

- Registry path: `show system triage`
- Usage: `show system triage`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-triage`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, when the answer has rows: match\, count\, first\, last\, display\, fill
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
