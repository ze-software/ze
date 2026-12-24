---
kind: note
level:
stage:
---
**Record Linux or library limits once in `docs/architecture/linux-limitations.md`** with the source file, function, quoted line, and kernel/module version read (mark `unverified` if you could not read the source, naming what settles it). RFC gap notes, guides, comments, and errors cite the entry ID instead of restating it. When bumping `internal/appliance/kernel.version` or a named module, re-read every affected entry and update its `Checked` line so `TestLinuxLimitsCheckedAtShippedVersions` (`internal/appliance/linux_limits_test.go`) stays meaningful.
