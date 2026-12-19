# Non-normative reference documents

This tree holds external best-practice and operational guidance documents that
Ze developers read for context. They are not requirements.

| Rule | Reason |
|------|--------|
| A document here MUST NOT be the source of an `standards/rfc/short/` summary, a requirement row, or an `RFC requirement:` tag | Best-practice and operational guidance is advice to operators. It does not oblige an implementation |
| Only the owner can move a document from here into `standards/rfc/full/` or `standards/rfc/drafts/` | Moving it there makes it a candidate for enrolment, which adds requirements |
| A Standards Track RFC goes in `standards/rfc/full/`, not here, even when its working group writes mostly operational documents | RFC 8212 and RFC 9774 are GROW and IDR documents that update RFC 4271, so they oblige Ze |

## Layout

| Path | Publisher / Contents | Format |
|------|----------------------|--------|
| `ietf/<wg>/<stem>.txt` | IETF BCP and Informational RFCs and active drafts (`grow`, `idr`, `opsec`). The file name is the document stem without a revision, as in `standards/rfc/full/` and `standards/rfc/drafts/`. The IETF category is not in the name, because it changes when a draft is published or an RFC is obsoleted | Plain text from the IETF datatracker |
| `mef/<stem>.md` | Mplify Alliance (formerly MEF Forum) SD-WAN and SASE specifications (`mef/README.md`: MEF 70.2, MEF 88, MEF 105, MEF 117) | Clean-room Markdown reference summaries (copyrighted PDFs are not stored) |
| `ncsc/<stem>.md` | UK National Cyber Security Centre (NCSC) BGP best-practice guidance (`border-gateway-protocol-technical-paper.md`, Crown copyright under Open Government Licence v3.0) | Markdown converted from the authoritative PDF |
| `ripe/<stem>.md` | RIPE Best Common Practices collection (`ripe/INDEX.tsv`, all 20 documents from `https://www.ripe.net/publications/docs/ripe-documents/best-common-practices/`, including `ripe-378.md`, `ripe-580.md`, `ripe-690.md`, `ripe-706.md`, `ripe-772.md`, and `ripe-823.md`) | Markdown converted from the authoritative RIPE Document Store pages |

`ietf/INDEX.tsv` records, for each IETF document, what the IETF datatracker said on
the date in its header: the working group, the category (for a draft, the
intended status, often unset), the revision, the location, the RFCs that obsolete
it, and the title. When a document is already present in `standards/rfc/full/` or
`standards/rfc/drafts/`, its row names that location and this tree does not hold a second
copy.

## Refreshing

`./le data ietf-reference update` rewrites `ietf/INDEX.tsv` from the datatracker.
The subdirectories of `ietf/` are the working groups it reads, so tracking a
new group is creating its directory. For each group it selects every RFC whose
category is BCP or Informational and every active draft, and it downloads the
text of a selected document into `ietf/<wg>/` when the file is missing there,
or, for a draft, when the revision moved. It answers how many rows were added,
updated and unchanged, and which files under `ietf/<wg>/` no row selects any
longer.

| Guarantee | Reason |
|-----------|--------|
| It never writes `standards/rfc/full/` or `standards/rfc/drafts/` | A document held there is the owner's copy, and its row only names the location |
| It deletes nothing | A file no longer selected is reported, and the owner decides what happens to it |
| A failed fetch fails the command and changes no file | Every read finishes before the first write, so the index is never partial |

## Scope

| Working group | Contents |
|---------------|----------|
| `idr` | Every published BCP and Informational RFC, and every active draft |
| `grow` | Every published BCP and Informational RFC, and every active draft |
| `opsec` | Every published BCP and Informational RFC. The group has no active draft and no Standards Track RFC |

A BCP or Informational RFC that the owner has already reviewed stays in
`standards/rfc/full/`, and its row in `ietf/INDEX.tsv` names that location. Its summary
records the ruling: RFC 7454 and RFC 8195 are declared non-normative, and
RFC 6996 and RFC 7999 are enrolled for the MUST-level obligations they do state.
