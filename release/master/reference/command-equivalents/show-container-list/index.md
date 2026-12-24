# `show container list`

Show every configured container\, its state and the image it runs\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show container list`
- Registry path: `show container list`
- Mode: Read\-only
- Wire method: `ze-container:show-list`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: address
- Column order: name\, state\, health\, reason\, image\, digest\, restart\-count\, last\-exit\-status\, since
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill\, resolve\, origin
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `extensive`: Include process id\, previous digest\, limits\, storage\, capabilities\, environment names\, attachments\, ports\, and volumes; `limit name <value>`: Show one configured container by name
- Pipe aliases: none

One row for each configured container\: its name\, its state \(running\, waiting\-image\, restarting\, stopped\, disabled or failed\)\, a reason sentence\, the whole reference its image leaf completes to\, restart\-count\, last\-exit\-status\, and\, while it runs\, the digest of the image it runs and when its entrypoint was released\. A container waiting for its image names the reference and why the store does not hold it\: never fetched\, a fetch running\, a fetch that failed\, or an image the store lost\. A failed container names the step that failed\. Use \| limit name \<name\> to select one container and \| extensive for full detail including process\-id\, previous\-digest\, resource limits\, storage\-used\, attachments\, published ports\, volumes and environment variable names\.

## Arguments

No command-specific arguments listed.

## Mapping intents

### List the containers and their state

Category: System

Ze lists every configured container\, stopped ones included\. The IOS XR command is documented for the Cisco 8000 application manager\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR
- `show appmgr application-table` (verified, iosxr\-appmgr)
  - Intent: List the containers and their state

### SR OS

No equivalent listed.

### VyOS
- `show container` (verified, vyos\-container)
  - Intent: List the containers and their state
