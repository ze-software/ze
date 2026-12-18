# `show doctor`

Check if this box is ready to run Ze\.

## Ze command

- Registry path: `show doctor`
- Usage: `show doctor [config <config>] [kernel-capabilities] [subsystem <name> ...]`
- Mode: Read\-only
- Wire method: `ze-doctor:show-doctor`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: `subsystem`
- Answer shape: doc
- Address fields: none
- Column order: ready\, schema\-version\, diagnostics\; severity\, code\, message\, fix
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Verifies runtime dependencies\: required files\, sockets\, ports\, and kernel modules\, and the checks the daemon\'s plugins declare\. Each check reports pass or fail with a reason\. ze doctor runs the same checks with no daemon\, before first start or after changing the platform setup\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `config` | string | no | any value of this type | Config file to check instead of the active config\. | Check this config file instead of the active config in the store\. On the daemon the file must lie in a config directory of the daemon\'s host\. |
| `kernel-capabilities` | flag | no | any value of this type | Probe every kernel feature Ze enrolls\. | Probe every kernel feature Ze enrolls\, whatever the configuration uses\. The answer is ready only when every feature is present\. |

## Mapping intents

### Subsystem health and doctor diagnostics

Category: System

Ze\'s doctor and health registry aggregate subsystem checks and repair commands directly in the CLI\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
