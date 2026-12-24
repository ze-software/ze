# `show ospf interface`

Show OSPF\-enabled interfaces\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ospf interface`
- Registry path: `show ospf interface`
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

### OSPFv2 interface state

Category: Routing protocols

Add \| recursive for the full state and timers\, or \| limit name \<name\> for one interface\.

## Vendor equivalents

### Junos MX
- `show ospf interface` (verified, junos\-ospf\-interface)
  - Intent: OSPFv2 interface state

### IOS XR
- `show ospf interface` (verified, iosxr\-ospf\-commands)
  - Intent: OSPFv2 interface state

### SR OS
- `show router ospf interface` (verified, nokia\-cmst\-i)
  - Intent: OSPFv2 interface state

### VyOS
- `show ip ospf interface` (verified, vyos\-ospf)
  - Intent: OSPFv2 interface state
