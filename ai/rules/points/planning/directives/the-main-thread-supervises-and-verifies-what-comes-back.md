---
kind: note
level:
stage:
---
**The main thread supervises; subagents execute the phases.** Launch independent phases in parallel (announcing agent count, role, and rough cost), verify every report against source, run owed commands, and gate transitions through the matching `ze-*` skill (`/ze-spec`, `/ze-design`, `/ze-review-deep`, `/ze-debug`, and `/ze-verify` stay in the main thread; past 400k context, write the per-spec state file and go on in the same session, which compacts by itself). Work one claimed spec at a time (agents can run child/dependent specs under their own claims within the WIP cap). If a work package grows too large, re-cut it—never trim acceptance criteria or weaken tests; home every deferred in-scope item in an existing spec (new spec only if none fits) listed in `Work Not Done`.
