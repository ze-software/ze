# `request reload`

Reload the configuration without restarting\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request reload`
- Registry path: `request reload`
- Mode: Daemon
- Wire method: `ze-plugin:system-daemon-reload`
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

Ze reads the config from disk\, verifies it with every plugin that asked for the config roots\, and then applies it to each\. Every plugin verifies before any plugin applies\. A failure at any step answers \'reload failed\: \<error\>\'\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Read the configuration file again and apply it

Category: Lifecycle

The system does not reboot\. On IOS XR the word reload means a reboot\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
