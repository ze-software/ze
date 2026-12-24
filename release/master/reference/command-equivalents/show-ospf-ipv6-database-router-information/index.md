# `show ospf ipv6 database router-information`

Show the OSPFv3 Router Information LSAs \(RFC 7770\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ospf ipv6 database router-information`
- Registry path: `show ospf ipv6 database router-information`
- Mode: Read\-only
- Wire method: `ze-ospf:show-ospfv3-database-router-information`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: af\, address\-family\, instance\-id\, scope\, advertising\-router\, effective\-instance\, informational\-capabilities
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit address-family <value>`: Narrow output to one running OSPFv3 address family
- Pipe aliases: none

The LSA carries function code 12\. Each one decodes into its capability bits and its TLVs\. Narrow with \| limit address\-family \<af\>\.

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
