## Handoff

**Spec:** none yet. `plan/release/validation/spec-kernel-capability-gate.md` is the closest existing one: it owns the kernel check.
**Branch:** main
**Goal:** Make the full Docker kernel check answer again on a machine whose kernel is complete.

### What happens

The full Docker kernel check runs `ze doctor kernel-capabilities` in a bare container and refuses when any row is `absent` or `unknown`. Since `52e902c009` (2026-12-21) one row, `container-quota`, asks about a data directory and not about the kernel. The container sets no data directory, so the row answers `unknown` and the check refuses, whatever the kernel holds.

Observed on 2026-12-21 while recording a terminal demo:

`container-quota (CONFIG_QUOTA): unknown: data directory is not set; export ZE_DATA_DIR=<ext4-with-prjquota>`

### What it stops

Every run that makes the full check (each calls `interoplab.DockerKernel`):

- `./le setup docker kernel check`
- the terminal demos that are not `portable`
- the netlab run
- the VPP PPPoE proof
- the release candidate evidence run

A suite that names the capabilities it needs is not affected, unless it names `container-quota`.

### Where

- `probeQuotaDir` and `quotaProbe` in `internal/plugins/container/kernelcap_linux.go` produce the row. `docs/architecture/doctor-and-health-checks.md` describes the `unknown` answer as intended for an unset data directory.
- `checkDockerKernel` in `internal/le/interoplab/kernelcheck.go` refuses on it.

### To decide in the fix

An `unknown` row must keep refusing for a real kernel feature, so the refusal stays as it is. What needs a design is how the check treats a fact about a file system. Two candidates: enroll `CONFIG_QUOTA` as the kernel fact and leave the data directory to the post-config doctor check, or let an enrolment say that it is judged only where a data directory is set.

### Not the same problem

The `7.3.0-ze` kernel of the Linux server also lacks nine enrolled features (`bond`, `firewall-conntrack-bridge`, `firewall-conntrack-mark`, `firewall-fib-inet`, `firewall-reject-bridge`, `firewall-reject-netdev`, `firewall-socket`, `firewall-table-bridge`, `firewall-tproxy`). The full check refuses there until the server runs a kernel that has them, with or without this fix.

### Done when

`./le setup docker kernel check` passes on a kernel that has every enrolled feature, and still refuses one that lacks any.
