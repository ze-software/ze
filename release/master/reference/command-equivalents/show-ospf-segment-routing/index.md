# `show ospf segment-routing`

Show OSPFv2 \(IPv4\) Segment Routing state \(RFC 8665\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ospf segment-routing`
- Registry path: `show ospf segment-routing`
- Mode: Read\-only
- Wire method: `ze-ospf:show-segment-routing`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The configured SRGB\/SRLB label ranges\, the advertised SR\-Algorithm\, this node\'s node Prefix\-SIDs\, and the Adjacency\-SIDs allocated per adjacency\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### OSPFv2 segment routing labels of this router

Category: Routing protocols

Ze shows the label ranges\, the algorithm\, the Prefix\-SIDs and the Adjacency\-SIDs of this router\. SR OS shows the Prefix\-SIDs only\, so give it the router\'s own ID\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS
- `show router ospf prefix-sids adv-router <router-id>` (verified, nokia\-cmst\-p)
  - Intent: OSPFv2 segment routing labels of this router

### VyOS

No equivalent listed.
