# `monitor system netlink`

Watch kernel networking changes in real time\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `monitor system netlink [route|link|address|all]`
- Registry path: `monitor system netlink`
- Mode: Read\-only
- Wire method: `ze-iface:monitor-system-netlink`
- Backends: any backend
- Task support: required: the MCP server always answers with a task handle
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: prefix\, gateway\, address
- Column order: timestamp\, type\, action\, interface\, prefix\, gateway\, address\, state\, mtu\, mac\, table\, protocol\, scope\, priority\, interface\-index\, loopback
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Streams netlink events\: route adds and deletes\, link state changes\, address assignments\. Filter with route\, link\, address\, or all\.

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
