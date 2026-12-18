# `show subscriber`

Show subscriber sessions \(narrow with \| limit id \<id\>\, full detail with \| extensive\)\.

## Ze command

- Registry path: `show subscriber`
- Usage: `show subscriber`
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
