---
kind: note
level:
stage:
---
**Authoritative text wins over summaries and compatibility habits.** `standards/rfc/short/` is a derived index, never the authority: before claiming protocol behavior is correct or violates an RFC, read the actual text in `standards/rfc/full/<stem>.txt` or `standards/rfc/drafts/` and quote at least one full sentence with its section number (fetch a missing RFC from `rfc-editor.org` first; anything citing only a summary line or requirement ID is unverified). `standards/reference/` is non-normative and needs an owner decision to enroll (`standards/reference/README.md`).

When authorities disagree, the current RFC (plus its updates and errata, never an obsoleted RFC) outranks ExaBGP API compatibility, which outranks ExaBGP's implementation. Keep Internet-Drafts (`draft-*`) out of RFC conformance counts and release targets, reporting them separately until published. Summarize non-RFC external contracts (ONIE, UEFI, on-disk formats) under `standards/<publisher>/short/` with matching ID prefixes (e.g., `ONIE-NOS-INTERFACE-3-1`, or `x-1` without sections); existing legacy entries in `standards/rfc/short/` stay until moved. The walk, sign-off, superseded marker, and ratchets live in `docs/contributing/rfc-conformance-gates.md`.
