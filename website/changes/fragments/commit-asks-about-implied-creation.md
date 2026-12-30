---
spec: commit-asks-about-implied-creation
topic: Config Editor
feature: configuration
pages: docs/guide/config-editor.md
compare: none: no comparison page describes what a commit asks about the pending changes of other users
checked: docs/features/configuration.md
found-by: review
---

## Before

A commit could publish an empty entry that a colleague had only pending, and answer
success without asking you. It happened when you had no setting left in that entry. For
example, a colleague saved a new `interface dummy x`. You deleted its MTU and copied `x`
to `y`. The colleague then discarded `x`, and your `commit now` published `x` and `y`,
both empty. Inserting a member in a colleague's new BGP group and deleting it again
could publish the group without the colleague's settings in the same way. An entry that
somebody had removed from the configuration could come back empty.

A commit could also lose an entry that you had created with nothing in it but one list.
When you deleted the last member of that list before the commit, the commit answered
success and the entry was not in the configuration.

## After

`commit now` stops and names the entry. It says whose pending change the entry is, or
that it was removed, and that your commit would publish it with no settings.
`commit now force` publishes the entry, and the colleague's changes stay pending, except
a setting that you deleted. `discard <entry>` drops your changes there, and the message
says when your copies of the entry go with them.

`save` tells you that the next commit will ask.

An entry that you created is now published when its last list member was deleted before
the commit.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
