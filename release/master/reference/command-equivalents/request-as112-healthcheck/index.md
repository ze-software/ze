# `request as112 healthcheck`

Send one authoritative query and check the AS112 answer\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request as112 healthcheck [target <target>]`
- Registry path: `request as112 healthcheck`
- Mode: Daemon
- Wire method: `ze-as112:health`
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

The query goes to an anycast service address\, or to the given target\. The exit code is 0 only when the expected AS112 answer comes back\. Finding M4\: the tool a healthcheck probe calls\, since dig is not on the gokrazy appliance and \'ze resolve dns\' cannot target a specific server\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `target` | string | no | any value of this type | Anycast service address to query\. | An IP address\, queried on port 53\. When it is absent the query goes to the on\-box loopback of the configured address family\: 127\.0\.0\.1\, or \:\:1 when address\-family is ipv6\-only\. |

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
