# `show plugin declarations`

Show what each plugin declares about its command surface\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show plugin declarations`
- Registry path: `show plugin declarations`
- Mode: read\-only\, offline
- Wire method: `ze-plugin:show-declarations`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `config`
- Answer shape: tab
- Address fields: none
- Column order: name\, kind\, state\, commands\, pipes\, reason
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Each row names one plugin\, says whether its code is in this binary or in another one\, and carries the commands it serves and the pipe aliases it puts on them\. Add \'config \<path\>\' and the plugins that file declares gain a row too\, external ones included\. A plugin whose declaration could not be read keeps its row and says why in the state field\, so a plugin is never missing from the answer\. \'show plugin list\' answers the other question\, which plugins this binary carries and what each plugin\'s own init\(\) recorded\.

## Arguments

No command-specific arguments listed.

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
