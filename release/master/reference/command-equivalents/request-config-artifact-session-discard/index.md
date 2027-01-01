# `request config artifact <artifact> session discard name <name>`

Discard this account\'s artifact edits\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request config artifact <artifact> session discard name <name>`
- Registry path: `request config artifact session discard`
- Mode: Daemon
- Wire method: `ze-config:artifact-session-discard`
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

Discard only this account\'s resumed session intent\, preserving every other account and origin\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `artifact` | string | yes | any value of this type | Artifact\. | Artifact for this private operation\; ownership comes only from authentication\. |
| `name` | string | yes | any value of this type | Name\. | Name for this private operation\; ownership comes only from authentication\. |

## Failures

| Error | Why | Fix |
| --- | --- | --- |
| discarding all your changes takes away the entry \<entry\>\, in which \<user\> changed settings\, so nothing was discarded | The change is not saved\, or the change file of that user cannot be read\. This command cannot ask you\. The refusal lists the changes that would be lost\, and one command for each file that holds them\. Run its commands in their order\, and then the same discard again\. Nobody is told what they remove\. | `ze request config artifact key delete artifact <artifact> key file/active/<name>.change.<user>` |
| discarding all your changes takes away the entry \<entry\>\, in which \<user\> changed settings\, so nothing was discarded | The change is in the saved draft\, which holds the saved settings of every user\. This command cannot ask you\. The refusal lists the changes that would be lost\, and one command for each file that holds them\. Run its commands in their order\, and then the same discard again\. Nobody is told what they remove\. | `ze request config artifact key delete artifact <artifact> key file/active/<name>.draft` |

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
