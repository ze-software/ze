# `show resolve rir`

Show which Regional Internet Registry holds an AS number\.

## Ze command

- Registry path: `show resolve rir`
- Usage: `show resolve rir <asn>`
- Mode: Read\-only
- Wire method: `ze-resolve:show-rir`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: none
- Column order: none
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Reads the RIR delegation table that ships with the binary\, or the newer copy an earlier \'update resolve rir\' stored\. Reaches no network\. Reports the registry\, its whois server\, and the delegated range that holds the AS number\. An AS number in no delegated range and a table that cannot be read are two different answers\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `asn` | union | yes | any value of this type | AS number to look up\. | The AS number in plain decimal or in asdot notation\, which Ze parses to one 32\-bit value before it searches the delegation table\. |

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
