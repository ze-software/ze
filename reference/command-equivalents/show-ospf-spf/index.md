# `show ospf spf`

Show recent OSPF SPF runs\.

## Ze command

- Registry path: `show ospf spf`
- Usage: `show ospf spf`
- Mode: Read\-only
- Wire method: `ze-ospf:show-spf`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: area\, node\-count\, duration\-seconds\, pending\, current\-delay\-ms
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `depth <value>`: Expand nested OSPF details up to depth N; `recursive`: Expand full OSPF details recursively
- Pipe aliases: none

Returns the most recent per\-area SPF runs with their timestamp\, duration\, node count\, and pending state\. Expand per\-prefix candidate paths\, winning cost\, and RFC 2328 section 16\.4 tie\-break explanations with \| depth 2 or \| recursive\.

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
