# `show sysctl keys`

List all known sysctl keys with descriptions\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show sysctl keys`
- Registry path: `show sysctl keys`
- Mode: Read\-only
- Wire method: `ze-sysctl:show-sysctl-keys`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: key\, type\, description
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit key <value>`: Show the detail of one sysctl key
- Pipe aliases: none

Lists every sysctl key Ze knows\, with its type and description\. One word typed after the command is the key it narrows to\, run as \| limit key \<key\>\; any other word is refused\.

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
