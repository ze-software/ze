---
spec: command-failure-declarations
topic: CLI
---

## Before

Commands in Ze had no structured way to declare the operational failures their
handlers can return. Running `ze <verb> ... --help`, `ze show command help`, or
`ze help command --verbose` showed a command's summary, description, usage,
arguments, and pipe operators, but gave operators no list of known failure
modes or the corrective commands for them. The generated Command Catalog,
command inventory, and website CLI Reference pages likewise carried no failure
documentation, and external plugins had no Stage 1 declaration field to
advertise how their commands fail.

## After

Built-in commands and plugins (compiled-in or external over Stage 1) can
optionally declare the operational ways a command can fail, each carrying what
the operator sees (`message`), an optional explanation (`why`), and the exact
corrective command or action (`fix`). Declarations are optional: commands
that declare no failures keep identical help and documentation output and are
never refused.

When a command declares failures, every help and documentation surface derives
them from that single declaration:

- `ze show command help` (and `system` / `plugin command help`) emits a
  `failures` list for the exact command path, without inheriting failures from
  parent commands.
- `ze <verb> ... --help` renders a `Failures:` section with each message,
  optional explanation, and `fix:` line.
- `ze help command '|' json` and `ze help command --verbose` include declared
  failures for visible commands while continuing to hide internal hidden
  commands.
- The generated Command Catalog, CLI Reference, Command Equivalents Detail
  pages (HTML and Markdown mirrors), and `llms.txt` render declared failures
  for visible commands; hidden commands that declare failures appear in a
  dedicated `Hidden commands` section at the end of the catalog and CLI
  Reference without entering operator command listings or completion.
- External plugin failure declarations are validated at Stage 1 and by
  `ze show plugin conformance run` (bounded to 64 entries per command and 512
  bytes per single-line field, with control characters and duplicates refused)
  and are cleaned up automatically on plugin stop, restart, or startup rollback.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
