# `show config history`

List available configuration rollback points\.

## Ze command

- Registry path: `show config history`
- Usage: `show config history <file>`
- Mode: read\-only\, offline
- Wire method: `ze-config-cli:show-config-history`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: revision\, timestamp\, path\, state
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Shows revisions with timestamps and commit metadata\. Pair with \'show config diff\' to review changes before rolling back\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `file` | string | yes | any value of this type | Configuration file whose revisions are listed\. | The configuration whose stored revision history is listed\. Standard input has no revision history\. |

## Mapping intents

### Show running\, candidate\, and diffed configuration

Category: Configuration

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `compare` (verified, vyos\-cli)
  - Intent: Show running\, candidate\, and diffed configuration
- `show configuration` (verified, vyos\-cli)
  - Intent: Show running\, candidate\, and diffed configuration
