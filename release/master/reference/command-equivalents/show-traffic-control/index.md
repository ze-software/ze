# `show traffic control`

Show traffic control \(QoS\) configuration per interface\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show traffic control`
- Registry path: `show traffic control`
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

### Show the shaping and queue counters of one interface

Category: Interfaces

`show traffic control | limit name <interface>`

Ze shows the queueing disciplines and classes of the interface\. Junos shows the applied policy and the queue counters with two commands\. SR OS shows the rates of each scheduler and queue on the port\.

## Vendor equivalents

### Junos MX
- `show class-of-service interface <interface>` (verified, junos\-show\-class\-of\-service\-interface)
  - Intent: Show the shaping and queue counters of one interface
- `show interfaces queue <interface>` (verified, junos\-interfaces\-queue)
  - Intent: Show the shaping and queue counters of one interface

### IOS XR
- `show policy-map interface <interface>` (verified, iosxr\-qos)
  - Intent: Show the shaping and queue counters of one interface

### SR OS
- `show qos scheduler-hierarchy port <port>` (verified, nokia\-cmst\-26\-7\-p2)
  - Intent: Show the shaping and queue counters of one interface

### VyOS

No equivalent listed.
