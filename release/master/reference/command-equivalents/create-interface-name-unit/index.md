# `create interface name <name> unit <vid>`

Add a VLAN sub\-interface \(802\.1Q tagged\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `create interface name <name> unit <vid>`
- Registry path: `create interface name unit`
- Mode: Daemon
- Wire method: `ze-iface:interface-unit-add`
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

The parent interface must already exist\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Interface name\. | The name identifies the interface on the local system\. |
| `vid` | uint | yes | any value of this type | VLAN ID\. | The 802\.1Q tag identifies the unit named \<name\>\.\<vid\>\. The valid range is 1 to 4094\. |

## Mapping intents

### Add a VLAN subinterface to the running system

Category: Interfaces

Ze changes the running interface at once and writes nothing to the configuration\. The vendors add a VLAN subinterface with a configuration statement\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
