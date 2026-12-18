# `show ospf ipv6 segment-routing`

Show OSPFv3 \(IPv6\) Segment Routing state \(RFC 8666\)\.

## Ze command

- Registry path: `show ospf ipv6 segment-routing`
- Usage: `show ospf ipv6 segment-routing`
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
