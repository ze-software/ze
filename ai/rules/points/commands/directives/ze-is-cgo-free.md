---
kind: note
level:
stage:
---
**First-party Go builds run with `CGO_ENABLED=0`**, never relying on host defaults. Only test-only `-race` runs enable CGO, and race binaries never ship or serve as build evidence.
