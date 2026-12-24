# `request bgp adj-rib-in enable-validation`

Turn the validation gate on\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp adj-rib-in enable-validation [refresh] [timeout <timeout>]`
- Registry path: `request bgp adj-rib-in enable-validation`
- Mode: Daemon
- Wire method: `ze-bgp:adj-rib-in-enable-validation`
- Backends: any backend
- Task support: forbidden: the MCP server never answers with a task handle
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

Turns the validation gate on\, so each new route waits in the pending state until a validator decides it\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `refresh` | flag | no | any value of this type | Revalidate the installed routes too | Given\, the installed routes are suspended for validation again and listed in the answer\. |
| `timeout` | uint | no | any value of this type | Validation timeout in seconds | Seconds a route waits for a decision before it is installed\. Absent\, the current timeout stays\. |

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
