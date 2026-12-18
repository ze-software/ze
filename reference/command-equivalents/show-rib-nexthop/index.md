# `show rib nexthop`

Show each tracked next hop and how it resolves\.

## Ze command

- Registry path: `show rib nexthop`
- Usage: `show rib nexthop`
- Mode: Read\-only
- Wire method: `ze-sysrib:show-rib-nexthop`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: next\-hop\, direct\-next\-hop\, dependents
- Column order: next\-hop\, resolved\, direct\-next\-hop\, igp\-metric\, dependents
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Lists each next hop the resolver tracks\, under next\-hops\: whether it resolves\, the directly connected next hop it resolves to\, the IGP metric of the way there and the prefixes that depend on it\. The command takes no argument and none of the \| limit keys or views of show rib\: a word typed after it is refused\.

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
