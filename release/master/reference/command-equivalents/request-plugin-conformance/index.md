# `request plugin conformance <name>`

Check a configured external plugin against the plugin protocol\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request plugin conformance <name>`
- Registry path: `request plugin conformance`
- Mode: Daemon
- Wire method: `ze-plugin:request-conformance`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: check\, stage\, verdict\, reason\, fix
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Starts one external plugin endpoint already accepted in the running configuration in declare mode\, in its accepted working directory\, and judges its output with the daemon\'s Stage 1 check table\. Unconfigured names\, staged candidates\, and removed endpoints are refused without starting any program\. Requires edit authorization\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Name of the accepted external plugin endpoint to check\. | Configured external bus endpoint name accepted in the running configuration\. |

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
