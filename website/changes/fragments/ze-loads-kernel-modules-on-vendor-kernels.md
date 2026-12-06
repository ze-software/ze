---
spec: ze-loads-kernel-modules-on-vendor-kernels
topic: Kernel
feature: system-readiness
---

## Before

On standard Linux distribution kernels (Debian, Ubuntu, Fedora, RHEL and rebuilds, Arch Linux, and Alpine), networking features shipped as loadable kernel modules (`nf_tables`, firewall flowtables, traffic-control ingress policers/qdiscs/classifiers, flow sampling, interface mirroring, flow-export conntrack, conntrack helpers, L2TP, MPLS, WireGuard, XFRM) either refused to start with no automatic load path or started while silently failing to apply. Three separate subsystems invoked `modprobe` with ad-hoc timeouts and silent fall-throughs, and `ze doctor` had no unified view of vendor-kernel module readiness.

## After

When running on a distribution kernel (any Linux release not ending in `-ze`), Ze automatically loads the missing kernel modules declared by configured features via the host's configured `modprobe` binary before the kernel-capability start gate checks them. On Ze's own `-ze` kernel, every networking feature is built in and Ze executes zero external binaries. Distribution packages (`.deb`/`.rpm` under `/usr` where `/usr/lib/ze` is root-owned) run `ExecStartPre=+/usr/bin/ze kernel module load` and the matching `ExecReload` pre-step so the long-lived daemon stays unprivileged without `CAP_SYS_MODULE`; standalone `/usr/local` installs omit the root pre-step and refuse missing modules with exact `sudo modprobe -- <module>` commands and service remedies. Operators can run `sudo ze kernel module load` directly (including `| json`, `| yaml`, and `| table`), toggle automatic loading with `environment { daemon { load-kernel-modules false; } }` (`ze.daemon.load-kernel-modules`), and inspect kernel identity, distribution family, modprobe path, and per-module readiness (`loaded`, `built-in`, `loadable`, `not-shipped`) with `ze doctor`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
