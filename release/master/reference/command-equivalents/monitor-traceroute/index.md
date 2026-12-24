# `monitor traceroute <destination>`

Live mtr\-style traceroute that updates continuously\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `monitor traceroute <destination> [max-hops <max-hops>] [timeout <timeout>]`
- Registry path: `monitor traceroute`
- Mode: read\-only\, offline
- Wire method: `ze-traceroute:monitor-traceroute`
- Backends: any backend
- Task support: required: the MCP server always answers with a task handle
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: addr
- Column order: ttl\, addr\, rtt\-ms
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Shows each hop with running RTT statistics\. Keeps probing so you can watch path changes and latency shifts over time\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `destination` | string | yes | any value of this type | Host or IP address to probe\. | The value is the first bare word of the command\, or follows the destination keyword\. Give a hostname or IP address\. |
| `max-hops` | uint | no | any value of this type | Maximum number of hops\. | The value is the largest time\-to\-live the stream probes\. Absent\, the stream probes 30 hops\, and the live view and the one\-shot round of the API surfaces probe 16\. |
| `timeout` | string | no | any value of this type | Longest wait of each round\, 1s to 30s\. | The value is the longest time each round waits for its answers\, in Go duration syntax\, 1s to 30s\. A hop that has not answered by then reads \*\. A round ends sooner once every hop up to the target has answered\. A streamed round lasts at least one second\. Absent\, the value is 1s\. |

## Mapping intents

### Live traceroute with statistics per hop

Category: Diagnostics

## Vendor equivalents

### Junos MX
- `traceroute monitor <host>` (verified, junos\-traceroute\-monitor)
  - Intent: Live traceroute with statistics per hop

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `monitor traceroute <destination>` (verified, vyos\-troubleshooting)
  - Intent: Live traceroute with statistics per hop
