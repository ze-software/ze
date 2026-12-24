# `delete interface name <name> address <prefix>`

Remove an IP address from an interface\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `delete interface name <name> address <prefix>`
- Registry path: `delete interface name address`
- Mode: Daemon
- Wire method: `ze-iface:interface-addr-del`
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

Give the address in the same CIDR form it was added with\. The interface stays\, and only that address goes\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Interface name\. | The name identifies the interface on the local system\. |
| `prefix` | union | yes | any value of this type | Interface address in CIDR form\. | Supply the interface address and prefix length\, for example 10\.0\.0\.1\/24\. Use the same value to remove it\. |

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
