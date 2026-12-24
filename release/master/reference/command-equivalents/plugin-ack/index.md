# `plugin ack`

Choose sync or async event delivery\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `plugin ack`
- Registry path: `plugin ack`
- Mode: Read\-only
- Wire method: `ze-meta:bgp-plugin-ack`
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

sync\: Ze waits for your plugin to acknowledge each event before sending the next one\. Safer but slower\. async\: events fire without waiting\, giving higher throughput at the cost of backpressure control\.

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
