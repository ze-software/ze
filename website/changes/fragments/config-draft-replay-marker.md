---
spec: config-draft-replay-marker
topic: Config
feature: configuration
pages: docs/guide/config-editor.md, docs/guide/web-interface.md, docs/guide/command-reference.md, docs/guide/health-checks.md, docs/guide/audit.md
compare: none: no comparison page describes a shared draft or what a commit asks about other users
checked: docs/features/configuration.md, website/compare/nos/management.md, website/faq/faq.md, website/guides/index.md
found-by: review
---

## Before

Several people can edit one configuration, and what they save goes into a shared
draft. When you saved, then deleted or renamed an entry, and saved or committed
again, the commit could report success and publish something else than you typed: a
setting lost, an old value kept, or an entry nobody asked for. For example, you set
the MTU of `dummy sibling`, saved, deleted `dummy target`, renamed `sibling` to
`target` and committed. `target` kept the old MTU, and a `sibling` with only the MTU
appeared.

A commit or a discard could also undo the work of a colleague without a word. No
editor opened over a saved draft that could not be read.

## After

You can save as often as you like. The draft keeps every saved change and is built
again from the committed configuration at each save, so nothing is applied twice.

Ze asks before it undoes something you have not seen. `commit now` stops when a
colleague has a pending change to the same setting or entry, when an entry you delete
was changed since, or when an entry you set something in was removed. It lists the
settings, with secrets hidden. `commit now force` goes on. `save` never asks. It does
tell you when one of your changes no longer fits the configuration, so that the next
commit would be refused.

A discard stops when it would take away an entry that a colleague works in.
`discard force <path>`, `discard force all` or `discard force session <id>` confirms
it. The browser shows the same question with a checkbox. The colleague is told, and the
audit log lists what was taken.

When `resume session` joins two sessions that set the same setting, the value of the
session that started later stays, and the answer names the value that was replaced.

An editor opens over a saved draft that cannot be read, and says so.
`discard saved all` names the users who lose saved settings, and
`discard force saved all` removes the draft. `ze doctor` reports such a draft as
`doctor-config-draft-unreadable`.

When the committed configuration holds a line your build of Ze does not know, the
commit names the line and gives the commands that import a corrected copy.

A saved draft from an earlier build cannot be read by this one. Commit or note what is
saved before you upgrade. Otherwise `discard force saved all` clears it, and the saved
settings are lost.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
