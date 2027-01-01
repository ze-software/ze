# `show fleet device health`

List the component health each managed device reported to this hub\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fleet device health`
- Registry path: `show fleet device health`
- Mode: Read\-only
- Wire method: `ze-managed:fleet-device-health`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, connected\, reported\, status\, received\-at\, checked\-at\, components\, removed
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Select one managed device by name
- Pipe aliases: none

List the latest component health that each managed device reported\, one row for each device you may read\, with its overall status and per\-component results\, and status not\-reported when the hub received none\. A device the hub only remembers is marked removed\. Narrow to one device with \| limit name \<name\>\.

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
