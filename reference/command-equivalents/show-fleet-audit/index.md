# `show fleet audit`

Show centralized fleet audit log entries\.

## Ze command

- Registry path: `show fleet audit`
- Usage: `show fleet audit`
- Mode: Read\-only
- Wire method: `ze-managed:show-fleet-audit`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: seq\, event\-time\, receipt\-time\, type\, device\, actor\, surface\, outcome\, version\, previous\-version\, diagnostic\-code\, summary\, metadata
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save\, match\, count\, first\, last\, display\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `device <value>`: Select fleet audit entries for one managed device; `since <value>`: Select fleet audit entries at or after an RFC 3339 timestamp; `type <value>`: Select fleet audit entries by dot\-separated event type; `until <value>`: Select fleet audit entries at or before an RFC 3339 timestamp
- Pipe aliases: none

Show centralized hub\-side fleet audit entries newest first across authorized managed devices\. Narrow entries with command\-specific pipe filters\: device\, type\, since\, and until\.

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
