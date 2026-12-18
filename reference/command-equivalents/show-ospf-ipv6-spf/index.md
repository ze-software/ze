# `show ospf ipv6 spf`

Show the OSPFv3 \(IPv6\) per\-area SPF run history\.

## Ze command

- Registry path: `show ospf ipv6 spf`
- Usage: `show ospf ipv6 spf`
- Mode: Read\-only
- Wire method: `ze-ospf:show-ospfv3-spf`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: address\-family\, instance\-id\, area\, node\-count\, duration\-seconds\, pending\, current\-delay\-ms
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `depth <value>`: Expand nested OSPF details up to depth N; `limit address-family <value>`: Narrow output to one running OSPFv3 address family; `recursive`: Expand full OSPF details recursively
- Pipe aliases: none

The history is read from every running OSPFv3 address family\, and each run names its address\-family and instance\-id\. Narrow with \| limit address\-family \<af\> and expand per\-prefix SPF tie\-break explanations with \| depth 2 or \| recursive\.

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
