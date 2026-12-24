# `show announcements`

List active on\-demand announcements\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show announcements [tag <tag>] [selector <selector>] [family <family>]`
- Registry path: `show announcements`
- Mode: Read\-only
- Wire method: `ze-bgp:show-announcements`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: id\, family\, selector\, tag\-key\, tag\-value\, source\, created\, expires
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: none
- Pipe aliases: none

Each row carries the id\, the tag\, the family\, the peer selector\, the source and the creation time\. An expiry time is present only when the announcement was made with for\.

## Arguments

| Name | Type | Required | Values | Summary | Description |
| --- | --- | --- | --- | --- | --- |
| `tag` | string | no | any value of this type | Show only announcements carrying this tag key | The value is a tag key\, compared as text with the key each announcement was made with\. Absent\, announcements of every key are listed\. |
| `selector` | string | no | any value of this type | Show only announcements whose peer selector matches this pattern | The value is compared as text with the selector the announcement was made with\, so it MUST be spelled the way that announcement spelled it\. Absent\, announcements to every selector are listed\. |
| `family` | string | no | any value of this type | Show only announcements of this address family | The value is an address family as the family column reports it\, such as ipv4\/unicast\. Absent\, announcements of every family are listed\. |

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
