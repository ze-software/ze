# RFC Conformance Details (quotes, walks, implementer kinds, stack rules)

**When:** writing, changing, reviewing, or testing protocol code, RFC summaries under standards/rfc/short/, or RFC-tagged tests
**Severity:** blocking
**Related:** rfc-compliance, testing, interop-and-goal-validation

## Directives

**Authoritative text wins over summaries and compatibility habits.** `standards/rfc/short/` is a derived index, never the authority: before claiming protocol behavior is correct or violates an RFC, read the actual text in `standards/rfc/full/<stem>.txt` or `standards/rfc/drafts/` and quote at least one full sentence with its section number (fetch a missing RFC from `rfc-editor.org` first; anything citing only a summary line or requirement ID is unverified). `standards/reference/` is non-normative and needs an owner decision to enroll (`standards/reference/README.md`).

When authorities disagree, the current RFC (plus its updates and errata, never an obsoleted RFC) outranks ExaBGP API compatibility, which outranks ExaBGP's implementation. Keep Internet-Drafts (`draft-*`) out of RFC conformance counts and release targets, reporting them separately until published. Summarize non-RFC external contracts (ONIE, UEFI, on-disk formats) under `standards/<publisher>/short/` with matching ID prefixes (e.g., `ONIE-NOS-INTERFACE-3-1`, or `x-1` without sections); existing legacy entries in `standards/rfc/short/` stay until moved. The walk, sign-off, superseded marker, and ratchets live in `docs/contributing/rfc-conformance-gates.md`.

**Tie new protocol code straight to its quoted requirement.** For functions added from 2026-09-24 (no backfill required for older code), put the quoted text above the implementing function or statement (`// RFC NNNN Section X.Y: "quoted text"`) and put the section reference at callers that apply or verify it (`// RFC NNNN Section X.Y`). For non-RFC contracts under `standards/<publisher>/short/`, use the summary's ID prefix in place of `RFC NNNN` (omitting `Section X.Y` when there are no sections).

Keep quoted sentences byte-exact, including their closing full stop inside the quote marks — never alter a quote to satisfy a comment-punctuation linter (`godot` in `.golangci.yml` exempts quoted text).

**Judge conformance on what the whole stack actually produces.** A requirement met through Linux XFRM, netlink, or another layer counts only when a test verifies the boundary Ze actually installs (preferring integration tests of installed kernel state over builder unit tests); uncalled encoders or dead code emit nothing and never count.

Keep defects, gaps, exclusions, and extensions distinct:
- **Defect:** violates an applicable requirement on the default path — fix it and update broken tests; never mark defective default behavior correct.
- **Gap:** missing applicable capability (including optional features outside agreed scope), still counted where applicable.
- **Exclusion:** `{not-applicable}` for obligations binding topology/IANA/future specs; `binds-another-role` only with proof neither Ze nor its lower layers fill that role; `excluded-kind: feature-out-of-scope` only for obligations conditional on an optional absent feature (citing the RFC condition and scope decision); `{superseded}` pointing to a proven successor (`restated` or `dropped`).
- **Explicit extension:** keep its RFC section, config, and reason in the scope record; never count it as conformant or let it degrade the proven default path.

**Declare who implements each summarized document.** Every summary states exactly one kind so the ledger counts only Ze's Go code:

| Kind | What it says | Counted |
|------|--------------|---------|
| `ze` | Ze implements the document's obligations in Go | yes |
| `mixed` | Ze implements part in Go and another layer performs the rest | Ze's part only |
| `third-party` | a layer under or beside Ze performs it and Ze holds no Go code for it | no |
| `foundation` | the document defines, registers or describes, and obliges no implementer | no |

For `mixed` and `third-party`, name the exact component and mechanism (e.g., Linux XFRM for ESP/AH, Linux TCP stack, Go standard library), never just "the kernel". Even for requirements outside the count, test every observable boundary Ze installs (selectors, SAs, socket options, counters). Where a document-level `third-party` ruling meets a requirement Ze actively configures, the requirement-level whole-stack rule wins (`mixed`).

**A requirement list is a claim until walked against the RFC text.** Model-generated lists invent plausible obligations, and `./le rfc` gates only compare summaries to tests without reading the RFC. Do not publish conformance numbers for unwalked documents without stating which part is bounded by `standards/rfc/extraction/<stem>.json`, and when correcting a published figure, name what both the old and new numbers measured.

Run both walk directions: forward (every normative site maps to a requirement or reasoned exclusion, catching omissions) and reverse (every gated requirement maps to a site or `unsourced-ids`, catching inventions). Quote each requirement row in `standards/rfc/short/<stem>.md` verbatim from its cited RFC section (`./le rfc check` refuses paraphrases; details in `docs/contributing/rfc-conformance-gates.md`, "The row quote"). Verbatim quotes catch inventions, not omissions, so the forward walk is still required.
