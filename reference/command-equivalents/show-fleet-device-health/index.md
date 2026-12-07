# `show fleet device health`

Show one managed device\'s reported component health \(use \| limit name \<name\>\)\.

## Ze command

- Registry path: `show fleet device health`
- Usage: `show fleet device health`
- Mode: Read\-only
- Wire method: `ze-managed:fleet-device-health`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: name\, connected\, reported\, status\, received\-at\, checked\-at\, components
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Select one managed device by name
- Pipe aliases: none

Show one managed device\'s latest reported component health status and per\-component results\, or report that none has been received\. Narrow to a device with \| limit name \<name\>\.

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
