# `request ai chat`

Open the multi\-turn interactive AI chat overlay\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request ai chat`
- Registry path: `request ai chat`
- Mode: Daemon
- Wire method: `ze-ai:chat`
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

Opens an interactive multi\-turn chat overlay against the LLM forwarded over the current interactive ze cli SSH session\. Any configuration edits are staged in the session candidate tree and are never committed automatically\. On builds without ze\_ai\, or on non\-interactive surfaces without AI forwarding\, Ze refuses the command with the exact fix\.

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
