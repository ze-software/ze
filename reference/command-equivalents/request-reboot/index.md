# `request reboot`

Gracefully shutdown then reboot the system\.

## Ze command

- Registry path: `request reboot`
- Usage: `request reboot`
- Mode: Daemon
- Wire method: `ze-plugin:system-daemon-reboot`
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

The daemon must have a reboot action installed\, including on a router running without BGP\. When BGP graceful restart is enabled\, Ze saves the local restart marker before accepting the request\. A storage error leaves the daemon and its peers running\. On success\, Ze writes \'reboot initiated\' before starting teardown for the host reboot\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Reboot the system

Category: Lifecycle

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `reboot` (verified, vyos\-cli)
  - Intent: Reboot the system
