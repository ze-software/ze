# Debian Policy Manual

## Meta

| Field | Value |
|-------|-------|
| Spec | Debian Policy Manual (control fields, version numbering, files, maintainer scripts) |
| Title | Debian Policy Manual, version 4.7.0.0 |
| Author | Debian Project |
| Status | Distribution specification |
| Authoritative URL | https://www.debian.org/doc/debian-policy/ |
| Source revision | 4.7.0.0, the release the Facts rows of docs/architecture/appliance/release-build.md cite |
| Source capture | none: no copy of the text is held in this repository (see `Enrolment reason`) |
| Enrolment | source-restricted |
| Enrolment reason | The Debian Project publishes the Debian Policy Manual at debian.org under the GNU General Public License; its text and licence files were not fetched and enrolled into this repository on 2026-12-02. With no captured source copy kept under standards/debian/full/, no requirement row can be quoted against it. |
| Implementation | ze |
| Implementation reason | Ze's `.deb` release packaging (`internal/le/build/release/packages.go`, documented in `docs/architecture/appliance/release-build.md`) follows Debian Policy for version strings, `/usr/lib/systemd/system/` unit placement, `/usr/share/doc/ze/copyright`, preserving `/etc/ze` on removal, and maintainer script upgrade behavior. |
| Support | - |
| Aggregate | drafts |
| Use cases | - |
| Optional use cases | - |

**Purpose:** the repository cites the Debian Policy Manual for `.deb` package
version numbering (hyphen revision separator and dot-separated numeric
comparison), file locations (`/usr/lib/systemd/system/`,
`/usr/share/doc/<package>/copyright`), preserving configuration under `/etc/`
on package removal, and `dpkg` upgrade unpack/postinst ordering in
`docs/architecture/appliance/release-build.md` (implemented by `spec-release-build`). The text itself is not kept in
this repository (see `Enrolment reason`).

**Scope:** `.deb` version numbering, file locations, configuration retention on
remove vs purge, and maintainer script upgrade order. General Linux filesystem
layout is tracked in `standards/fhs/short/fhs-3.0.md`; RPM package format and
scriptlet ordering are tracked in `standards/rpm/short/rpm-file-format.md`.

## No requirement rows

A row quotes the specification's own sentence, and `./le rfc check` refuses
a row whose source text is not under standards/debian/full/. No copy of the
text is held, so this summary declares no row and allocates no id. What the
release build design takes from the Debian Policy Manual is recorded in the
`## Facts` section of `docs/architecture/appliance/release-build.md`, each row
with its source and whether it is verified; the rows that cite Debian Policy
are unverified there.
