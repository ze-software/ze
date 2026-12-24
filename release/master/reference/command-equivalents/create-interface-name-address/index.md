# `create interface name <name> address <prefix>`

Add an IP address to an interface\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `create interface name <name> address <prefix>`
- Registry path: `create interface name address`
- Mode: Daemon
- Wire method: `ze-iface:interface-addr-add`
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

The interface must already exist\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Interface name\. | The name identifies the interface on the local system\. |
| `prefix` | union | yes | any value of this type | Interface address in CIDR form\. | Supply the interface address and prefix length\, for example 10\.0\.0\.1\/24\. Use the same value to remove it\. |

## Mapping intents

### Add an IP address to a running interface

Category: Interfaces

Ze changes the running interface at once and writes nothing to the configuration\. The vendors add an address with a configuration statement\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
