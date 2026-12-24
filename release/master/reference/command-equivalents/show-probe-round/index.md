# `show probe-round <destination>`

Run a parallel traceroute probe round to a target\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show probe-round <destination> [probes <probes>] [max-hops <max-hops>] [timeout <timeout>]`
- Registry path: `show probe-round`
- Mode: Read\-only
- Wire method: `ze-traceroute:show-probe-round`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: addr
- Column order: ttl\, addr\, rtt\-ms
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Sends the probes of every time\-to\-live at the same time\, so it answers sooner than the sequential traceroute\. Returns per\-hop RTT and IP as soon as every hop up to the target has answered all its probes\, or when the timeout ends\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `destination` | string | yes | any value of this type | Host or IP address to probe\. | The value is the first bare word of the command\, or follows the destination keyword\. Give a hostname or IP address\. |
| `probes` | uint | no | any value of this type | Number of probes per hop\. | The value is the number of probes Ze sends at each time\-to\-live\. A hop reports the round\-trip time of the last probe it answered\. A lost probe makes the round last the whole timeout\. Absent\, the round sends 1\. |
| `max-hops` | uint | no | any value of this type | Maximum number of hops\. | The value is the largest time\-to\-live Ze probes\. Absent\, the round probes 16 hops\. |
| `timeout` | string | no | any value of this type | Longest wait for the answers\, 1s to 30s\. | The value is the longest time the round waits for its answers\, in Go duration syntax\, 1s to 30s\. A hop that has not answered by then reads \*\. Absent\, the value is 1s\. |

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
