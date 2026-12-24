# `monitor ping <destination>`

Continuous ping with live loss and RTT statistics\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `monitor ping <destination> [interval <interval>] [timeout <timeout>] [count <count>] [size <size>]`
- Registry path: `monitor ping`
- Mode: read\-only\, offline
- Wire method: `ze-ping:monitor-ping`
- Backends: any backend
- Task support: required: the MCP server always answers with a task handle
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: target
- Column order: seq\, status\, rtt\-ms\, target\, next\-hop\-mtu
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Pings \<destination\> until you stop it\. Adjust interval and timeout as needed\. Shows running min\/avg\/max RTT and packet loss\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `destination` | string | yes | any value of this type | Host or IP address to probe\. | The value is the first bare word of the command\, or follows the destination keyword\. Give a hostname or IP address\. |
| `interval` | string | no | any value of this type | Time between two echo requests\. | The value is the time between two echo requests\, in Go duration syntax\, 100ms to 30s\. Absent\, the value is 1s\. |
| `timeout` | string | no | any value of this type | Timeout duration\. | The value is the time Ze waits for each reply\, in Go duration syntax\, 1s to 30s\. Absent\, the value is 5s\. |
| `count` | uint | no | any value of this type | Number of echo requests before the stream stops\. | Ze sends this many echo requests and stops\. Absent\, the stream runs until you stop it\, and the one\-shot answer of the API surfaces sends 5\. |
| `size` | uint | no | any value of this type | ICMP echo payload size in bytes\. | Set the number of bytes in each echo payload\. The default is the engine\'s standard payload size\. |

## Mapping intents

### Ping until stopped

Category: Diagnostics

Ze updates the loss and round\-trip statistics while it runs\. Junos and VyOS print them when you press Ctrl\+c\.

## Vendor equivalents

### Junos MX
- `ping <host>` (verified, junos\-ping)
  - Intent: Ping until stopped

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `ping <host>` (verified, vyos\-troubleshooting)
  - Intent: Ping until stopped
