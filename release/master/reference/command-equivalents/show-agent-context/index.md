# `show agent context`

Show what an agent session is told about this Ze\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show agent context`
- Registry path: `show agent context`
- Mode: read\-only\, offline
- Wire method: `ze-skills:show-agent-context`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: version\, daemon\, config\-directory\, skill\, guide\-command
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The lines a session\-start hook puts in front of the agent\: the Ze version\, whether the daemon answers\, and where the guide is\. Through the daemon\, the version and that the caller reached the daemon\.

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
