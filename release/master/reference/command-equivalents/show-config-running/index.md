# `show config running`

Show the configuration the running daemon applied\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show config running`
- Registry path: `show config running`
- Mode: Read\-only
- Wire method: `ze-config:show-config-running`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `implied`: Include registered defaults and implied configuration beside written config
- Pipe aliases: none

The running daemon answers with the configuration it applied\, from memory\, not from a file\. A reload the daemon refused leaves this answer unchanged\, while the config file already holds the refused text\. Secret values are replaced with a placeholder\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Show the running configuration

Category: Configuration

Ze answers from the daemon\'s memory and hides secret values\. A reload that Ze refused does not change this answer\. The SR OS command belongs to the MD\-CLI\.

## Vendor equivalents

### Junos MX
- `show configuration` (verified, junos\-show\-configuration)
  - Intent: Show the running configuration

### IOS XR
- `show running-config` (verified, iosxr\-config\-mgmt)
  - Intent: Show the running configuration

### SR OS
- `admin show configuration` (verified, nokia\-mdcli\-workflow)
  - Intent: Show the running configuration

### VyOS
- `show configuration` (verified, vyos\-cli)
  - Intent: Show the running configuration
