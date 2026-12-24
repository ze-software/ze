# `show subscriber`

Show subscriber sessions \(narrow with \| limit id \<id\>\, full detail with \| extensive\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show subscriber`
- Registry path: `show subscriber`
- Mode: Read\-only
- Wire method: `ze-l2tp:subscriber-summary`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: ipv4\, ipv6\-prefix\, peer\-addr\, dns\-primary\, dns\-secondary
- Column order: id\, username\, access\-type\, state\, interface\, ipv4\, duration
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `extensive`: Show full detail for subscriber sessions; `limit id <value>`: Narrow subscriber sessions by subscriber ID
- Pipe aliases: none

Counts by access type \(PPPoE\, L2TP\, IPoE\) with lightweight session rows\. Narrow to one session with \'\| limit id \<id\>\' and request full per\-session detail \(assigned addresses\, DNS\, authentication state\, rates\, and accounting session ID\) with \'\| extensive\'\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Active subscriber sessions of every access type

Category: VPN and access

Ze lists PPPoE\, L2TP and IPoE sessions together\. VyOS has one command for each access type\.

## Vendor equivalents

### Junos MX
- `show subscribers` (verified, junos\-show\-subscribers)
  - Intent: Active subscriber sessions of every access type

### IOS XR
- `show subscriber session all` (verified, iosxr\-subscriber)
  - Intent: Active subscriber sessions of every access type

### SR OS
- `show service active-subscribers` (verified, nokia\-cmst\-26\-7\-a)
  - Intent: Active subscriber sessions of every access type

### VyOS
- `show ipoe-server sessions` (verified, vyos\-ipoe\-server)
  - Intent: Active subscriber sessions of every access type
- `show l2tp-server sessions` (verified, vyos\-l2tp)
  - Intent: Active subscriber sessions of every access type
- `show pppoe-server sessions` (verified, vyos\-pppoe\-server)
  - Intent: Active subscriber sessions of every access type
