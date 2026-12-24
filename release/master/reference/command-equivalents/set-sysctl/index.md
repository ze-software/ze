# `set sysctl <key> <value>`

Set a transient sysctl value\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `set sysctl <key> <value>`
- Registry path: `set sysctl`
- Mode: Daemon
- Wire method: `ze-sysctl:set-sysctl`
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

The value is written to the kernel at once and held as a transient value\: it overrides a default a component declared\, and it is refused for a key the configuration sets\. Nothing is written to the configuration\, so a restart returns the key to what the configuration and the defaults state\. A word typed after the value is refused\, so a value of several words is quoted\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `key` | string | yes | any value of this type | Sysctl key\. | The kernel\-native name of the tunable\, for example net\.ipv4\.conf\.all\.forwarding\. A key Ze knows is checked against its type and range\; the kernel refuses a value it cannot take for any other\. |
| `value` | string | yes | any value of this type | Value to write\. | The value written to the key\. |

## Mapping intents

### Set a temporary kernel parameter

Category: System

The change takes effect immediately and expires when Ze restarts\. Ze refuses a key set in the configuration\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
