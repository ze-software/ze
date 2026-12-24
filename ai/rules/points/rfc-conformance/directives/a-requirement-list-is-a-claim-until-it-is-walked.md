---
kind: note
level:
stage:
rationale: ai/rationale/rfc-compliance.md
---
**A requirement list is a claim until walked against the RFC text.** Model-generated lists invent plausible obligations, and `./le rfc` gates only compare summaries to tests without reading the RFC. Do not publish conformance numbers for unwalked documents without stating which part is bounded by `standards/rfc/extraction/<stem>.json`, and when correcting a published figure, name what both the old and new numbers measured.

Run both walk directions: forward (every normative site maps to a requirement or reasoned exclusion, catching omissions) and reverse (every gated requirement maps to a site or `unsourced-ids`, catching inventions). Quote each requirement row in `standards/rfc/short/<stem>.md` verbatim from its cited RFC section (`./le rfc check` refuses paraphrases; details in `docs/contributing/rfc-conformance-gates.md`, "The row quote"). Verbatim quotes catch inventions, not omissions, so the forward walk is still required.
