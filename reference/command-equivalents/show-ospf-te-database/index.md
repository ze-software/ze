# `show ospf te-database`

Show the OSPF Traffic Engineering Database \(RFC 3630 \/ RFC 5392\)\.

## Ze command

- Registry path: `show ospf te-database`
- Usage: `show ospf te-database`
- Mode: Read\-only
- Wire method: `ze-ospf:show-te-database`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: address\, local\-addresses\, remote\-addresses\, remote\-asbr\-ipv4\, remote\-asbr\-ipv6
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Router addresses plus TE links with their Link ID\, local\/remote address\, link type\, TE metric\, bandwidths\, admin group\, and \(for inter\-AS links\) remote AS and remote ASBR\.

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
