# `show capture interface <iface>`

Capture live packets on an interface \(like tcpdump\)\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show capture interface <iface> [duration <duration>] [snap-len <snap-len>] [format <pcap|text>] [filter <filter>]`
- Registry path: `show capture interface`
- Mode: Read\-only
- Wire method: `ze-diag:show-capture-interface`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, first
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `first <value>`: Limit the captured messages to the first N
- Pipe aliases: none

Uses AF\_PACKET for zero\-copy capture\. A pcap filter such as tcp port 179\, typed last\, selects the packets\. Limit them with \'\| first \<1\.\.10000\>\' or duration\. Output as pcap \(for Wireshark\) or text\. Snap\-len controls how many bytes per packet are captured\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `iface` | string | yes | any value of this type | Interface name\. | The interface name as the configuration spells it\, which show interface lists\. Ze resolves it to the kernel device before it opens the socket\. One capture at a time runs per interface\, and a second call on the same name is refused\. |
| `duration` | string | no | any value of this type | Capture duration\. | The time the socket stays open\, from 1s to 60s\. The default is 10s\. The capture ends earlier when the packet count is reached\. |
| `snap-len` | uint | no | any value of this type | Snap length in bytes\. | The number of bytes kept from the start of each packet\. The default is 65535\, which keeps whole packets\. The value is written into the pcap file header\. |
| `format` | enum | no | `pcap`, `text` | Output format\. | The default is pcap\. Both forms carry a packets count with the data\. |
| `filter` | string | no | any value of this type | Pcap filter expression\, last on the line\. | A pcap filter expression\, such as tcp port 179\. It takes every word left on the line\, so duration\, snap\-len and format go before it\. Ze compiles it to a BPF program on the socket\. Absent\, every packet is captured\. |

## Mapping intents

### Capture packets on an interface

Category: Diagnostics

Ze stops after 10 seconds or 100 packets unless you ask for more\, up to 60 seconds\, and answers in pcap\; add format text to read the packets\. The vendor commands print packets until you stop them\. Junos shows only packets sent or received by the Routing Engine\.

## Vendor equivalents

### Junos MX
- `monitor traffic interface <interface>` (verified, junos\-monitor\-traffic)
  - Intent: Capture packets on an interface

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS
- `monitor traffic interface <interface>` (verified, vyos\-troubleshooting)
  - Intent: Capture packets on an interface
