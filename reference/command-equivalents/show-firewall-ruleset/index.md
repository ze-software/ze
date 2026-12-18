# `show firewall ruleset`

Show live firewall rulesets with per\-term counters\.

## Ze command

- Registry path: `show firewall ruleset`
- Usage: `show firewall ruleset`
- Mode: Read\-only
- Wire method: `ze-firewall:show-ruleset`
- Backends: `kernel`
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: table\, family\, chains\, sets
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit name <value>`: Narrow firewall rulesets by table name
- Pipe aliases: none

Joins applied desired state with kernel counters from the kernel backend\. Without a pipe filter\, returns every applied table\. Narrow to one table with \'show firewall ruleset \| limit name \<name\>\' \(the bare table name without the ze\_ backend prefix\)\.

## Arguments

No command-specific arguments listed.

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
