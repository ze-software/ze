# `show fleet device`

Show one managed device by name \(use \| limit name \<name\>\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fleet device`
- Registry path: `show fleet device`
- Mode: Read\-only
- Wire method: `ze-managed:fleet-device`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `health`, `inventory`
- Answer shape: doc
- Address fields: source\-address
- Column order: name\, connected\, config\-state\, labels\, hub\-version\, device\-version\, running\-version\, last\-fetch\, last\-fetch\-result\, connected\-since\, last\-seen\, source\-address\, ever\-connected\, diverged\, removed\, unreadable\, relay\-grant\, relay\-profile\, first\-connected\, last\-ack\, ack\-version\, ack\-result\, ack\-error\, last\-fetch\-error\, persisted\, removed\-at
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Select one managed device by name
- Pipe aliases: none

Show one managed device\'s connection and configuration history on this hub\. Narrow to a device with \| limit name \<name\>\.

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
