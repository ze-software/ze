# `delete interface name`

Delete an interface from the kernel\.

## Ze command

- Registry path: `delete interface name`
- Usage: `delete interface name <name>`
- Mode: Daemon
- Wire method: `ze-iface:interface-delete`
- Backends: any backend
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

The dispatcher calls this same command to undo a compound create\. An interface it created is deleted when the unit or address step after it fails\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Interface name | The interface to delete\. The unit and address forms below keep this interface and remove one unit or one address of it\. |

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
