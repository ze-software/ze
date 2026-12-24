# `request unsubscribe event <event>`

Stop receiving events you previously subscribed to\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `request unsubscribe event <event> [peer <peer>] [plugin <plugin>] [namespace <namespace>] [direction <received|sent|both>]`
- Registry path: `request unsubscribe`
- Mode: Daemon
- Wire method: `ze-cmd:bgp-unsubscribe`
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

Removes the subscription for the specified event type from your current plugin session\. Name it with the same words it was subscribed with\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `peer` | string | no | any value of this type | Peer selector\. | Restricts the subscription to the peers the selector names\: \* for every peer\, an address or a peer name\, or \! before either to exclude it\. With a peer the namespace may be left out and is bgp\. It cannot be combined with plugin\. |
| `plugin` | string | no | any value of this type | Plugin name\. | Restricts the subscription to the events the named plugin emits\. It cannot be combined with peer\. |
| `namespace` | string | no | any value of this type | Event namespace\. | The event namespace\, as show event list names it\, such as bgp or bgp\-rib\. It is required unless peer is given\, which implies bgp\. |
| `event` | string | yes | any value of this type | Event type\. | The event type within the namespace\, as show event list names it\. A type the namespace does not register is refused with the valid types\. |
| `direction` | enum | no | `received`, `sent`, `both` | Message direction\. | Which messages of the event type are delivered\. Absent\, both directions are\. |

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
