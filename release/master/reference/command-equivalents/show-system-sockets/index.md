# `show system sockets`

Show open TCP and UDP sockets on this box\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system sockets [protocol <tcp|udp>] [state <state>] [port <port>]`
- Registry path: `show system sockets`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-sockets`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: local\-addr\, remote\-addr
- Column order: protocol\, state\, local\-addr\, local\-port\, remote\-addr\, remote\-port\, tx\-queue\, rx\-queue
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Every filter is optional and they combine\. States use kernel names \(ESTABLISHED\, LISTEN\, TIME\_WAIT\)\. Linux only\. Good for confirming listeners or spotting stuck connections\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `protocol` | enum | no | `tcp`, `udp` | Filter by protocol\. | The word is optional\. Absent\, the list carries both protocols\. Either protocol lists its IPv4 and its IPv6 sockets\. Ze reads \/proc\/net\/tcp and \/proc\/net\/tcp6 for tcp\, and the udp pair for udp\. |
| `state` | string | no | any value of this type | Filter by socket state\. | The value is a kernel state name such as established\, listen or time\_wait\, in any letter case\. Only sockets in that state are listed\. A UDP socket has no state to match\. |
| `port` | uint | no | any value of this type | Filter by port number\. | The value is a port number from 1 to 65535\. A socket is listed when its local port or its remote port equals it\. A value outside that range is ignored and the list is not filtered\. |

## Mapping intents

### List the open TCP and UDP sockets

Category: System

IOS XR has one command for each protocol\.

## Vendor equivalents

### Junos MX
- `show system connections` (verified, junos\-show\-system\-connections)
  - Intent: List the open TCP and UDP sockets

### IOS XR
- `show tcp brief` (verified, iosxr\-transport)
  - Intent: List the open TCP and UDP sockets
- `show udp brief` (verified, iosxr\-transport)
  - Intent: List the open TCP and UDP sockets

### SR OS
- `show system connections` (verified, nokia\-cmst\-26\-7\-c)
  - Intent: List the open TCP and UDP sockets

### VyOS
- `show system connections` (verified, vyos\-src\-show\-system)
  - Intent: List the open TCP and UDP sockets
