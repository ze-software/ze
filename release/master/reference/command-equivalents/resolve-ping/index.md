# `resolve ping <destination>`

Ping from the router with optional source binding\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `resolve ping <destination> [source <source>] [count <count>] [size <size>] [do-not-fragment <honor-cache|bypass-cache>]`
- Registry path: `resolve ping`
- Mode: Read\-only
- Wire method: `ze-ping:resolve-ping`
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

Send ICMP echo requests from an optional local address\. A link\-local IPv6 address can include its zone\, for example fe80\:\:1\%eth0\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `destination` | string | yes | any value of this type | Host or IP address to probe\. | The value is the first bare word of the command\, or follows the destination keyword\. Give a hostname or IP address\. |
| `source` | string | no | any value of this type | Source IP address to bind\. | Bind the probe socket to this local IP address\, with an optional IPv6 zone\. Without it the kernel chooses the source\. |
| `count` | uint | no | any value of this type | Number of echo requests\. | Ze sends this many echo requests and waits 5 seconds for each reply\. Absent\, the value is 4\. |
| `size` | uint | no | any value of this type | ICMP echo payload size in bytes\. | Set the number of bytes in each echo payload\. The default is the engine\'s standard payload size\. |
| `do-not-fragment` | enum | no | `honor-cache`, `bypass-cache` | Set the Don\'t Fragment bit\; honor\-cache obeys the cached path MTU\, bypass\-cache ignores it\. | The keyword takes one of two values\. honor\-cache sets the Don\'t Fragment bit and honors the kernel\'s cached path MTU\: a probe larger than the cached value is refused at send time\, and a router\'s Fragmentation Needed answer updates the cache\. bypass\-cache sets the bit and ignores the cached value\, so the probe is put on the wire at its full size\. Absent\, the kernel fragments a probe larger than the path\, which is the behavior of before the keyword existed\. |

## Mapping intents

### Ping a host from a chosen source address

Category: Diagnostics

`resolve ping <destination> source <source>`

The SR OS spelling is the classic CLI\.

## Vendor equivalents

### Junos MX
- `ping <host> source <address> count <count>` (verified, junos\-ping)
  - Intent: Ping a host from a chosen source address

### IOS XR
- `ping <host> source <address>` (verified, iosxr\-host\-services)
  - Intent: Ping a host from a chosen source address

### SR OS
- `ping <host> source <address>` (verified, nokia\-classic\-p2)
  - Intent: Ping a host from a chosen source address

### VyOS

No equivalent listed.
