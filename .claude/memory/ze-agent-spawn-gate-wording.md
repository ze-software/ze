---
name: ze-agent-spawn-gate-wording
description: ze's keyword gate on agent briefs was removed 2026-09-26; briefs need no gate-passing phrasing
metadata:
  type: project
---

The `pretool-agent-skill` hook that refused Agent briefs on keyword regexes (and needed a `/ze-*` skill name in the brief to pass) was removed on 2026-09-26, with the other hooks that judged wording (commit 888e0a7285). Briefs no longer need gate-passing phrasing.

**Why:** Thomas decided hooks keep only mechanical checks.

**How to apply:** write briefs plainly.
