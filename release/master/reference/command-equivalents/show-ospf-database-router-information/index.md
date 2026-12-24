# `show ospf database router-information`

Show the Router Information LSAs \(RFC 7770\) for both address families\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ospf database router-information`
- Registry path: `show ospf database router-information`
- Mode: Read\-only
- Wire method: `ze-ospf:show-database-router-information`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: af\, scope\, advertising\-router\, effective\-instance\, informational\-capabilities
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit address-family <value>`: Narrow output to one running OSPFv3 address family
- Pipe aliases: none

OSPFv2 opaque type 4 and OSPFv3 function code 12\, decoded into the advertised informational capability bits and the TLV list\. Narrow the OSPFv3 part to one address family with \| limit address\-family \<af\>\.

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
