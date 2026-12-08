# LLGR_STALE is preserved on every further advertisement, unconditional on presence

Thomas Mangin, 2026-10-14, answering Q-3 of the graceful-restart RFC defects
spec (then `plan/immediate/spec-bgp-graceful-restart-rfc-defects.md`, now
`plan/release/fixes/spec-bgp-graceful-restart-rfc-defects.md`), recorded by
commit `3a51a0d55e` ("plan: owner accepts LDP, BFD, GR and Prefix-SID
recommendations"). His words (voice-transcribed):

> LDP, BFD, GR, Prefix-SID, accept

He accepted the recommendation of every open question of those four specs.
For graceful restart's Q-3, the question and the recommendation he accepted,
as that commit recorded them:

> Preserve LLGR_STALE on every further advertisement of a route whose received
> COMMUNITIES carries it, whatever `send-community`, `community-remove`, a
> `filter_community` `community { strip }`, a policy Set/Suppress or a
> raw-override policy response says?

> Yes, unconditional on presence: the Section 4.3 bullet is stated without
> exception, and the one code-8 handler sees the source attribute but not the
> route's metadata. A `send-community none` destination then receives
> COMMUNITIES holding LLGR_STALE alone. No config refusal for
> `community-remove ffff0006`: the runtime exemption makes it inert, and the
> guide says so.

The answer recorded with it: "unconditional LLGR_STALE preservation, on the
widened text (all four D5 sites, raw-override included, R-10 accepted); no
config refusal of `community-remove ffff0006`". The alternative he did not
take was to preserve it only for routes Ze holds as LLGR-stale.

It follows RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed
when the route is further advertised."
