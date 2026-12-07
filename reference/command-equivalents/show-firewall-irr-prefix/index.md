# `show firewall irr prefix`

Show the prefixes the firewall enforces for configured references\.

## Ze command

- Registry path: `show firewall irr prefix`
- Usage: `show firewall irr prefix`
- Mode: Read\-only
- Wire method: `ze-firewall:show-irr-prefix`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, when the answer has rows: match\, count\, first\, last\, display\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Narrow enforced prefixes by ASN or AS\-SET name
- Pipe aliases: none

Without a pipe filter\, lists all IPv4 and IPv6 prefixes the firewall enforces for every configured reference\. Narrow to one ASN or AS\-SET with \'show firewall irr prefix \| limit name \<asn\-or\-as\-set\>\'\.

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
