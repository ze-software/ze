# `request bgp adj-rib-in revalidate <family> <prefix>`

List the installed routes of one prefix for revalidation\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request bgp adj-rib-in revalidate <family> <prefix>`
- Registry path: `request bgp adj-rib-in revalidate`
- Mode: Daemon
- Wire method: `ze-bgp:adj-rib-in-revalidate`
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

Answers the installed routes of one prefix\, so a validator can validate them again\. The family comes first\, then the prefix\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `family` | string | yes | any value of this type | Address family | The family of the prefix\, such as ipv4\/unicast\. |
| `prefix` | string | yes | any value of this type | Route prefix | The prefix whose installed routes are answered\. |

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
