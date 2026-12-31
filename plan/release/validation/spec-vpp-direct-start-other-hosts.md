# Spec: vpp-direct-start-other-hosts

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P2 |
| Subsystem | vpp |
| Release reason | VPP started from memory is accepted on one Linux server first. What it does on the other hosts Ze supports is checked before the first release |
| Scope | tooling |
| Depends | `spec-vpp-runs-from-the-ze-binary.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

## Task

Prove VPP started from the bytes in `ze` on the hosts that
`plan/release/features/spec-vpp-runs-from-the-ze-binary.md` leaves out, or state in
the VPP guide what does not work there.

That spec is accepted on the Linux server `claude` alone. In Thomas's words of
2026-12-31: "if it works on the Claude server, we will accept that it work and users
will have to report the issue for other OS if required". On this list of the rest:
"you can add this as a spec on todo before release but I do not want it to hold this
work". So nothing in the other spec waits for this one, and this one starts after it
has landed.

A result that VPP does not start on a host is a finding, not a failure of this spec: it
is fixed when it is small, and otherwise written in the guide with the reason.

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | A RHEL-family guest with SELinux enforcing, and a kernel Ze can manage VPP on (Linux 6.9 or later) | VPP starts under `ze-vpp@.service` from an installed RPM, and the audit log has no denial for it. If the policy forbids it, Ze's refusal names the policy, and the guide says how to allow it |
| AC-2 | The same guest, an RPM upgrade while VPP runs | VPP runs on until the new Ze adopts or replaces it, and the package leaves no VPP folder |
| AC-3 | A Debian and an Ubuntu guest on the newest kernel each distribution ships | VPP starts as in AC-1. Where the kernel is older than 6.9, Ze says so in plain words, and the guide names the distributions this excludes |
| AC-4 | An arm64 guest under systemd | VPP starts, lists its engines, and an IPsec and a WireGuard tunnel carry packets both ways |
| AC-5 | A physical network card on `vfio-pci`, with 2 MB hugepages | VPP started from memory drives the card and forwards packets |
| AC-6 | An amd64 CPU without AES instructions, or a guest that hides them | VPP runs without the `ipsecmb` engine, and the check after the start accepts it with a warning |

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| The side tests of 2026-12-31 | `docs/architecture/vpp-direct-start.md`, "What was measured" | Real VPP started from memory on the amd64 server and in an arm64 container. A stand-in passed under systemd | Extends the list of hosts |
| The Ubuntu 24.04 and Debian 13 guests | `./le test qemu vpp-unit` (`internal/le/test/qemu/vppunit.go`, `runVPPUnitHere`) | Boots each guest under systemd, with images pinned for amd64 and arm64, installs and upgrades a DEB, and runs the card steps on an emulated IOMMU | Extends them: a RHEL-family guest, and the arm64 images |

## Work Not Done

Nothing is started. No guest of the RHEL family exists for VPP, and no physical card is
assigned to a test.
