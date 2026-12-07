---
kind: directive
level: MUST
stage:
---
**A bare display command (`show <noun>`) MUST enumerate all items in lightweight form without a `list` or `detail` subcommand; where a separate enumeration subcommand is genuinely required alongside sibling verbs (`show env list`, `show data list`, `show fleet divergence list`), it MUST be spelled `list` and MUST NOT be spelled `ls`, `dir`, `all`, or any other abbreviation.** One concept carries one name (`ai/rules/writing.md`, habit 1), so an operator never guesses a second spelling at the next noun, and `list` MUST NOT share a token slot with a positional selector (`R11`). An action that enumerates something other than the members of the set its noun names is a different concept and takes a different word: `show data registered` answers the key patterns the code declares, not the keys the store holds. Ze is unreleased, so a retired or duplicate spelling MUST be replaced outright rather than aliased.
