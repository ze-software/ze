# QEMU test guest carries Python and ExaBGP pinned by checksum

Recorded on 2026-12-08 (originally in `plan/handover/2026-12-08-ci-cd-fixes.md`,
later retired into git history).

## Ruling (2026-12-08)

Thomas was asked `"may the nightly QEMU test guest carry Python and ExaBGP?"`,
with the choices:

- **A:** add Python and ExaBGP's latest stable release to the guest image as
  test-only contents pinned by checksum; nothing shipped changes
- **B:** skip those tests in the guest
- **C:** rewrite the Python helpers in Go

He answered: `"A"` (`docs/architecture/appliance/docker-host.md`).

## Implementation note

Landed in commit `40cb68e238` (`deploy/appliance/docker-host/binaries.json`),
carrying static Python 3.12.16 and ExaBGP `main` at `2d6190a2f5` (the oracle
commit named by `bgpls-vpn-exabgp-single`), test-only and pinned by checksum.
