# `show capture raw <start|stop|dump>`

Control raw byte capture for protocol debugging\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show capture raw <start|stop|dump> [protocol <l2tp|bgp|bfd>] [format <pcap|json>]`
- Registry path: `show capture raw`
- Mode: Read\-only
- Wire method: `ze-diag:show-capture-raw`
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

Actions\: start \(begin capturing\)\, stop \(halt\)\, dump \(retrieve\)\. Protocols\: l2tp\, bgp\, bfd\. Output formats\: pcap \(for Wireshark\)\, json\. Limit dump entries with \'\| first \<N\>\'\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `action` | enum | yes | `start`, `stop`, `dump` | Capture action\. | The verb the command performs\: start\, stop or dump a capture of protocol messages\. |
| `protocol` | enum | no | `l2tp`, `bgp`, `bfd` | Protocol to capture\. | Narrows the action to one protocol\. Absent\, the action applies to every protocol with a raw capture\, and the answer carries one key for each\. |
| `format` | enum | no | `pcap`, `json` | Output format\. | Read by dump alone\. The default is json\. With pcap the answer carries a \<protocol\>\-pcap key holding the base64 file and a \<protocol\>\-packets count\. |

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
