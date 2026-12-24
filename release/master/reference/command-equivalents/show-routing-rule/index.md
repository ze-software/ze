# `show routing rule`

Show active standalone fwmark routing rules\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show routing rule`
- Registry path: `show routing rule`
- Mode: Read\-only
- Wire method: `ze-routingtable:show-routing-rule`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, priority\, family\, mark\, mark\-mask\, input\-interface\, table\, table\-id
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit <name|family|table> <value>`: Narrow routing rules by name\, family\, or target routing table
- Pipe aliases: none

Lists active standalone fwmark policy routing rules managed by Ze \(show routing rule\)\, sorted by address family\, priority\, and rule name\. Each row shows the rule name\, priority\, family\, hexadecimal mark and mark\-mask\, optional input\-interface\, target routing table name\, and kernel table\-id\. Narrow results with \'\| limit name \<name\>\'\, \'\| limit family \<ipv4\|ipv6\>\'\, or \'\| limit table \<table\-name\>\'\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show routing rule` | Show all active standalone routing rules |
| `show routing rule \| limit name tproxy-v4` | Show a single routing rule by name |
| `show routing rule \| limit family ipv4` | Show IPv4 routing rules only |
| `show routing rule \| limit table tproxy` | Show routing rules targeting table tproxy |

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
