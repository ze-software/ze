# `show pppoe session`

List PPPoE sessions\, or show one \(narrow with \| limit id \<id\>\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show pppoe session`
- Registry path: `show pppoe session`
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

### List the PPPoE subscriber sessions

Category: VPN and access

SR OS lists the sessions of one service at a time\.

## Vendor equivalents

### Junos MX
- `show pppoe sessions` (verified, junos\-show\-pppoe\-sessions)
  - Intent: List the PPPoE subscriber sessions

### IOS XR
- `show pppoe interfaces all` (verified, iosxr\-pppoe)
  - Intent: List the PPPoE subscriber sessions

### SR OS
- `show service id <service-id> pppoe session` (verified, nokia\-cmst\-s)
  - Intent: List the PPPoE subscriber sessions

### VyOS
- `show pppoe-server sessions` (verified, vyos\-pppoe\-server)
  - Intent: List the PPPoE subscriber sessions
