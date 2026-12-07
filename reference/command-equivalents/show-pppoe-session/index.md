# `show pppoe session`

Show full detail for one PPPoE session \(narrow with \| limit id \<id\>\)\.

## Ze command

- Registry path: `show pppoe session`
- Usage: `show pppoe session`
- Mode: Read\-only
- Wire method: `ze-l2tp:pppoe-session`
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
- Command pipes: `limit id <value>`: Narrow PPPoE session detail by local session ID
- Pipe aliases: none

Narrow by local session ID with \'\| limit id \<id\>\'\. Returns discovery tags\, LCP\/NCP state\, assigned addresses\, and traffic counters\. Zero is refused because RFC 2516 reserves it\, and an unknown id is refused with \'no session with sid\'\. List all sessions with show pppoe sessions\.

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
