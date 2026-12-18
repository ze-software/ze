# `show bmp`

BMP sessions\, monitored peers\, collectors\, and routes\.

## Ze command

- Registry path: `show bmp`
- Usage: `show bmp`
- Mode: Read\-only
- Wire method: `ze-bgp:show-bmp`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: remote\, router\, address
- Column order: remote\, router\, name\, rib\-peer\, address\, sys\-name\, peer\-as\, port\, peer\-bgp\-id\, up\, connected\, sys\-descr\, ipv6\, since\, initiation\-strings
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `get <value>`: Select one branch\: sessions\, peers\, collectors or rib; `status`: Show BMP totals and whether every collector is connected; `summary`: Show compact BMP totals without rows
- Pipe aliases: `collectors`: Show BMP collector connections (`get collectors`); `peers`: Show the peers BMP sessions report (`get peers`); `rib`: Show the routes BMP sessions report (`get rib`); `sessions`: Show BMP receiver sessions (`get sessions`)

BMP is an outbound feed to a collector\, so a session here is Ze reporting to a station and never a routing peer\. Without a pipe\, lists the receiver sessions\, the peers they report and the collectors this router feeds\, beside their totals\. Select one branch with \'\| sessions\'\, \'\| peers\'\, \'\| collectors\' or \'\| rib\' \(the BMP\-monitored routes\, also queried with \'show rib bmp\'\)\, or a view with \'\| status\' \(whether every collector is connected\) or \'\| summary\'\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show bmp` | Show BMP sessions\, monitored peers and collectors |
| `show bmp \| status` | Show whether every BMP collector is connected |
| `show bmp \| peers` | Show the peers BMP sessions report |
| `show bmp \| rib` | Show the routes BMP sessions report \(same answer as show rib bmp\) |

## Mapping intents

### BMP collector\, peer\, and session visibility

Category: BGP

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
