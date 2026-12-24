# `debug ospf inject disable`

Disable OSPF debug LSA injection\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `debug ospf inject disable`
- Registry path: `debug ospf inject disable`
- Mode: Daemon
- Wire method: `ze-ospf:debug-inject-disable`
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

One flag covers both address families\, so this stops IPv4 and IPv6 injection together\. An inject after it fails with \'debug injection not enabled \(run \`debug ospf inject enable\`\)\'\. The flag is never written to the config\, so a reboot returns the router to injection off\.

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
