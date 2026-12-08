# CLI structured data trees, Nushell-inspired pipes, depth summaries, and screen-width orientation

Thomas Mangin, 2026-12-07.

During a review of Ze's live command surface (639 visible commands), Thomas reviewed how operational commands place modifiers in subcommands instead of pipes. He also reviewed how nested data renders on terminals and how operators select, filter, search, sort, and inspect sub-parts of command output.

His rulings (voice-transcribed):

> All the commands we are using should have a pipe operator for things like details, summary and other modifiers. Currently it's not the case, many commands do not have those modifiers but carry the modification in the command show bgp has quite a few. ... I would also want to make sure that the command outputs are easy to read by human and therefore can easily be selected, filtered, search, get detail on sub part of the output.

> 1 where is nice accept = and == for comparaison
> 2 yes
> 3 limit <key> <value of key> .. | ..
> 4 show bgp should not have show bgp peer ..

> it is all how we organise information the data must allow filtering so the way it is represented now may not be correct (and may not render correctly)
> we may also have to limit the depth of data shown at level n, unless an "recursive" feature is used for example and instead a summary should be shown for table in table (or json in json)
> status and summary need to be pipe commands
> all rpki subcommand are filters on some of the rpki data the main command need to be richer to be allowed to be filtered

> Yes this is what I wanted from the start. Now, the data presented must fit in the screen (vertically it is easy to scroll) horizontally.
> so we should have command to convert list from column to raw [row]
> in many way taking idea from nushell but simpler
> nushell has select which is very usefull
> but the default behaviour should be what a user should need
> Yes, use select

Accordingly:

- **Default bare behavior serves the user first.** A bare `show <subject>` command prints the clean, screen-fitting overview an operator needs most of the time, with no pipe required.
- **One rich data tree per subject.** Each subject (`show bgp`, `show bgp rpki`, `show bgp rib`, `show host`, `show interface`, and sibling families) owns one structured, logically nested data tree rather than splitting views or sub-tables across separate subcommands. In particular, `show bgp` absorbs `show bgp peer*`, and `show bgp rpki` holds the full RPKI tree (`cache-servers`, `roas`, `aspas`) so every former RPKI subcommand becomes a pipe over it.
- **Depth-limited nested summaries and lazy evaluation.** Default rendering stops at a configured depth and summarizes deeper nested objects and tables (counts and key health facts) instead of printing table-in-table or JSON-in-a-cell output. Heavy collections (such as ROAs) are summarized lazily on the server unless zoomed into or explicitly expanded with `| depth <n>` or `| recursive`.
- **Nushell-inspired, simpler pipe vocabulary.**
  - `| status` and `| summary` are standard pipe commands across subjects.
  - `| get <field>` re-roots a nested object or table to depth `0` so row operators act directly on it (with optional short command aliases such as `| roas` or `| capabilities`).
  - `| select <fields...>` replaces `| display <fields...>` for column projection, paired with `| hide <fields...>` and `| fill`.
  - `| limit <key> <value>` provides uniform server-side indexed narrowing across commands (replacing ad-hoc single-key pipe names and `| detail <prefix>`).
  - `| where <field> <op> <value>` provides generic field-aware row filtering without `$it` or closure syntax. It accepts `=` and `==` for equality, plus `!=`, `~`, `>`, `<`, `>=`, and `<=`.
  - `| match <text>`, `| exclude <text>`, and `| sort <field> [desc]` provide text search and row sorting alongside `| first <n>`, `| last <n>`, and `| count`.
- **Horizontal screen-width fitting and orientation.** In `| text` and `| table`, output fits the terminal width automatically: horizontal columns when they fit, transposed layout (items across the top, fields down the left) or stacked vertical blocks when they overflow. Explicit `| transpose`, `| vertical`, and `| wide` override auto-fit. Structured formats (`| json`, `| yaml`, `| ndjson`, `| raw`) never change shape with screen width.
- **Documented reasoning for agents.** The full design logic, objectives, and structural rules live in `docs/architecture/cli/output-and-pipes.md`. Links from `ai/doors/commands-cli.md`, `ai/patterns/cli-command.md`, and `ai/INDEX.md` keep future agents aligned.
