# Filesystem Hierarchy Standard (FHS) 3.0

## Meta

| Field | Value |
|-------|-------|
| Spec | Filesystem Hierarchy Standard (FHS), version 3.0 |
| Title | Filesystem Hierarchy Standard, version 3.0 |
| Author | Linux Foundation |
| Status | Industry specification |
| Authoritative URL | https://refspecs.linuxfoundation.org/FHS_3.0/fhs/index.html |
| Source revision | 3.0, the release the Facts rows of docs/architecture/appliance/release-build.md cite |
| Source capture | none: no copy of the text is held in this repository (see `Enrolment reason`) |
| Enrolment | source-restricted |
| Enrolment reason | The Linux Foundation publishes FHS 3.0 at refspecs.linuxfoundation.org under its own copyright and licence notices, which were not fetched and verified for verbatim redistribution in this repository on 2026-12-02. With no captured source copy kept under standards/fhs/full/, no requirement row can be quoted against it. |
| Implementation | ze |
| Implementation reason | Ze's Linux tarball, `.deb`, `.rpm`, path classifier (`internal/core/paths`), and versioned layout (`internal/core/installlayout`, documented in `docs/architecture/appliance/release-build.md`) place locally installed files under `/usr/local`, packaged files under `/usr`, and host configuration under `/etc/ze`. |
| Support | - |
| Aggregate | drafts |
| Use cases | - |
| Optional use cases | - |

**Purpose:** the repository cites FHS 3.0 as the filesystem layout convention
for locally installed software (`/usr/local/bin`, `/usr/local/lib/ze`),
package-managed software (`/usr/bin`, `/usr/lib/ze`, `/usr/share/ze`), and
host-specific configuration (`/etc/ze`) in
`docs/architecture/appliance/release-build.md` (implemented by `spec-release-build`). The text itself is not kept in
this repository (see `Enrolment reason`).

**Scope:** directory hierarchy placement for `/etc`, `/usr`, and `/usr/local`.
Debian-specific packaging paths and maintainer script rules are tracked in
`standards/debian/short/debian-policy.md`.

## No requirement rows

A row quotes the specification's own sentence, and `./le rfc check` refuses
a row whose source text is not under standards/fhs/full/. No copy of the text
is held, so this summary declares no row and allocates no id. What the release
build and versioned-install design takes from FHS 3.0 is recorded in the
`## Facts` section of `docs/architecture/appliance/release-build.md`, each row
with its source and whether it is verified; the row that cites FHS 3.0 is
unverified there.
