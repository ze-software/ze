# `show pppoe session`

List PPPoE sessions\, or show one \(narrow with \| limit id \<id\>\)\.

## Ze command

- Registry path: `show pppoe session`
- Usage: `show pppoe session`
- Mode: Read\-only
- Wire method: `ze-l2tp:pppoe-session`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: sid\, state\, mac\, interface\, service\-name\, ppp\-interface\, unit\, interface\-index\, created\-at
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit id <value>`: Narrow the PPPoE session list to one session by local session ID
- Pipe aliases: none

Without a pipe\, lists every live PPPoE session\, one row each\: session ID\, state\, client MAC\, access interface\, service name\, PPP interface and unit\, and creation time\. Narrow to one session with \'\| limit id \<id\>\'\. Zero is refused because RFC 2516 reserves it\, and an unknown id is refused with \'no session with sid\'\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### PPPoE subscriber sessions

Category: VPN and access

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
