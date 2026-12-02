# `show fleet device inventory name`

Show one managed device\'s reported inventory\.

## Ze command

- Registry path: `show fleet device inventory name`
- Usage: `show fleet device inventory name <name>`
- Mode: Read\-only
- Wire method: `ze-managed:fleet-device-inventory`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: name\, connected\, reported\, status\, received\-at\, collected\-at\, software\-version\, model\, serial\, cpu\, nic\, memory\, storage\, dmi
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Show the named managed device\'s latest reported hardware and software inventory\, or report that none has been received\.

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
