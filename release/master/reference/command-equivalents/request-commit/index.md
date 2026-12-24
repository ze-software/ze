# `request commit <list|start|end|eor|rollback|show|withdraw|announce>`

Hold route changes in a named commit and send them when it ends\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request commit <list|start|end|eor|rollback|show|withdraw|announce> [name <name>] [route <route>] [peer <peer>] [text <text>]`
- Registry path: `request commit`
- Mode: Daemon
- Wire method: `ze-bgp:commit`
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

Actions\: start \(begin a commit\)\, end \(finalize\)\, eor \(signal end of RIB\)\, rollback \(undo\)\, show \(inspect\)\, withdraw \(queue a route withdrawal\)\, announce \(hold a route announcement\)\, list \(show all commits\)\. Nothing is sent before end or eor\. Grammar\: request commit \<action\> \[\<name\>\] \[route \<prefix\>\]\, and request commit announce \<name\> peer \<selector\> text \<update text\>\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `action` | enum | yes | `list`, `start`, `end`, `eor`, `rollback`, `show`, `withdraw`, `announce` | Commit action\. | What to do with the commit\. Every action except list needs a name\. |
| `name` | string | no | any value of this type | Commit name\. | The name of the commit the action operates on\. start is what first creates it\. list takes none\. |
| `route` | string | no | any value of this type | Prefix to withdraw\. | The IPv4 or IPv6 prefix whose withdrawal withdraw queues\. Only withdraw takes it\, and withdraw needs it\. |
| `peer` | string | no | any value of this type | \* for every peer\, or an address\, a peer name or an AS pattern | The peers announce holds the routes for\: an IP address\, a peer name\, an AS pattern such as as65001\, a glob\, or \* for every peer\. Only announce takes it\, and announce needs it\. |
| `text` | string | no | any value of this type | The routes to announce\, as send bgp update text reads them | The update text announce holds\, in the grammar send bgp \<selector\> update text reads\: attributes\, then sections that add routes\. It is checked when it is typed\. Only announce takes it\, and announce needs it\. |

## Mapping intents

### Hold BGP announcements and withdrawals and send them together

Category: BGP

Open a batch with request commit start \<name\>\. Add a route with request commit announce \<name\> peer \<selector\> text \<update text\>\, or a withdrawal with request commit withdraw \<name\> route \<prefix\>\. Send them with request commit end \<name\>\. This does not commit configuration\: in the configuration editor\, commit now does that\.

## Vendor equivalents

### Junos MX

No equivalent listed.

### IOS XR

No equivalent listed.

### SR OS

No equivalent listed.

### VyOS

No equivalent listed.
