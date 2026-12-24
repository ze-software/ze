# `resolve traceroute <destination>`

Traceroute from the router with optional source binding\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `resolve traceroute <destination> [source <source>] [max-hops <max-hops>] [timeout <timeout>] [probes <probes>] [do-not-fragment <honor-cache|bypass-cache>]`
- Registry path: `resolve traceroute`
- Mode: Read\-only
- Wire method: `ze-traceroute:resolve-traceroute`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save
- Pipes, when the answer has rows: status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

The options are source\, max\-hops\, timeout and probes\, each one a keyword and a value\, and do\-not\-fragment\, a keyword with one of two values\. max\-hops is 1 to 64 and defaults to 30\, probes is 1 to 10 and defaults to 3\, and timeout is 1s to 30s and defaults to 3s\. The source also selects the address family\: a target name is resolved in the family of the source\, and a target with no address in that family is refused\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `destination` | string | yes | any value of this type | Host or IP address to probe\. | The value is the first bare word of the command\, or follows the destination keyword\. Give a hostname or IP address\. |
| `source` | string | no | any value of this type | Source IP address to bind\. | Bind the probe socket to this local IP address\, with an optional IPv6 zone\. Without it the kernel chooses the source\. |
| `max-hops` | uint | no | any value of this type | Maximum number of hops\. | The value is the largest time\-to\-live Ze probes\, 1 to 64\. The trace stops early when the target answers\. Absent\, the value is 30\. |
| `timeout` | string | no | any value of this type | Timeout duration\. | The value is the time Ze waits for one probe\, in Go duration syntax\, 1s to 30s\. Absent\, the value is 3s\. |
| `probes` | uint | no | any value of this type | Number of probes per hop\. | The value is the number of probes Ze sends at each time\-to\-live\, 1 to 10\. A hop reports the round\-trip time of the last probe it answered\. Absent\, the value is 3\. |
| `do-not-fragment` | enum | no | `honor-cache`, `bypass-cache` | Set the Don\'t Fragment bit\; honor\-cache obeys the cached path MTU\, bypass\-cache ignores it\. | The keyword takes one of two values\. honor\-cache sets the Don\'t Fragment bit and honors the kernel\'s cached path MTU\: a probe larger than the cached value is refused at send time\, and a router\'s Fragmentation Needed answer updates the cache\. bypass\-cache sets the bit and ignores the cached value\, so the probe is put on the wire at its full size\. Absent\, the kernel fragments a probe larger than the path\, which is the behavior of before the keyword existed\. |

## Mapping intents

### Trace the path to a host from a chosen source address

Category: Diagnostics

`resolve traceroute <destination> source <source>`

The SR OS spelling is the classic CLI\.

## Vendor equivalents

### Junos MX
- `traceroute <host> source <address>` (verified, junos\-traceroute)
  - Intent: Trace the path to a host from a chosen source address

### IOS XR
- `traceroute <host> source <address>` (verified, iosxr\-host\-services)
  - Intent: Trace the path to a host from a chosen source address

### SR OS
- `traceroute <host> source <address>` (verified, nokia\-classic\-t2)
  - Intent: Trace the path to a host from a chosen source address

### VyOS

No equivalent listed.
