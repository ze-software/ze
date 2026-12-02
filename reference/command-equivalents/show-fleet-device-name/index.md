# `show fleet device name`

Show one managed device by name\.

## Ze command

- Registry path: `show fleet device name`
- Usage: `show fleet device name <name>`
- Mode: Read\-only
- Wire method: `ze-managed:fleet-device`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: name\, connected\, config\-state\, labels\, hub\-version\, device\-version\, last\-fetch\, last\-fetch\-result\, connected\-since\, last\-seen\, source\-address\, ever\-connected\, diverged\, removed\, first\-connected\, last\-ack\, ack\-version\, ack\-result\, ack\-error\, last\-fetch\-error\, persisted\, unreadable\, removed\-at
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Show the named device\'s connection and configuration history\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Managed device name | The device name declared or recorded on this hub\. |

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
