# `show traceroute <destination>`

Trace the network path from this router to a target\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show traceroute <destination> [max-hops <max-hops>] [timeout <timeout>] [probes <probes>] [do-not-fragment <honor-cache|bypass-cache>]`
- Registry path: `show traceroute`
- Mode: read\-only\, offline
- Wire method: `ze-traceroute:show-traceroute`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: addr
- Column order: ttl\, addr\, rtt\-ms\, status\, next\-hop\-mtu\, next\-hop\-mtu\-reported
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Shows each hop with its IP and round\-trip time\. Dest can be an IP or hostname\. Defaults\: 30 max hops\, 3 probes per hop\. Increase probes for more reliable RTT measurements\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `destination` | string | yes | any value of this type | Host or IP address to probe\. | The value is the first bare word of the command\, or follows the destination keyword\. Give a hostname or IP address\. |
| `max-hops` | uint | no | any value of this type | Maximum number of hops\. | The value is the largest time\-to\-live Ze probes\, 1 to 64\. The trace stops early when the target answers\. Absent\, the value is 30\. |
| `timeout` | string | no | any value of this type | Timeout duration\. | The value is the time Ze waits for one probe\, in Go duration syntax\, 1s to 30s\. Absent\, the value is 3s\. |
| `probes` | uint | no | any value of this type | Number of probes per hop\. | The value is the number of probes Ze sends at each time\-to\-live\, 1 to 10\. A hop reports the round\-trip time of the last probe it answered\. Absent\, the value is 3\. |
| `do-not-fragment` | enum | no | `honor-cache`, `bypass-cache` | Set the Don\'t Fragment bit\; honor\-cache obeys the cached path MTU\, bypass\-cache ignores it\. | The keyword takes one of two values\. honor\-cache sets the Don\'t Fragment bit and honors the kernel\'s cached path MTU\: a probe larger than the cached value is refused at send time\, and a router\'s Fragmentation Needed answer updates the cache\. bypass\-cache sets the bit and ignores the cached value\, so the probe is put on the wire at its full size\. Absent\, the kernel fragments a probe larger than the path\, which is the behavior of before the keyword existed\. |

## Mapping intents

### Trace the path to a host

Category: Diagnostics

## Vendor equivalents

### Junos MX
- `traceroute <host>` (verified, junos\-traceroute)
  - Intent: Trace the path to a host

### IOS XR
- `traceroute <host>` (verified, iosxr\-host\-services)
  - Intent: Trace the path to a host

### SR OS
- `traceroute <host>` (verified, nokia\-mdcli)
  - Intent: Trace the path to a host

### VyOS
- `traceroute <host>` (verified, vyos\-troubleshooting)
  - Intent: Trace the path to a host
