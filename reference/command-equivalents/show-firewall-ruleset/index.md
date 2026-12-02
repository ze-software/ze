# `show firewall ruleset`

Show the live firewall ruleset with per\-term counters\.

## Ze command

- Registry path: `show firewall ruleset`
- Usage: `show firewall ruleset <name>`
- Mode: Read\-only
- Wire method: `ze-firewall:show-ruleset`
- Backends: `kernel`
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: not declared
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save
- Pipes, when the answer has rows: match\, count\, first\, last\, display\, fill
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Joins applied desired state with kernel counters from the kernel backend\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | string | yes | any value of this type | Firewall table name | The table name as the configuration spells it\, without the ze prefix the backend adds\. A name no applied table carries is an error that lists the tables applied\. |

## Mapping intents

### Firewall ruleset and counters

Category: Firewall

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
