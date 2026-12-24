# `request log level <logger> <disabled|debug|info|warn|err>`

Change a subsystem\'s log level without restarting\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request log level <logger> <disabled|debug|info|warn|err>`
- Registry path: `request log level`
- Mode: Daemon
- Wire method: `ze-log:bgp-log-set`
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

Takes effect immediately\. Set to debug when troubleshooting\, then back to info when you are done\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `logger` | string | yes | any value of this type | Logger\/subsystem name | The name of a registered logger\, as \'show log levels\' lists it\. A name no logger registered is refused\. |
| `target` | enum | yes | `disabled`, `debug`, `info`, `warn`, `err` | Target log level | The level the logger writes at from now on\. The value is matched without regard to case\, and \'error\' and \'warning\' are accepted as spellings of err and warn\. |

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
