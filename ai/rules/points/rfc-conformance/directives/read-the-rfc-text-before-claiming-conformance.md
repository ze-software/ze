---
kind: directive
level: MUST
stage:
---
**Before you claim a protocol behavior is correct, or report that Ze violates an RFC, you MUST read the RFC's own text in `standards/rfc/full/<stem>.txt` or `standards/rfc/drafts/` and quote at least one whole sentence with the section number you read it at.** A `standards/rfc/short/` summary is a derived artifact and never the authority, so a finding that cites only a requirement id, only a summary line, or only its own paraphrase is unverified and MUST be labeled so. Fetch a missing text first: `curl -o standards/rfc/full/rfcNNNN.txt https://www.rfc-editor.org/rfc/rfcNNNN.txt`. A text under `standards/reference/` is non-normative and MUST NOT be cited as the source of a requirement; enrolling one is an owner decision (`standards/reference/README.md`).
**The RFC MUST outrank ExaBGP API compatibility, which MUST outrank the ExaBGP implementation.** An RFC the current one obsoletes MUST NOT be read as evidence about what Ze owes; the lineage that matters runs forward, through the documents that update the current one and its errata. The enrolment walk, the extraction sign-off, the superseded marker and the ratchets are in `docs/contributing/rfc-conformance-gates.md`.
