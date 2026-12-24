---
kind: note
level:
stage:
---
**Review builddir pins once per release cycle (at minimum quarterly):** check upstream gokrazy init for security fixes and `kernel.org` for the latest stable kernel (bumping `internal/appliance/kernel.version` and `kernelSourceSHA256` together with zero patch fuzz), run the bump runbook or record the review date, re-read every affected `kernel` entry in `docs/architecture/linux-limitations.md`, and re-confirm the GPLv2 source-offer sign-off. Before distributing the appliance image to third parties, a GPLv2 source-offer sign-off is required (`docs/architecture/appliance/gokrazy-build-pins.md`; none is recorded today, and it is a licensing decision).
