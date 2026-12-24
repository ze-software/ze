# `create interface dummy name <name>`

Create a dummy \(loopback\-style\) interface\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `create interface dummy name <name>`
- Registry path: `create interface dummy name`
- Mode: Daemon
- Wire method: `ze-iface:interface-create-dummy`
- Backends: `kernel`
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `address`, `unit`
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The command is idempotent\. When a unit or address command under it fails\, and this command created the interface\, the interface is deleted again\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Interface name\. | The name identifies the interface on the local system\. |

## Mapping intents

### Create a dummy interface in the running system

Category: Interfaces

Ze creates the interface at once and writes nothing to the configuration\. VyOS creates a dummy interface with a configuration statement\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
