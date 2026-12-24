# `request container restart name <name>`

Stop the named container\, then start it again\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request container restart name <name>`
- Registry path: `request container restart name`
- Mode: Daemon
- Wire method: `ze-container:request-restart`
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

A running container is stopped\, with its stop signal and then a kill after its stop timeout\, and started again as a new process\. A container in the stopped or failed state is started\. A disabled container and one that waits for its image are refused\, with the statement or command that lets it run\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Name of the container\. | The name of a configured container\, as its instance entry spells it\. It is typed after the name keyword\, which the leaf repeats\. |

## Mapping intents

### Restart a container

Category: System

IOS XR stops and starts the application with two commands\, documented for the Cisco 8000 application manager\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `appmgr application start name <name>` (verified, iosxr\-appmgr)
  - Intent: Restart a container
- `appmgr application stop name <name>` (verified, iosxr\-appmgr)
  - Intent: Restart a container

### SR OS

No equivalent listed.

### VyOS
- `restart container <name>` (verified, vyos\-container)
  - Intent: Restart a container
