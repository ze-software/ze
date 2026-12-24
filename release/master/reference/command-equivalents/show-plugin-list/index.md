# `show plugin list`

List the plugins compiled into this binary\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show plugin list`
- Registry path: `show plugin list`
- Mode: read\-only\, offline
- Wire method: `ze-plugin:show-list`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, description\, outcome\, families\, rfcs\, capabilities\, config\-roots\, dependencies\, optional\-dependencies\, start\-after\, features\, yang\, nlri\-decoder\, nlri\-encoder\, reason
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Each row carries the plugin name\, what it does\, the address families it handles\, the RFCs it implements\, the BGP capability codes it owns\, the config roots that load it\, the plugins it depends on\, uses when present or starts after\, its features\, whether it carries a YANG schema\, an NLRI decoder or an NLRI encoder\, the setup outcome its own init\(\) recorded \(succeeded\, soft\-failure\, hard\-failure or unknown\) and the reason the plugin gave\. A plugin that recorded nothing is listed as unknown\, never omitted\, and a plugin that recorded and then did not register keeps its row\. The outcome replays a past event\: it was recorded once\, before main\(\)\, and this command reads it back\. \'show health\' answers the other question\, by running a probe now and reporting what the daemon is doing at this moment\.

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
