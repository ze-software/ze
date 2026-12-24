# `show bfd profile`

Show BFD timer profiles with effective values\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show bfd profile`
- Registry path: `show bfd profile`
- Mode: Read\-only
- Wire method: `ze-bfd:show-profile`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, detect\-multiplier\, desired\-min\-tx\-us\, required\-min\-rx\-us\, passive
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Narrow BFD profiles by profile name
- Pipe aliases: none

Returns min\-tx\, min\-rx\, and detect\-multiplier after inheritance\. Use \'show bfd profile\' for every profile or \'show bfd profile \| limit name \<name\>\' for one profile\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### BFD timer profiles

Category: Routing protocols

SR OS calls the profile a BFD template\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS
- `show router bfd bfd-template` (verified, nokia\-cmst\-b)
  - Intent: BFD timer profiles

### VyOS

No equivalent listed.
