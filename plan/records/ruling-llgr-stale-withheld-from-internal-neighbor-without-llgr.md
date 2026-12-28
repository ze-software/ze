# A long-lived stale route is withheld from an internal neighbor without LLGR, unless the operator asks for it

Thomas Mangin, 2026-12-27, in the main session, about
`plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-2-llgr-egress.md` (D20). The agent
that wrote this record did not see the exchange: it has his words and the
proposal from the main session's brief.

He was told that other implementations withhold a long-lived stale route by
default from a neighbor that did not advertise LLGR, and that Junos and Nokia
make RFC 9494 Section 4.6 opt-in. This record does not verify that statement for
Junos or Nokia. For FRR 10.7.1 the withholding is a Fact of
`docs/architecture/testing/interop.md`. His words:

> ok so let's allow what people expect

The main session then proposed:

> - A long-lived stale route is withdrawn from an internal neighbor that did not
>   advertise LLGR. Until now Ze sent it with NO_EXPORT and LOCAL_PREF 0.
> - A setting, off by default and inheritable from a group:
>   `bgp { peer B { session { advertise-llgr-stale enable; } } }`. With it, such a
>   neighbor gets the route with NO_EXPORT and LOCAL_PREF 0 (Section 4.6).
> - Configuring it for an external neighbor is refused.
> - It is not under `graceful-restart`, because writing that container makes Ze
>   advertise code 64.
> - Neighbors that advertised LLGR, and external neighbors without it, behave as
>   today. LLGR_STALE stays protected.

(The list is the brief's, shortened.) His answer:

> yes following your recommandation

What it decides: the default follows RFC 9494 Section 4.3, "The route SHOULD NOT
be advertised to any neighbor from which the Long-Lived Graceful Restart
Capability has not been received." Section 4.6, "Optional Partial Deployment
Procedure", is used only where the operator writes the setting.

## A group with a listen range

Thomas was asked on 2026-12-27:

> Should Ze accept `advertise-llgr-stale enable` on a listen-range group, and
> withhold stale routes from any member that turns out to be external?

His answer:

> Accept the group

What it decides: the commit accepts the group, although the AS of a member is
known only when that member connects. A member that turns out to be external and
did not advertise LLGR never gets a long-lived stale route. A single peer that
the configuration shows to be external is still refused.

This narrower reading of "any member that turns out to be external" is the
design's, not his words. An external member that advertised LLGR gets the route,
as RFC 9494 Section 4.3 allows and as `LLGREgressFilter` does.

The design adds that Ze logs why it withholds, once per session of that member.
That detail is the design's, not his words.

## What stands

What it leaves standing: the ruling of 2026-10-14 on NO_EXPORT
(`plan/records/ruling-llgr-no-export-survives-send-community.md`). It binds each
route that the setting sends. The ruling of the same day on LLGR_STALE
(`plan/records/ruling-llgr-stale-preserved-unconditionally.md`) is unchanged.
