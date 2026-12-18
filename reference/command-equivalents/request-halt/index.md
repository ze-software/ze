# `request halt`

Dump goroutine stacks to stderr\, then shut down as \'request shutdown\' does\.

## Ze command

- Registry path: `request halt`
- Usage: `request halt`
- Mode: Daemon
- Wire method: `ze-plugin:system-daemon-quit`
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

Ze writes every goroutine stack through the daemon logger at warning level\, with a 1 MB buffer\, and then stops the way \'request shutdown\' does\, stop drain included\. Use it where a daemon is stuck and the stacks are the evidence\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Halt or power off the system

Category: Lifecycle

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `poweroff` (verified, vyos\-cli)
  - Intent: Halt or power off the system
