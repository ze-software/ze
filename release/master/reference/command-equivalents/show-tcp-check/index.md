# `show tcp-check <host> <port>`

Test TCP connectivity to a remote host and port\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show tcp-check <host> <port> [source <source>] [timeout <timeout>]`
- Registry path: `show tcp-check`
- Mode: Read\-only
- Wire method: `ze-diag:show-tcp-check`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Tries to open a TCP connection and reports success or failure with the connection time\. Use \'source \<IP\>\' to bind a specific local address\. Quick way to verify a peer\'s BGP port is reachable\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `host` | string | yes | any value of this type | Target host\. | An IP address or a DNS name of at most 253 characters\, which the dialer resolves\. The answer echoes it in the host key\. |
| `port` | uint | yes | any value of this type | Target port\. | The TCP port to connect to\, from 1 to 65535\. Ze joins it to the host and dials that one endpoint\. |
| `source` | string | no | any value of this type | Source IP address\. | A local IP address the connection binds to before it dials\. An address the host does not hold makes the dial fail\. Absent\, the kernel picks the source\. |
| `timeout` | string | no | any value of this type | Connection timeout\. | How long the dial waits before it reports timeout\, from 1s to 30s\. The default is 5s\. |

## Mapping intents

### Check that a remote TCP port answers

Category: Diagnostics

Ze reports success or failure with the connection time\. The vendor commands open a telnet session to the port\, which you then close\. Cisco marks telnet as deprecated from IOS XR 25\.4\.1\.

## Vendor equivalents

### Junos MX
- `telnet <host> port <port>` (verified, junos\-telnet)
  - Intent: Check that a remote TCP port answers

### IOS XR
- `telnet <host> <port>` (verified, iosxr\-host\-services)
  - Intent: Check that a remote TCP port answers

### SR OS
- `telnet <host> <port>` (verified, nokia\-classic\-t1)
  - Intent: Check that a remote TCP port answers

### VyOS
- `telnet to <host> port <port>` (verified, vyos\-src\-telnet)
  - Intent: Check that a remote TCP port answers
  - Note: VyOS 1\.4 and 1\.5\. The rolling release uses execute telnet to \<host\> port \<port\>\.
