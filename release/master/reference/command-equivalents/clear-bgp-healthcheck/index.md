# `clear bgp healthcheck <name>`

Reset a healthcheck probe to INIT\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `clear bgp healthcheck <name>`
- Registry path: `clear bgp healthcheck`
- Mode: Daemon
- Wire method: `ze-bgp:clear-healthcheck`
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

The probe\'s route is withdrawn and its state machine restarts at INIT\. It checks again once the old probe\'s exit has finished\, so the reply can return before the withdraw has run\. A disabled probe is refused\. A word typed after the probe name is refused\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Probe name\. | The name of a configured probe\, as show bgp healthcheck lists it\. |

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
