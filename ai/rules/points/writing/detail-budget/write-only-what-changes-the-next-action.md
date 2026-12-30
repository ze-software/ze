---
kind: directive
level: MUST
stage:
---
- **You MUST write what changes the reader's next action, and nothing else.** Detail feels like rigor while you write it, and every later reader pays for it, so a fact the reader can recover in seconds by opening the code MUST NOT be written down. Over budget means cut, never split into two documents. The budget of each artifact, the banned detail patterns, and how to ask a question in plain English are in `docs/contributing/writing-style.md`.
- **You MUST cite a location by its file and symbol, `session.go` `Session.Run`, so the reader can navigate, never to show that you looked.** A line number goes stale at the next edit of the file it points into. It is correct only when the line is the fact, or when a gate or a generator pins it: a stack frame, a gate's own message, a generated ledger row, a `file:line -> sha` audit entry, an `ai/digests/` anchor, a handoff edit range, a `<!-- source: -->` anchor.
