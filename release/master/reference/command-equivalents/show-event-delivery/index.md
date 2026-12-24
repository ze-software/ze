# `show event delivery`

Show which peers feed which bus participants\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show event delivery`
- Registry path: `show event delivery`
- Mode: Read\-only
- Wire method: `ze-cmd:show-event-delivery`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: edges\, peers\, count
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

One block per peer\, one row per \`bus\` delivery participant on it\: the event types that participant is fed\, and the message types it may send toward that peer\. A token the event registry does not know is listed as unresolved and carries no edge\. Answer to \'why does my program see nothing from this peer\'\.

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
