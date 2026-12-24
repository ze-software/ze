---
kind: directive
level: MUST NOT
stage:
---
**Destructive git verbs MUST NOT be run** (see `AGENTS.md`, "Destructive git commands are FORBIDDEN"). Before anything destructive, save `git diff > backups/work-$(date +%Y%m%d-%H%M%S).patch`, write the commands to `tmp/delete-SESSION.sh`, tell the user, and stop.
