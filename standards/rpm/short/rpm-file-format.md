# RPM File Format and Package Specification

## Meta

| Field | Value |
|-------|-------|
| Spec | RPM File Format (v4/v6), Version Tag Rules, Signature Enforcement, and Scriptlet Ordering |
| Title | RPM Reference Manual: File Format (v4 and v6), Spec File Format, and Scriptlets |
| Author | RPM Software Management |
| Status | Distribution specification |
| Authoritative URL | https://rpm-software-management.github.io/rpm/manual/format_v4.html |
| Source revision | 4.x / 6.0, the releases the Facts rows of docs/architecture/appliance/release-build.md cite |
| Source capture | none: no copy of the text is held in this repository (see `Enrolment reason`) |
| Enrolment | source-restricted |
| Enrolment reason | RPM Software Management publishes the RPM Reference Manual at rpm-software-management.github.io under its upstream copyright and licence notices, which were not fetched and enrolled into this repository on 2026-12-02. With no captured source copy kept under standards/rpm/full/, no requirement row can be quoted against it. |
| Implementation | ze |
| Implementation reason | Ze's `.rpm` release packaging and CI hash verifier (`internal/le/build/release/`, documented in `docs/architecture/appliance/release-build.md`) assemble signed RPMs through vendored `google/rpmpack`, skip the RPM signature header when comparing signed local RPMs against unsigned CI rebuilds, avoid hyphens in the Version tag, and rely on RPM upgrade scriptlet ordering. |
| Support | - |
| Aggregate | drafts |
| Use cases | - |
| Optional use cases | - |

**Purpose:** the repository cites the RPM file format and manual for the
96-byte lead and 8-byte-aligned signature header layout (so CI reproducibility
comparison hashes the lead, main header, and payload past the signature
header), RPM 6.0 / Fedora 45 default refusal of unsigned packages, Version tag
character rules, and upgrade file-unpack and `%post` scriptlet ordering in
`docs/architecture/appliance/release-build.md` (implemented by `spec-release-build`). The text itself is not kept in
this repository (see `Enrolment reason`).

**Scope:** RPM package binary layout, signature header boundary, signature
verification defaults, Version tag syntax, and upgrade scriptlet order. General
Linux filesystem layout is tracked in `standards/fhs/short/fhs-3.0.md`; Debian
packaging rules are tracked in `standards/debian/short/debian-policy.md`.

## No requirement rows

A row quotes the specification's own sentence, and `./le rfc check` refuses
a row whose source text is not under standards/rpm/full/. No copy of the text
is held, so this summary declares no row and allocates no id. What the release
build design takes from the RPM format and manual is recorded in the
`## Facts` section of `docs/architecture/appliance/release-build.md`, each row
with its source and whether it is verified; the rows that cite RPM are
unverified there.
