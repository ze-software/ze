# `show ospf interface`

Show OSPF\-enabled interfaces\.

## Ze command

- Registry path: `show ospf interface`
- Usage: `show ospf interface`
- Mode: Read\-only
- Wire method: `ze-ospf:show-interface`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: name\, area\, state\, network\-type\, cost\, neighbor\-count\, dr\, bdr\, priority\, passive\, hello\-interval\, dead\-interval
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `depth <value>`: Expand nested OSPF details up to depth N; `limit name <value>`: Narrow interfaces by name; `recursive`: Expand full OSPF details recursively
- Pipe aliases: none

Returns area\, network\-type\, cost\, ISM state\, DR\/BDR\, hello\/dead intervals\, priority\, and passive flag per interface\. Expand full ISM state\, all three timers\, and opaque\-capable neighbor count with \| depth 2 or \| recursive\.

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
