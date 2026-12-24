---
title: Linux, QEMU and the Appliance
when: writing Linux-only code, finding Linux or a library cannot do what a feature needs, bumping the kernel or an appliance dependency, or changing the initrd
severity: blocking
related: completion, testing, git-safety
---
directives ## Directives
  test-every-linux-only-path-inside-qemu
  test-guests-run-zes-own-system-not-alpine
  record-a-linux-limitation-in-the-register
interop-labs-and-docker-based-tests-need-a-qemu-runner-too ## Interop Labs and Docker-Based Tests Need a QEMU Runner Too
  ship-a-qemu-path-beside-every-docker-interop-lab
initrd-prefer-procfs-sysfs-over-external-commands ## Initrd: Prefer Procfs/Sysfs Over External Commands
  use-in-process-go-in-place-of-each-external-tool
appliance-dependency-bumps ## Appliance Dependency Bumps
  the-runbook-that-bumps-the-vendored-init
  review-the-builddir-pins-every-release-cycle
