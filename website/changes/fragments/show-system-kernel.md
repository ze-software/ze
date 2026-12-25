---
spec: show-system-kernel
topic: Kernel
feature: host-inventory
pages: docs/guide/command-reference.md, docs/guide/appliance.md, docs/guide/production-diagnostics.md
compare: none: grep -rnil 'show system kernel\|kernel manifest' docs/comparison.md website/compare/ matched no comparison row
---

## Before

Operators inspecting the running Linux kernel only had `show host | kernel`, which returned raw `/proc/cmdline` parameters without redacting sensitive tokens and did not expose the kernel ELF GNU build-id, `/proc/config.gz` SHA-256 digest, parsed build date and compiler, CPU vulnerability mitigations from sysfs, appliance build provenance, or running-versus-installed discrepancy checks. Appliance runtime kernel builds emitted only a flat `kernel.version` summary and placed no build provenance manifest inside each read-only A/B root slot.

## After

- **Read-only kernel audit command:** `show system kernel` (available online across CLI, SSH, REST, gRPC, Web, and MCP, and offline when no daemon answers) separates live Linux runtime facts (`runtime`: release, version, architecture, machine, ELF `NT_GNU_BUILD_ID`, parsed build date and compiler, decompressed `/proc/config.gz` SHA-256, redacted command line, taint mask, microcode revision, security CPU flags, and dynamically discovered `/sys/devices/system/cpu/vulnerabilities/*` mitigations) from root-slot build provenance (`provenance`) and running-versus-installed checks (`verification`), listing every missing, unreadable, or unmounted item in `unavailable`. Standard views (`| status`, `| summary`, `| runtime`, `| provenance`, `| mitigations`, `| patches`, `| verification`, `| get <branch>`, `| depth <n>`, `| recursive`) and formats (`| json`, `| yaml`, `| table`) all project from one structured document.
- **Root-slot build provenance on appliances:** Runtime kernel builds emit `kernel-manifest.json` beside `vmlinuz`, `config`, and `kernel.version` with deterministic `source-revision`, ordered patches, and explicit-only `security-backports` headers (never inferred from kernel version strings). Image assembly validates the manifest and embeds it at `/etc/ze/kernel-manifest.json` inside each A/B read-only root slot so upgrades and rollbacks retain slot-matched provenance. Externally managed Linux hosts work without a manifest (`installation-mode: host-managed`, `provenance.status: absent`, `verification.status: unverifiable`).
- **Doctor warnings on appliances:** `ze doctor` and `show doctor` run the `host-kernel-audit` pre-config check on appliances, warning under `doctor-host-kernel-manifest-malformed` (fix: `show system kernel | provenance`) when `/etc/ze/kernel-manifest.json` is corrupt or oversized and under `doctor-host-kernel-discrepancy` (fix: `show system kernel | verification`) when the running kernel differs from the active root-slot manifest or `/lib/modules`. Verified appliances and externally managed hosts emit no warning.
- **Shared command-line redaction:** Both `show system kernel` and `show host | kernel` now scrub sensitive `/proc/cmdline` values (credential keys such as `password`, `passwd`, `token`, `secret`, `passphrase`, `psk`, `md5`, `*-key`, `cryptkey`, `luks.*`, `rd.luks.*`, `systemd.credential*`, `sshkey`, URL userinfo, bcrypt and SHA-crypt password hashes, and PEM private-key blocks) to `<redacted>` while keeping ordinary boot flags intact.

## Corrects

none

## Exposure

Installations where sensitive parameters (such as LUKS keys, systemd credentials, passwords, tokens, URL userinfo, password hashes, or PEM private keys) were passed on the Linux kernel command line could expose those values in `show host | kernel` output to read-only operators. Systems with no secrets in `/proc/cmdline` were not exposed.

## Upstream

none

## Asked by

none
