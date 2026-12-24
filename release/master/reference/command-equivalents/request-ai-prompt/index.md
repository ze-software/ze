# `request ai prompt <text>`

Run a prompt against the SSH\-forwarded AI assistant\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request ai prompt <text>`
- Registry path: `request ai prompt`
- Mode: Daemon
- Wire method: `ze-ai:request`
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

Runs one prompt against the LLM forwarded over the current interactive ze cli SSH session\. Any configuration edits are staged in the session candidate tree and are never committed automatically\. On builds without ze\_ai\, or on non\-interactive surfaces without AI forwarding\, Ze refuses the command with the exact fix\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `text` | string | yes | any value of this type | Prompt text to send to the forwarded AI assistant\. | Free\-text prompt sent to the forwarded AI assistant\: every word after \'request ai prompt\'\, joined by one space\. No word in it is interpreted as a command keyword\. |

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
