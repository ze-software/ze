# `request support archive`

Collect logs\, config\, state and diagnostics into one archive\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request support archive [module <module>] [exclude <exclude>] [since <since>] [reason <reason>]`
- Registry path: `request support archive`
- Mode: daemon\, offline
- Wire method: `ze-support:request-support-archive`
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

The archive holds logs\, config\, state and diagnostics\, and is what to send when you report an issue\. Secrets are redacted unless asked for\. Modules can be selected or excluded\, and a time window narrows the logs the archive holds\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `module` | string | no | any value of this type | Collect only these modules \(comma\-separated\)\. | Only the named modules are collected\, given as a comma\-separated list of module names\. Not given together with exclude\. |
| `exclude` | string | no | any value of this type | Collect every module except these \(comma\-separated\)\. | Every module except the named ones is collected\, given as a comma\-separated list of module names\. Not given together with module\. |
| `since` | string | no | any value of this type | Start the logs at this time or this long ago\. | The logs the archive holds start at this time\: a duration back from now \(2h\, 30m\) or a date or time \(2026\-05\-25\, 2026\-05\-25T14\:00\:00Z\)\. |
| `reason` | string | no | any value of this type | Why the archive was collected\, recorded in its manifest\. | Free text recorded in the archive\'s manifest\, cut at 256 characters\. |

## Mapping intents

### Collect the data a support team asks for

Category: Operations

Ze writes one archive\, with secrets redacted by default\. The Junos command prints its result on the terminal instead of writing a file\. The SR OS file is a system core dump for Nokia support\.

## Vendor equivalents

### Junos MX
- `request support information` (verified, junos\-request\-support\-information)
  - Intent: Collect the data a support team asks for

### IOS XR
- `show tech-support` (verified, iosxr\-tech\-support)
  - Intent: Collect the data a support team asks for

### SR OS
- `admin tech-support <file-url>` (verified, nokia\-classic\-t1)
  - Intent: Collect the data a support team asks for

### VyOS
- `generate tech-support archive <archive>` (verified, vyos\-src\-generate\_tech\-support\_archive)
  - Intent: Collect the data a support team asks for
