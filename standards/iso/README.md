# ISO / non-IETF Standard References

Summaries of standards that are **not** published by the IETF and therefore do
not belong under `standards/rfc/`. ISO/IEC documents (for example ISO/IEC 10589, the base
IS-IS standard) are not freely redistributable, so this tree holds clean-room
summaries only, never the standard text itself.

No ISO/IEC 10589 text here is counted in any conformance figure, because that
text is a project reconstruction rather than the standard; the owner rule is in
`ai/META-DECISIONS.md`.

Layout mirrors `standards/rfc/`:

| Path | Contents |
|------|----------|
| `standards/iso/short/` | Clean-room short summaries (the verified source of truth for implementation), one file per standard |

Each summary opens with the `## Meta` table an RFC summary has, with its
enrolment, implementation, support and use-case rows. The roadmap reads the
summaries of every publisher's folder under `standards/`, and one table it
cannot read leaves the RFC gaps of every spec unjudged.

When implementing standard functionality, code MUST reference the standard and
clause, for example `// ISO/IEC 10589 clause 7.3.15: "<requirement>"`.

## Index

| Standard | Title | Summary | Status |
|----------|-------|---------|--------|
| ISO/IEC 10589:2002 | Intermediate System to Intermediate System intra-domain routeing protocol | [short/iso10589.md](short/iso10589.md) | Reference (IS-IS base, see `plan/spec-isis-*`) |

Related IETF RFCs for IS-IS (IP support and extensions) live under `standards/rfc/short/`:
RFC 1195, RFC 2966, RFC 3786, RFC 3787, RFC 5301, RFC 5303, RFC 5304, RFC 5305,
RFC 5308, RFC 5310.
