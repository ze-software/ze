---
kind: directive
level: MUST NOT
stage:
---
**Internet-Drafts (`draft-*`) MUST NOT count in RFC conformance figures, RFC targets, or release-profile obligations, and RFC conformance MUST be counted separately from draft conformance.** An Internet-Draft is not a published RFC and carries no formal RFC requirement. Ze can implement, summarize, and test a draft feature and report draft conformance in its own separate count, while keeping `draft-*` documents out of RFC conformance counts and release targets until they are published as RFCs.
**A contract Ze obeys that someone else wrote and that is neither an RFC nor an Internet-Draft (ONIE's NOS interface, the UEFI boot variables, a file system's on-disk format) MUST be summarized under `standards/<publisher>/short/` under its own stem (never added under `standards/rfc/`; existing legacy non-RFC contracts under `standards/rfc/short/` stay there until moved to their own publisher folders), and MUST be held to the same row quote, tag and proof rules as an RFC.** Its requirement ids take the prefix of its stem, `ONIE-NOS-INTERFACE-3-1`, or `ONIE-NOS-INTERFACE-x-1` where the source has no sections, and its tests carry the same `RFC requirement:` tag.
