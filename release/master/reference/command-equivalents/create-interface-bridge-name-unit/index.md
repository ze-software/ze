# `create interface bridge name <name> unit <vid>`

Add a VLAN sub\-interface to the interface\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `create interface bridge name <name> unit <vid>`
- Registry path: `create interface bridge name unit`
- Mode: Daemon
- Wire method: `ze-iface:interface-unit-add`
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

For a VLAN unit\, give the parent interface name\. The VLAN id is 1 to 4094\, and the new interface is named \<name\>\.\<vid\>\. The parent interface is created first when it is absent\, and deleted again when this step fails\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Interface name\. | The name identifies the interface on the local system\. |
| `vid` | uint | yes | any value of this type | VLAN ID\. | The 802\.1Q tag identifies the unit named \<name\>\.\<vid\>\. The valid range is 1 to 4094\. |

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
