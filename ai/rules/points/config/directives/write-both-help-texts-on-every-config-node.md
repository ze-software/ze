---
kind: note
level:
stage:
---
**Give every config node both `ze:help` and a distinct `description`.** `ze:help` renders on one completion row (`command.MaxSummaryChars` = 96, `ste.MaxDescriptiveWords` = 25); `description` fills the `?` popup (bounded by `command.MaxDescriptionBytes`). Enum values carry `ze:help` only. Schema-only nodes (`module`, `revision`, `grouping`, `typedef`, `import`) are unbounded — keep their prose in `description`. Enforced by `./le doc yang-contract help-shape`.
