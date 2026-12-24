# `show ping <destination>`

Ping a target from the router itself\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show ping <destination> [count <count>] [size <size>] [timeout <timeout>] [do-not-fragment <honor-cache|bypass-cache>]`
- Registry path: `show ping`
- Mode: read\-only\, offline
- Wire method: `ze-ping:show-ping`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: destination
- Column order: destination\, sent\, received\, loss\-percent\, min\-rtt\-ms\, avg\-rtt\-ms\, max\-rtt\-ms\, path\-mtu\, next\-hop\-mtu\, next\-hop\-mtu\-reported\, replies\; seq\, status\, rtt\-ms\, next\-hop\-mtu
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Send ICMP echo requests from this router\. The default count is 5\. Give a timeout from 1s to 30s\, for example 1500ms\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `destination` | string | yes | any value of this type | Host or IP address to probe\. | The value is the first bare word of the command\, or follows the destination keyword\. Give a hostname or IP address\. |
| `count` | uint | no | any value of this type | Number of ping packets\. | The value is the number of echo requests Ze sends\, 1 to 100\, paced 10 milliseconds apart\. Absent\, the value is 5\. |
| `size` | uint | no | any value of this type | ICMP echo payload size in bytes\. | Set the number of bytes in each echo payload\. The default is the engine\'s standard payload size\. |
| `timeout` | string | no | any value of this type | Timeout duration\. | The value is the time Ze waits for each reply\, in Go duration syntax\, 1s to 30s\. Absent\, the value is 5s\. |
| `do-not-fragment` | enum | no | `honor-cache`, `bypass-cache` | Set the Don\'t Fragment bit\; honor\-cache obeys the cached path MTU\, bypass\-cache ignores it\. | The keyword takes one of two values\. honor\-cache sets the Don\'t Fragment bit and honors the kernel\'s cached path MTU\: a probe larger than the cached value is refused at send time\, and a router\'s Fragmentation Needed answer updates the cache\. bypass\-cache sets the bit and ignores the cached value\, so the probe is put on the wire at its full size\. Absent\, the kernel fragments a probe larger than the path\, which is the behavior of before the keyword existed\. |

## Mapping intents

### Ping a host a few times

Category: Diagnostics

Ze sends 5 probes unless you give a count\. Without a count\, ping on Junos and VyOS runs until you stop it\, as monitor ping does in Ze\.

## Vendor equivalents

### Junos MX
- `ping <host> count <count>` (verified, junos\-ping)
  - Intent: Ping a host a few times

### IOS XR
- `ping <host>` (verified, iosxr\-host\-services)
  - Intent: Ping a host a few times

### SR OS
- `ping <host>` (verified, nokia\-mdcli)
  - Intent: Ping a host a few times

### VyOS
- `ping <host> count <count>` (verified, vyos\-troubleshooting)
  - Intent: Ping a host a few times
