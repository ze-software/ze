# `show skill`

Fetch one bundled agent skill narrowed with \| limit name \<name\>\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show skill`
- Registry path: `show skill`
- Mode: read\-only\, offline
- Wire method: `ze-skills:show-skill`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: name\, description\, content
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Select one bundled agent skill by name; `recursive`: Return expanded skill content with examples and patterns
- Pipe aliases: none

Prints one bundled skill\'s Markdown document\. Select a skill name printed by show skills using \| limit name \<name\>\, and add \| recursive for the expanded document with examples and patterns where the skill carries one\. An unknown name is refused\.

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
