# `plugin format`

Choose how BGP message bytes appear in events\.

## Ze command

- Registry path: `plugin format`
- Usage: `plugin format`
- Mode: Read\-only
- Wire method: `ze-meta:bgp-plugin-format`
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
