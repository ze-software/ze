---
kind: note
level:
stage:
---
**A test written against already-working code proves nothing until you watch it fail.** Revert the fix, rebuild the artifact it drives, confirm red, restore and confirm green, and record the red (via `./le rfc record` for RFC-tagged carriers; the main thread runs the rebuilds and tests).
