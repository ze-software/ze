# `show l2tp config`

Show the resolved L2TP configuration\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show l2tp config`
- Registry path: `show l2tp config`
- Mode: Read\-only
- Wire method: `ze-l2tp:config`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: listeners
- Column order: enabled\, max\-tunnels\, max\-sessions\, auth\-method\, mru\, authentication\-allow\, allow\-no\-auth\, hello\-interval\, hello\-retries\, shared\-secret\, listeners
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Returns the effective config after defaults and overrides\. Confirms what the daemon uses\.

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
