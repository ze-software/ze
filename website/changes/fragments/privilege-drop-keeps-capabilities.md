---
spec: privilege-drop-keeps-capabilities
topic: Security
found-by: review
---

## Before

Starting `ze` as root on Linux with `ze.user` configured switched supplementary groups, GID, and UID without setting `PR_SET_KEEPCAPS` or restoring capabilities afterward. Linux cleared the daemon's effective, permitted, inheritable, and ambient capability sets to zero, causing subsequent XFRM/IPsec installs, FIB and interface changes, TUN setup, eBPF loads, and ping/traceroute operations to fail with permission errors.

## After

When `ze` starts as root on Linux with `ze.user` configured, the privilege drop now keeps the retainable subset of the daemon's four capabilities (`CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_NET_BIND_SERVICE`, and `CAP_BPF`) across every OS thread in the process and sheds all other root capabilities. On a full root host all four capabilities remain active in `CapEff`, `CapPrm`, `CapInh`, and `CapAmb` (so forked plugins inherit them), while a restricted root environment holding only a subset (such as `CAP_NET_ADMIN` alone) keeps that subset and starts cleanly.

<!-- source: internal/core/privilege/drop_linux.go -- Drop, applyRetainedCapabilities -->
<!-- source: internal/core/privilege/drop_caps.go -- retainedDaemonCapabilityMask, checkDropSecurebits, verifyDroppedCapabilities -->

If locked Linux securebits (`SECURE_KEEP_CAPS_LOCKED` without `SECURE_KEEP_CAPS`, or `SECURE_NO_CAP_AMBIENT_RAISE`), a capability syscall error, or post-drop verification prevent keeping the held daemon capabilities, `ze` refuses startup before switching UID when caught by the pre-check and prints an operator error naming the affected capabilities and the remedy.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
