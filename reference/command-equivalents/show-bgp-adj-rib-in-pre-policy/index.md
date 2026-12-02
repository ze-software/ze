# `show bgp adj-rib-in pre-policy`

Show original received routes and the state of their capture\.

## Ze command

- Registry path: `show bgp adj-rib-in pre-policy`
- Usage: `show bgp adj-rib-in pre-policy`
- Mode: Read\-only
- Wire method: `not listed`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: peer\, peer\-name\, family\, prefix\, destination\, next\-hop\, path\-id\, as\-path\, origin\, local\-preference\, med\, community
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save\, match\, count\, first\, last\, display\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `exact <value>`: Show one exact destination prefix; `family <value>`: Filter routes by address family; `peer <value>`: Filter watched peers by name or address
- Pipe aliases: none

Displays paths retained before import policies accept\, edit or reject them\. Configure bgp pre\-policy\-rib to retain a peer and family\. A partial capture shows the paths held and names the missing coverage\.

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
