# `show vpp`

Show VPP lifecycle and stats\-segment telemetry status\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show vpp`
- Registry path: `show vpp`
- Mode: Read\-only
- Wire method: `ze-vpp:show-vpp`
- Backends: `vpp`
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `runtime`, `trace`
- Answer shape: doc
- Address fields: none
- Column order: enabled\, start\-method\, connected\, api\-socket\, telemetry\; name\, enabled\, state\, last\-poll\, last\-error
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: `telemetry`: Show VPP stats\-segment telemetry status and groups (`get telemetry`)

Show VPP lifecycle state\, API socket connectivity\, and stats\-segment telemetry status including per\-group health\. Use \`show vpp \| telemetry\` \(or \`show vpp telemetry\`\) to inspect the telemetry subtree alone\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show vpp` | Show VPP lifecycle state and stats\-segment telemetry health\. |
| `show vpp \| telemetry` | Show VPP stats\-segment telemetry connectivity and per\-group status\. |
| `show vpp \| json` | Show VPP lifecycle and telemetry status as JSON\. |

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
