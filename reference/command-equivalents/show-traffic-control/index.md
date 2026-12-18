# `show traffic control`

Show traffic control \(QoS\) configuration per interface\.

## Ze command

- Registry path: `show traffic control`
- Usage: `show traffic control`
- Mode: Read\-only
- Wire method: `ze-traffic:show-traffic`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: interface\, qdisc\, handle\, rate\-bps\, class\-count\, filter\-count\, bytes\, packets\, drops\, overlimits\, qlen\, backlog\, requeues
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Show the full qdisc and class breakdown of one interface
- Pipe aliases: none

Bare output lists every interface with its qdisc type and class\/filter counts\. Pipe through \'\| limit name \<interface\>\' to show the full qdisc and class breakdown of one interface\. Use this to verify your shaping is applied\.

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
