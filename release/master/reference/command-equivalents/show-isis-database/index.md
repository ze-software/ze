# `show isis database`

Show the IS\-IS link\-state database\.

Vendor map last reviewed 21 December 2026.

## Ze command

- Usage: `show isis database`
- Registry path: `show isis database`
- Mode: Read\-only
- Wire method: `ze-isis:show-database`
- Backends: any backend
- Task support: optional: the MCP call is synchronous, which is the default
- Subcommands: none: this command takes no subcommand
- Answer shape: tab
- Address fields: none
- Column order: lsp\-id\, level\, sequence\, lifetime\, checksum\, overload\, own
- Pipes, always: json\, ndjson\, table\, text\, yaml\, raw\, transpose\, vertical\, wide\, no\-more\, save\, status\, summary\, get\, depth\, recursive\, where\, match\, exclude\, sort\, count\, first\, last\, select\, hide\, fill
- Pipes, on its rows: none
- Pipes, while streaming: log
- Pipes, local process only: save
- Command pipes: `depth <value>`: Expand LSP decoded TLVs at depth 2 or greater; `limit lsp-id <value>`: Show one LSP ID across both IS\-IS levels; `recursive`: Expand all LSPs with decoded TLVs; `status`: Show LSDB health rollups and LSP rows; `summary`: Show compact LSDB counts by level and state
- Pipe aliases: none

Lists each LSP with its LSP ID\, sequence number\, remaining lifetime\, checksum\, and overload bit\, across Level\-1 and Level\-2\, wrapped in an lsps array\. The own field is true on the LSPs this node originated and false on the LSPs it learned from a neighbor\. Use \| depth 2 or \| recursive to expand decoded TLVs\.

## Arguments

No command-specific arguments listed.

## Examples

| Command | Summary |
| --- | --- |
| `show isis database` | Show IS\-IS link\-state database headers |
| `show isis database \| depth 2` | Show IS\-IS LSPs with decoded TLVs |
| `show isis database \| recursive` | Show full IS\-IS LSPs and decoded TLVs |
| `show isis database \| summary` | Show LSDB counts by level and state |

## Mapping intents

### IS\-IS link\-state database\, one line for each LSP

Category: Routing protocols

### IS\-IS link\-state database with the content of each LSP

Category: Routing protocols

`show isis database | recursive`

## Vendor equivalents

### Junos MX
- `show isis database` (verified, junos\-show\-isis\-database)
  - Intent: IS\-IS link\-state database\, one line for each LSP
- `show isis database extensive` (verified, junos\-show\-isis\-database)
  - Intent: IS\-IS link\-state database with the content of each LSP

### IOS XR
- `show isis database` (verified, iosxr\-isis\-commands)
  - Intent: IS\-IS link\-state database\, one line for each LSP
- `show isis database detail` (verified, iosxr\-isis\-commands)
  - Intent: IS\-IS link\-state database with the content of each LSP

### SR OS
- `show router isis database` (verified, nokia\-cmst\-d)
  - Intent: IS\-IS link\-state database\, one line for each LSP
- `show router isis database detail` (verified, nokia\-cmst\-d)
  - Intent: IS\-IS link\-state database with the content of each LSP

### VyOS
- `show isis database` (verified, vyos\-src\-show\-isis)
  - Intent: IS\-IS link\-state database\, one line for each LSP
- `show isis database detail` (verified, vyos\-src\-show\-isis)
  - Intent: IS\-IS link\-state database with the content of each LSP
