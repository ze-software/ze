# `show network instance`

Show the network instances with their kernel tables and interfaces\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show network instance`
- Registry path: `show network instance`
- Mode: Read\-only
- Wire method: `ze-networkinstance:show-instance`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, table\-id\, state\, interfaces
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit <name|table> <value>`: Narrow network instances by name or kernel table ID
- Pipe aliases: none

Each row gives the name of an instance\, its kernel routing table\, its state and its interfaces\. The default instance is always present\, in the kernel main table\, and it lists every configured interface that no other instance has\. The loopback is not listed\. Narrow the answer with \'\| limit name \<name\>\' or \'\| limit table \<id\>\'\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show network instance` | Show every network instance |
| `show network instance \| limit name default` | Show one network instance by name |
| `show network instance \| limit table 254` | Show the network instance of a kernel table |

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
