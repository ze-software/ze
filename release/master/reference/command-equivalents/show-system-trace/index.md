# `show system trace`

Inspect flight\-recorder status or fetch a trace snapshot\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system trace`
- Registry path: `show system trace`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-trace`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: enabled\, min\-age\, max\-bytes\, snapshot\-count\, max\-snapshots\, auto\-capture\-errors\, snapshots
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit id <value>`: Fetch one flight\-recorder trace snapshot by ID
- Pipe aliases: none

Inspect the always\-on Go execution flight recorder and its in\-memory snapshot ring\. Bare output returns recorder status and snapshot metadata without raw trace bytes\. Pipe through \'\| limit id \<id\>\' to fetch one snapshot with base64 Go execution trace bytes for \'go tool trace\'\.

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
