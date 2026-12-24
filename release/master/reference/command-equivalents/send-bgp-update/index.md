# `send bgp <selector> update <text|hex|b64|cursor>`

Send a pre\-built BGP UPDATE to a peer\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `send bgp <selector> update <text|hex|b64|cursor> [message <message>]`
- Registry path: `send bgp update`
- Mode: Daemon
- Wire method: `ze-bgp:peer-update`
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

The encoding word says how the rest of the line is read\. text is the route syntax docs\/architecture\/api\/update\-syntax\.md states\, hex and b64 are wire octets\, and cursor replays a stored position\. \'show bgp encode\' builds a hex payload\. The words after the encoding word are the message\, in that encoding\'s own grammar\, which update\-syntax\.md states\: it is recursive\, so this model declares it as one leaf that takes the rest of the line\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `selector` | string | yes | any value of this type | \* for every peer\, or an address\, a peer name or an AS pattern | The value is an IP address\, a peer name\, an AS pattern such as as65001\, a glob\, a comma\-separated list of those\, or \* for every peer\. The message goes to each session the selector matches\. |
| `encoding` | enum | yes | `text`, `hex`, `b64`, `cursor` | How the tokens after this word are read\. | The word is required and any other word there is refused before the handler runs\. hex and b64 keep the structure of text with the octets in place of the words\. cursor keeps the attributes of the last command per process and peer\, so a later command names only what changed\, and \'cursor done\' clears them\. |
| `message` | string | no | any value of this type | The update\, in the encoding\'s grammar | Every word after the encoding\, joined by one space\, read in the grammar the encoding names\. No word in it is read as a keyword of this command\, so a message can hold the words encoding or message\. Absent\, the encoding reads no word\. |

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
