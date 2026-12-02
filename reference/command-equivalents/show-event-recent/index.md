# `show event recent`

Show recent events\, newest first\.

## Ze command

- Registry path: `show event recent`
- Usage: `show event recent`
- Mode: Read\-only
- Wire method: `ze-cmd:show-event-recent`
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
- Command pipes: `operation <value>`: Filter entries by operation correlation ID
- Pipe aliases: none

Each event includes timestamp\, namespace\, and event\-type\, plus source\, subject\, and direction when present\. Filter with namespace \<name\> to focus on one area\, count \<N\> to limit output\. Useful for reconstructing what happened before an incident\.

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
