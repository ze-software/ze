# `show container list`

Show every configured container\, its state and the image it runs\.

## Ze command

- Registry path: `show container list`
- Usage: `show container list`
- Mode: Read\-only
- Wire method: `ze-container:show-list`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: address
- Column order: name\, state\, reason\, image\, digest\, restart\-count\, last\-exit\-status\, since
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
