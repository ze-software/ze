# `request restart`

Restart the daemon with graceful\-restart state while keeping the host running\.

## Ze command

- Registry path: `request restart`
- Usage: `request restart`
- Mode: Daemon
- Wire method: `ze-plugin:system-daemon-restart`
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

When BGP graceful restart is enabled\, Ze saves the local restart marker before accepting the request\. If the write fails\, Ze reports the error and keeps serving\. On success\, Ze writes \'restart initiated\'\, then closes BGP sessions without a shutdown notification and stops the daemon\. A supervisor or foreground caller starts the next process\. The host stays running\. This command takes no arguments\.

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
