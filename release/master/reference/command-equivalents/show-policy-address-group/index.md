# `show policy address-group`

Show sourced policy address\-group status\, members\, and history\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show policy address-group`
- Registry path: `show policy address-group`
- Mode: Read\-only
- Wire method: `ze-addressgroup:show`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: ipv4\, ipv6\, addresses
- Column order: name\, source\, members\-ipv4\, members\-ipv6\, fetched\-at\, validated\-at\, last\-outcome\, next\-attempt\, stale\-since\, unparsed\-lines\, first\-bad\-line
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Narrow sourced policy address groups by group name
- Pipe aliases: none

Lists each configured URL\- or DNS\-sourced policy address group with its source\, IPv4 and IPv6 member counts\, fetch and validation times\, last outcome\, next scheduled attempt\, stale timestamp\, skipped line diagnostics\, members\, and bounded change history\. Narrow to one group with a group name or \'\| limit name \<group\>\'\.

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
