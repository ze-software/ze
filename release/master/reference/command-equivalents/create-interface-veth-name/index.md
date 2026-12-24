# `create interface veth name <name> <peer>`

Create a veth pair \(two linked virtual Ethernet interfaces\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `create interface veth name <name> <peer>`
- Registry path: `create interface veth name`
- Mode: Daemon
- Wire method: `ze-iface:interface-create-veth`
- Backends: `kernel`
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

The peer name is the second value and is required\. A second create of the same name changes nothing and reports that the pair is present\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Interface name\. | The name identifies the interface on the local system\. |
| `peer` | string | yes | any value of this type | Peer interface name | The name of the second end\. Both ends appear in the kernel after the one command\. |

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
