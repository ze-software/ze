# `request config archive <name>`

Copy the daemon\'s configuration to a named archive block\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request config archive <name>`
- Registry path: `request config archive`
- Mode: Daemon
- Wire method: `ze-config:archive-trigger`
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

Ze reads the configuration the daemon runs from and writes one copy to the location of the named archive block\, whatever trigger that block has\. The answer names the location\, with no credentials in it\. A name that matches no block under system archive is refused with the names that exist\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Archive block name | The archive block under system archive whose location receives the copy\. It does not label the copy\: the block\'s filename format names the file\. |

## Mapping intents

### Copy the running configuration to another location

Category: Configuration

Ze copies to a location named under system archive in the configuration\. The vendor commands take the destination on the command line\. The SR OS command belongs to the MD\-CLI\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `save configuration running <device:path>` (configuration mode) (verified, iosxr\-config\-mgmt)
  - Intent: Copy the running configuration to another location

### SR OS
- `admin save <url>` (verified, nokia\-md\-save)
  - Intent: Copy the running configuration to another location

### VyOS
- `save <url>` (configuration mode) (verified, vyos\-cli)
  - Intent: Copy the running configuration to another location
