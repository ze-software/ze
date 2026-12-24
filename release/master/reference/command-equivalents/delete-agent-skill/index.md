# `delete agent <claude|codex|opencode|pi|all> skill`

Remove the ze skill from the operator\'s agent harnesses\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `delete agent <claude|codex|opencode|pi|all> skill`
- Registry path: `delete agent skill`
- Mode: daemon\, offline
- Wire method: `ze-skills:delete-agent-skill`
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

At a shell\, removes the ze stub skill Ze installed\, for the harness named or\, with no agent or agent all\, for every harness found\, takes its session\-start hook out of the harness\'s settings file\, and leaves every file and hook Ze did not write\. Through the daemon\, writes nothing and answers the file a remote agent removes\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `agent` | enum | no | `claude`, `codex`, `opencode`, `pi`, `all` | Agent harness\, or all\. | The one harness to remove Ze\'s setup from\. Without it\, or with all\, delete acts on every harness whose configuration directory exists\. |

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
