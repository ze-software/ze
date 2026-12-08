---
spec: cli-pipe-column-modifiers
topic: CLI
---

## Before

Operational commands only supported `| display` to keep named columns. They had no operator to drop columns, zoom into a nested branch, filter rows by field, exclude matching text, or sort rows. Human `| text` and `| table` output printed nested objects without a depth cap and ignored terminal width. Tab completion listed pipe operators in one flat alphabetical list and only offered field names after `| display` and `| limit`.

## After

`| select <fields...>` replaces `| display` outright. Operators can now drop columns with `| hide <fields...>` and zoom into nested branches with `| get <field[.sub]>`. Row filtering and ordering now include `| where <field> <op> <value>` (`=`, `==`, `!=`, `~`, `>`, `<`, `>=`, `<=`), `| exclude <text>`, and `| sort <field> [asc|desc]`. Standard overridable `| status` and `| summary` operators work across structured commands, and `show bgp`, `show bgp family`, and `show bgp rpki` use declared `summary` overrides.

Human `| text` and `| table` output now stops at depth 1 for tables and depth 2 for single records. Deeper nested values print as compact summaries, and `| depth <n>` or `| recursive` expands further. Interactive CLI sessions, SSH PTY sessions, TTY `ze cli -c` (`ZE_CLI_WIDTH`), and TTY `ze pipe` pass terminal width to the human renderer. Multi-row tables fit horizontally when space allows, auto-transpose side by side when columns overflow, and stack vertically when both overflow. Explicit `| transpose`, `| vertical`, and `| wide` override auto-fit, while `| json`, `| yaml`, `| ndjson`, and `| raw` stay unchanged.

Tab completion after `|` orders suggestions into four groups: views and branches, filters and search, shaping and orientation, and formats. Argument completion now offers declared field names after `| select`, `| hide`, `| get`, `| where`, `| sort`, and `| limit`. It also suggests comparison operators after `| where <field>` and `desc` or `asc` after `| sort <field>`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
