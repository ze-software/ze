# `request halt`

Dump goroutine stacks to stderr\, then shut down as \'request shutdown\' does\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request halt`
- Registry path: `request halt`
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

### Log the state of a stuck Ze daemon\, then stop it

Category: Lifecycle

Ze does not halt the machine\. On Junos\, request system halt does\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
