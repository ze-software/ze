# `request system trace snapshot`

Capture an execution trace snapshot from the flight recorder now\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request system trace snapshot`
- Registry path: `request system trace snapshot`
- Mode: Daemon
- Wire method: `ze-cmd:request-system-trace-snapshot`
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

Captures an execution trace snapshot from the daemon\'s rolling Go flight recorder into the in\-memory snapshot ring and returns its identifier and metadata\. Fetch the trace bytes with \'show system trace \| limit id \<id\>\'\.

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
