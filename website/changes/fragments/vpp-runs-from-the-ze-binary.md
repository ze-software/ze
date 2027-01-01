---
spec: vpp-runs-from-the-ze-binary
topic: VPP
feature: installation
pages: docs/guide/vpp.md, docs/guide/health-checks.md, docs/guide/appliance.md, docs/guide/ze-install.md, docs/guide/self-update.md, docs/research/vpp-deployment-reference.md
compare: none: no comparison page says how Ze's VPP gets onto a host
---

## Before

On a Linux server, Ze unpacked the VPP inside `ze` into a folder of its release, about 84 MB, before it started VPP. That folder could be damaged or fill the disk, and user `ze` could write to it. A package upgrade waited up to 30 seconds for the new VPP before it deleted the old folder. When VPP started without one of its crypto engines, Ze did not notice, and IPsec or WireGuard could have nothing to encrypt with.

## After

Ze starts VPP directly from the bytes in the `ze` program, in memory. It writes no VPP file to the disk, and the start needs no root. One program is on the disk, and two services run it: `ze.service` and `ze-vpp@<release>.service`. The appliance keeps VPP as files in its read-only image.

- **Checked at each start.** Ze compares every file of VPP with its SHA-256. After the start it asks VPP which plugins, crypto engines and drivers it loaded, and does not use a VPP that lacks one (`doctor-vpp-module-missing`).
- **Memory.** The files of VPP stay in memory while it runs: about 79 MB on amd64 and 65 MB on arm64. Without the DPDK plugin it is 54 and 47 MB.
- **Upgrades.** A package upgrade no longer waits for VPP.
- **New reports in `ze doctor`.** `doctor-vpp-memory-refused`, `doctor-vpp-memory-short`, `doctor-vpp-module-missing` and `doctor-vpp-not-checked`. `doctor-vpp-files-write` is gone.

**Who must act:** on a host where `vm.memfd_noexec` is 2, VPP does not start until you run `sudo sysctl -w vm.memfd_noexec=1`. Ze names the setting and the command, and does not write VPP to the disk instead. If a security tool watches for programs that run from memory, tell it to allow Ze. A script that runs `ze vpp bundle unpack`, or reads `vpp-on-disk` from `show version list`, must drop them: both are gone.

**Proven so far:** Ze started VPP 26.06 this way on an amd64 Linux server, in a container without systemd. The start under systemd with traffic, a Red Hat system with SELinux, arm64 with systemd and a physical network card are not proven yet.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
