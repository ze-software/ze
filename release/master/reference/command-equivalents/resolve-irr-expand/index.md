# `resolve irr expand <as-set>`

Expand an AS\-SET into its member AS numbers\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `resolve irr expand <as-set>`
- Registry path: `resolve irr expand`
- Mode: Read\-only
- Wire method: `ze-resolve:irr-expand`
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

Recursively resolves nested AS\-SET objects via WHOIS into a flat list\. Useful for building prefix filters from IRR data\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `as-set` | string | yes | any value of this type | IRR AS\-SET name\. | Use an AS\-SET name such as AS\-EXAMPLE or a qualified name such as AS64500\:AS\-EXAMPLE\. |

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
