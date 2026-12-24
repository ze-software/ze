# `show config history <file>`

List available configuration rollback points\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show config history <file>`
- Registry path: `show config history`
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

Shows revisions with timestamps and commit metadata\. Pair with \'show config diff\' to review changes before rolling back\. Standard input has no revision history\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `file` | string | yes | any value of this type | Configuration filename on the answering host\. | A configuration filename on the answering host\. Daemon routes confine the path to configured directories\. |

## Mapping intents

### List the stored revisions of the configuration

Category: Configuration

Ze takes the name of the configuration file\. The SR OS command is not available in the classic CLI\.

## Vendor equivalents

### Junos MX
- `show system commit` (verified, junos\-show\-system\-commit)
  - Intent: List the stored revisions of the configuration

### IOS XR
- `show configuration commit list` (verified, iosxr\-config\-mgmt)
  - Intent: List the stored revisions of the configuration

### SR OS
- `show system management-interface commit-history` (verified, nokia\-cmst\-26\-7\-c)
  - Intent: List the stored revisions of the configuration

### VyOS
- `show system commit` (verified, vyos\-cli)
  - Intent: List the stored revisions of the configuration
