# `clear policy address-group <name>`

Clear stored members of a sourced policy address group\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear policy address-group <name>`
- Registry path: `clear policy address-group`
- Mode: Daemon
- Wire method: `ze-addressgroup:clear`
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

Cancels any in\-flight fetch\, writes a durable clear tombstone that pauses automatic polling\, removes the stored dataset and DNS answers\, notifies consumers\, and waits for firewall enforcement withdrawal\. Polling resumes only on an explicit \'update policy address\-group \<name\>\'\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Sourced policy address\-group name\. | Name of a configured URL\- or DNS\-sourced policy address group\. Static cidr\-only groups and unknown names are refused\. |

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
