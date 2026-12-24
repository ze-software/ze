# `show fleet device inventory`

Show one managed device\'s reported inventory \(use \| limit name \<name\>\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show fleet device inventory`
- Registry path: `show fleet device inventory`
- Mode: Read\-only
- Wire method: `ze-managed:fleet-device-inventory`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: name\, connected\, reported\, status\, received\-at\, collected\-at\, software\-version\, model\, serial\, cpu\, nic\, memory\, storage\, dmi
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Select one managed device by name
- Pipe aliases: none

Show one managed device\'s latest reported hardware and software inventory\, or report that none has been received\. Narrow to a device with \| limit name \<name\>\.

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
