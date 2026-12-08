---
spec: cli-catalog-and-pipe-gates
topic: CLI
---

## Before

The generated command catalog repeated four global pipe blocks for every piped command. It omitted `Usage` lines and declared `Column orders`. Ordinary prose punctuation such as periods and hyphens carried unnecessary backslashes. Commands had no structured channel to declare canonical examples across CLI help, the Markdown catalog, and the website CLI Reference.

## After

Commands and plugins can now declare canonical example invocations with a command line and a one-line summary. Declared examples appear in `show command help`, `ze help command`, `ze <command> --help`, the Markdown command catalog, and the website CLI Reference. Both `system command help` and `help command` now publish verified examples. The Markdown command catalog prints one shared `Pipe operators` reference table at the top. Each command section shows its `Usage` line, declared `Column orders`, and a compact pipe availability summary. Ordinary prose punctuation renders cleanly without stray backslashes.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
