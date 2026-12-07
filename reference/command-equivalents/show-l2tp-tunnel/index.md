# `show l2tp tunnel`

Show full detail for one L2TP tunnel \(narrow with \| limit id \<id\>\)\.

## Ze command

- Registry path: `show l2tp tunnel`
- Usage: `show l2tp tunnel`
- Mode: Read\-only
- Wire method: `ze-l2tp:tunnel`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `history`
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, when the answer has rows: match\, count\, first\, last\, display\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit id <value>`: Narrow L2TP display output by local tunnel or session ID
- Pipe aliases: none

Narrow by local tunnel ID with \'\| limit id \<id\>\'\. Returns control channel state\, peer endpoint\, hello interval\, and all assigned sessions\. Zero is refused because RFC 2661 reserves it\, and an unknown ID is refused with \'no tunnel with local\-tid\'\.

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
