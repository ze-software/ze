# `plugin format`

Choose how BGP message bytes appear in events\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `plugin format`
- Registry path: `plugin format`
- Mode: Read\-only
- Wire method: `ze-meta:bgp-plugin-format`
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

hex carries wire bytes in hex\. base64 emits positional base64 UPDATE lines beside JSON control events carrying wire bytes\. parsed decodes attributes into structured fields\. full includes both wire bytes and parsed content\.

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
