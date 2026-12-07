# `show bgp peer history`

Show FSM state transitions for a peer over time\.

## Ze command

- Registry path: `show bgp peer history`
- Usage: `show bgp peer history`
- Mode: Read\-only
- Wire method: `ze-bgp:peer-history`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: timestamp\, from\, to\, reason
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, no\-more\, save\, match\, count\, first\, last\, display\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `limit peer <value>`: Narrow peers by selector
- Pipe aliases: none

Each row reads as a sentence\: when the transition happened\, the state it left\, the state it reached\, and the reason\. Narrow to one peer with \'\| limit peer \<selector\>\'\. A missing selector or one that matches multiple peers is refused\. A peer whose transitions were never recorded answers \'no history for peer\'\.

## Arguments

No command-specific arguments listed.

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
