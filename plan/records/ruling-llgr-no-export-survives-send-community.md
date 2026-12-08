# The RFC 9494 Section 4.6 NO_EXPORT survives a `send-community` Suppress

Thomas Mangin, 2026-10-14, answering Q-7 of the graceful-restart RFC defects
spec (then `plan/immediate/spec-bgp-graceful-restart-rfc-defects.md`, now
`plan/release/fixes/spec-bgp-graceful-restart-rfc-defects.md`), recorded by
commit `3a51a0d55e` ("plan: owner accepts LDP, BFD, GR and Prefix-SID
recommendations"). His words (voice-transcribed):

> LDP, BFD, GR, Prefix-SID, accept

He accepted the recommendation of every open question of those four specs.
For graceful restart's Q-7, the question and the recommendation he accepted,
as that commit recorded them:

> Toward an IBGP neighbour without LLGR whose `send-community` suppresses
> standard communities, the Section 4.6 NO_EXPORT the GR egress filter adds is
> dropped by the Suppress. Fold the fix into D5 (an egress filter's Add of a
> value survives a send-community Suppress), or record it as a journal row for
> a separate fix?

> Fold into D5: same handler, same phase, and it is the Section 4.6 MUST on the
> very routes D4 starts sending

The answer recorded with it: "fold into D5. Its mechanism is not designed yet:
design round 6 owes it". Round 6 (commit `df67fe26fe`) designed the mechanism
for the Section 4.6 NO_EXPORT the GR egress filter attaches, and set aside
exempting every egress filter's Add from a Suppress; that choice is the
design's, not this ruling's.

What it decides: such a route reaches that neighbour with NO_EXPORT in its
COMMUNITIES, and the defect is fixed in the graceful-restart work rather than
left as a journal row. It follows RFC 9494 Section 4.6: "The NO_EXPORT
community [RFC1997] MUST be attached to the stale routes."
