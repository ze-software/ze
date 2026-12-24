# `show firewall irr`

Show the IRR lists the firewall enforces\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show firewall irr`
- Registry path: `show firewall irr`
- Mode: Read\-only
- Wire method: `ze-firewall:show-irr-status`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `prefix`
- Answer shape: tab
- Address fields: none
- Column order: name\, type\, status\, ipv4\-count\, ipv6\-count\, as\-set\, server\, generation\, refreshed\-at\, data\-age\-seconds
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists each configured reference with the stored copy the firewall enforces for it\: its status\, prefix counts\, server\, generation\, check and refresh times\. Use this to confirm that IRR prefix\-lists are stored and current before committing firewall config\.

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
