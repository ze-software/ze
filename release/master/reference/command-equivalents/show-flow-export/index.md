# `show flow export`

Show flow export \(NetFlow\/IPFIX\) collector status\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show flow export`
- Registry path: `show flow export`
- Mode: Read\-only
- Wire method: `ze-flowexport:show-flow-export`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: address
- Column order: name\, protocol\, address\, port\, datagrams\-sent\, bytes\-sent\, errors\, sequence\, last\-export\-time
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Narrow flow\-export collectors by collector name
- Pipe aliases: none

Lists configured collectors wrapped in a collectors array\. Narrow to one collector with \'\| limit name \<name\>\'\. Returns not\-configured when no exporter is active\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### Check that flow records are being exported

Category: Operations

Ze counts the datagrams\, bytes and errors of each collector\. The Junos command counts the exported flows and packets of the whole accounting service\, not of each collector\.

## Vendor equivalents

### Junos MX
- `show services accounting flow` (verified, junos\-show\-services\-accounting\-flow)
  - Intent: Check that flow records are being exported

### IOS XR
- `show flow exporter <exporter> location <node>` (verified, iosxr\-flow)
  - Intent: Check that flow records are being exported

### SR OS
- `show cflowd collector` (verified, nokia\-cmst\-26\-7\-c)
  - Intent: Check that flow records are being exported

### VyOS

No equivalent listed.
