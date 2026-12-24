# `show ospf ipv6 segment-routing`

Show OSPFv3 \(IPv6\) Segment Routing state \(RFC 8666\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ospf ipv6 segment-routing`
- Registry path: `show ospf ipv6 segment-routing`
- Mode: Read\-only
- Wire method: `ze-ospf:show-ipv6-segment-routing`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: address\-family\, instance\-id\, family\, enabled\, srgb\, srlb\, prefix\-sids\, adj\-sids
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit address-family <value>`: Narrow output to one running OSPFv3 address family
- Pipe aliases: none

The configured SRGB\/SRLB label ranges\, the advertised SR\-Algorithm\, this node\'s node Prefix\-SIDs\, and the Adjacency\-SIDs allocated per adjacency\. Narrow with \| limit address\-family \<af\>\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### OSPFv3 segment routing labels of this router

Category: Routing protocols

Ze shows the label ranges\, the algorithm\, the Prefix\-SIDs and the Adjacency\-SIDs of this router\. SR OS shows the Prefix\-SIDs only\, so give it the router\'s own ID\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS
- `show router ospf3 prefix-sids adv-router <router-id>` (verified, nokia\-cmst\-p)
  - Intent: OSPFv3 segment routing labels of this router

### VyOS

No equivalent listed.
