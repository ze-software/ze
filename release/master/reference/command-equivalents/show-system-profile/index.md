# `show system profile`

Capture a runtime profile for performance analysis\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show system profile [type <cpu|heap|goroutine|allocs|mutex|block>] [duration <duration>]`
- Registry path: `show system profile`
- Mode: Read\-only
- Wire method: `ze-cmd:show-system-profile`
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
- Command pipes: `limit plugin <value>`: Inspect a running plugin process by endpoint name instead of the daemon; `summary`: Summarize top functions from the captured pprof profile
- Pipe aliases: none

Types\: cpu \(requires duration\, e\.g\. 30s\)\, heap\, goroutine\, allocs\, mutex\, and block \(instant snapshots\)\. Bare output is pprof format you can open with \'go tool pprof\'\; pipe through \'\| summary\' for top functions in JSON\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `type` | enum | no | `cpu`, `heap`, `goroutine`, `allocs`, `mutex`, `block` | Profile type\. | The word is optional and the default is heap\. Only cpu runs for a time and reads duration\. The five others return at once\. Bare output carries pprof bytes as base64 in data with format pprof\-base64\; pipe through \'\| summary\' for top functions in JSON\. |
| `duration` | string | no | any value of this type | Profile duration\. | The value is a Go duration with a unit\, from 1s to 60s\, and the default is 10s\. Only a cpu profile reads it\. A second cpu profile is refused while one runs\. |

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
