# `request container shell name <name>`

Run a shell or command inside the named running container\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request container shell name <name> [command <command>] [input <input>] [timeout <timeout>]`
- Registry path: `request container shell name`
- Mode: Daemon
- Wire method: `ze-container:request-shell`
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

Opens a live session on terminal surfaces \(SSH\, ze cli\, gRPC stream\) or runs one bounded command on one\-shot surfaces \(REST\, MCP\, web\, gRPC Execute\)\. Defaults to \/bin\/sh when command is omitted\. Refuses stopped\, disabled\, waiting\-image\, missing\-program\, missing\-pts \(when a terminal is requested\)\, and trace\-capable containers\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Name of the container\. | The name of a running container\, typed after the name keyword\. |
| `command` | string | no | any value of this type | Program and arguments to execute directly\. | Program and arguments to run directly inside the container\, split by Ze\'s quoted\-word grammar without invoking a shell wrapper\. |
| `input` | string | no | any value of this type | Input sent to the program on bounded runs\. | Input text delivered to the program\'s standard input before closing input on bounded one\-shot surfaces\. |
| `timeout` | uint | no | any value of this type | Timeout in seconds for bounded runs \(default 30\)\. | Time bound for bounded one\-shot runs\, in seconds \(1 to 600\)\. |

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
