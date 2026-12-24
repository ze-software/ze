# `show rib rpf family <family> address <address>`

Reverse\-path forwarding lookup in the Loc\-RIB\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show rib rpf family <family> address <address>`
- Registry path: `show rib rpf`
- Mode: Read\-only
- Wire method: `ze-sysrib:show-rib-rpf`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: doc
- Address fields: source\, matched\-prefix\, next\-hop
- Column order: source\, family\, found\, matched\-prefix\, next\-hop\, distance\, metric
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Finds the selected Loc\-RIB route a reverse\-path forwarding check of the address uses\: the most specific prefix of the family with a selectable path covering the address\, with its next hop\, distance and metric\, or found false when no route covers it\. The family is an IPv4 or IPv6 unicast or multicast family\. The system RIB answers from its own view of the Loc\-RIB\, internal or forked\. The command takes none of the \| limit keys or views of show rib\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `family` | string | yes | any value of this type | Address family\, such as ipv4\/unicast | Address family to look up\, such as ipv4\/unicast or ipv6\/unicast\. |
| `address` | union | yes | any value of this type | Source IP address | Source IP address to check against the Loc\-RIB\. |

## Examples

| Command | Summary |
| --- | --- |
| `show rib rpf family ipv4/unicast address 192.0.2.1` | Find the selected Loc\-RIB route a reverse\-path forwarding check of the address uses |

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
