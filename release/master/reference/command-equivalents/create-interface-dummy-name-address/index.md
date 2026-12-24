# `create interface dummy name <name> address <prefix>`

Add an IP address to the interface\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `create interface dummy name <name> address <prefix>`
- Registry path: `create interface dummy name address`
- Mode: Daemon
- Wire method: `ze-iface:interface-addr-add`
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

The address is written in CIDR form\, for example 10\.0\.0\.1\/32\. The interface is created first when it is absent\, and deleted again when this step fails\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Interface name\. | The name identifies the interface on the local system\. |
| `prefix` | union | yes | any value of this type | Interface address in CIDR form\. | Supply the interface address and prefix length\, for example 10\.0\.0\.1\/24\. Use the same value to remove it\. |

## Mapping intents

### Add an IP address to a dummy interface in the running system

Category: Interfaces

Ze creates the dummy interface first when it does not exist\, and writes nothing to the configuration\. VyOS does both with a configuration statement\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
