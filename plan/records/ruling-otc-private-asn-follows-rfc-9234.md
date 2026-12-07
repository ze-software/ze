# A private-ASN OTC at the Internet edge follows RFC 9234

Thomas, 2026-12-07, answering the choice in
`plan/release/fixes/spec-bgp-otc-internet-facing-edge.md` (voice-transcribed).

> follow the rfc/bird/frr

> you should never have asked me about this ruling as there is a major line
> which is to be RFC compliant. Non compliance (like route dampening which was
> found to be harmful and now has been activeityly deprecated) MUST have very
> good reason. Here you are saying I said on the 24th to break the RFC - it is
> most likely that I did not understand the question when asked or it was
> mis-recorded due to bad communication - NON RFC compliance MUST have a
> justification and this is not one.

Ze keeps withholding, at an Internet-facing edge, a route whose OTC Attribute
carries a Private Use ASN (the withhold that landed in `f2569d1c08`). It never
rewrites or strips an OTC Attribute a route already carries: RFC 9234 Section 5
says the attribute "MUST be preserved unchanged", and neither FRR nor BIRD
changes or removes it (`docs/architecture/meta/role.md`, Facts). This replaces
the rewrite-or-strip entry recorded on 2026-11-24 in that spec's
"Owner decisions" table, which Thomas says was most likely a misunderstanding
or a mis-recording, since it would break an RFC with no justification.
