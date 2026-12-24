---
kind: note
level:
stage:
---
**Pair every host-kernel Docker interop lab with a QEMU runner in the same change.** Docker Desktop and colima VMs lack host-kernel features, so Docker-only labs cannot run on a dev machine. Build:
1. A native netns lab under `internal/le` (Ze and peer daemon in separate netns joined by veth, no Docker), registered under `./le test deployment` or `./le test qemu` and listed in `docs/architecture/testing/qemu-integration.md`.
2. The same packaged peer where Alpine supplies it (`packages` on `./le test qemu run`), or Ze's docker-host image via `./le test qemu docker-lab`.
3. Ze's runtime kernel, adding every required `CONFIG_*` symbol to `deploy/kernel/runtime/runtime.config` and `deploy/kernel/runtime/runtime.require` so silent demotion to `=m` fails the build. Never use a stock Alpine kernel probe to skip `--kernel`.
