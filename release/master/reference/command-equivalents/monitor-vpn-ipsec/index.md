# `monitor vpn ipsec`

Watch IPsec SA events as they happen\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `monitor vpn ipsec`
- Registry path: `monitor vpn ipsec`
- Mode: Read\-only
- Wire method: `ze-ike:monitor-vpn-ipsec`
- Backends: any backend
- Task support: required: the MCP server always answers with a task handle
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: remote\-address
- Column order: timestamp\, type\, peer\-name\, initiator\-spi\, responder\-spi\, remote\-address\, auth\-method\, inbound\-spi\, outbound\-spi\, if\-id
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Streams sa\-up\, sa\-down\, child\-up\, child\-down\, and child\-rekey events\. Use it to debug a tunnel flap or a rekey problem\.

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
