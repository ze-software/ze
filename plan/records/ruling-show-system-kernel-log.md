# `show system kernel-log` becomes `show system kernel log`

Thomas Mangin, 2026-12-31.

## Question put to Thomas

"Rename `show system kernel-log` to `show system kernel log`?" The
recommendation was yes: the grammar check refuses a hyphenated word beside its
own first half, `show system kernel`.

## Decision

Thomas answered (voice-transcribed): "Renaming the command, yes."

## What the answer settles

`log` is a child of `show system kernel`, which still answers by itself. The old
spelling is gone, with no alias, as for every command before the first release.
