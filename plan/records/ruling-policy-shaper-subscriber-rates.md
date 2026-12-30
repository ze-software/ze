# Subscriber shaping policies, direction names, and RADIUS rate attributes (C-1)

Thomas Mangin, 2026-12-30, resolving **C-1** in
`plan/post-release/features/spec-pppoe-vpp-dataplane.md` (shared with
`plan/post-release/features/spec-vpp-subscriber-shaping.md`).

## His words

Asked about C-1 (starting from Option A on `l2tp shaper`, renaming
`default-rate` and `qdisc-type`):

> "A if you have upload reate should you not have download-rate ? (download far from here, upload here to far)"

Followed by:

> "lgtm"
>
> "should the shaper not be a policy ?"

Shown `policy { shaper <name> { mode ...; download-rate ...; upload-rate ...; } }`
referenced from `pppoe` and `l2tp`, and asked "How we apply it when it comes
from radius?" / shown `Filter-Id = "shaper:<name>"` alongside direct
`Filter-Id = "rate:..."` and `Mikrotik-Rate-Limit`:

> "ok"

Asked "Is there not a way to pass the speed directly via radius?" and shown
`Filter-Id = "rate:..."`, `Mikrotik-Rate-Limit`, and
`WISPr-Bandwidth-Max-Down` / `WISPr-Bandwidth-Max-Up`:

> "suupport it too"

(Voice/chat-transcribed: `"upload reate"` is `"upload-rate"`; `"suupport"` is `"support"`.)

## What was settled

1. **Named shaper policies under `policy`.** Replace singleton
   `l2tp { shaper { qdisc-type; default-rate; upload-rate; } }` with named
   policies augmented onto `/policy:policy`:
   `policy { shaper <name> { mode tbf | htb | policer; download-rate <rate>; upload-rate <rate>; } }`
   (`mode` defaults to `tbf`; `download-rate` is mandatory; `upload-rate` is
   optional and defaults to `download-rate`). Because Ze is pre-release, replace
   the old `l2tp shaper` container form cleanly with no compatibility shim.
2. **Subscriber-perspective directions.**
   - `download-rate`: router to subscriber (egress/TX on `pppN` or VPP
     `pppoe_session`).
   - `upload-rate`: subscriber to router (ingress/RX on `pppN` or VPP
     `pppoe_session`).
3. **Transport bindings.** `l2tp { shaper <name>; }` and
   `pppoe { shaper <name>; interface <if> { shaper <name> | none; } }` (`none`
   on a `pppoe interface` opts out of the global default, matching
   `class-of-service`). Commit-time verification checks each consumer's
   referenced policy `mode` against its backend (exact-or-reject: VPP accepts
   `policer` today and refuses `tbf`/`htb` until
   `plan/post-release/features/spec-vpp-subscriber-shaping.md` enables VPP
   `tbf`; kernel accepts `tbf`, `htb`, and `policer`). Co-configured kernel
   L2TP (`mode tbf`) and VPP PPPoE (`mode policer`) run side by side on the
   same router (AC-26).
4. **RADIUS application (Access-Accept and CoA).**
   - **Named policy:** `Filter-Id = "shaper:<name>"` looks up
     `policy shaper <name>` in the shared shaper policy registry (mirroring
     `cos:<profile>` in `internal/core/cos`), coexisting with `cos:<profile>`
     in multi-valued `Filter-Id`. Unknown policy names, backend-incompatible
     `mode`s, or conflicting rate/shaper attributes in the same packet (e.g.,
     both `shaper:<name>` and `rate:`) are refused (`CoA-NAK` with RFC 5176
     Error-Cause `407`; Access-Accept rate install refused before forwarding
     opens).
   - **Direct speeds (no per-speed `policy shaper` required):**
     - Existing `Filter-Id` (`"rate:<down>/<up>"`, `"<down>/<up>"`,
       `"rate:<sym>"`, `"<sym>"`) and `Mikrotik-Rate-Limit` VSA (Vendor 14988,
       Type 8).
     - **New:** `WISPr-Bandwidth-Max-Up` (Vendor 14122, Type 7, `uint32` bps)
       and `WISPr-Bandwidth-Max-Down` (Vendor 14122, Type 8, `uint32` bps) per
       standard FreeRADIUS `dictionary.wispr`, in both Access-Accept and CoA.
   - Direct speeds override `download-rate` and `upload-rate` using the
     enforcement `mode` of the interface/transport's `policy shaper` (or the
     backend default when unconfigured: `policer` on VPP today, `tbf` on
     kernel).
   - **Precedence:** RADIUS CoA > RADIUS Access-Accept > per-interface
     `pppoe interface <if> shaper` > transport default (`pppoe shaper` /
     `l2tp shaper`) > unconfigured (no rate limit).

## Follow-up rulings (2026-12-30)

Thomas approved the recommended option for each of the four remaining C-1
implementation questions:

1. **Kernel `mode policer`:** implement Linux TC egress policing on `pppN` now so
   `mode policer` truly polices both directions on kernel.
2. **Schema leaves:** keep `policy shaper <name>` rate-only (`mode`,
   `download-rate`, `upload-rate`) with automatic per-backend burst calculation
   rather than exposing optional burst leaves now.
3. **Reload behavior:** editing `policy shaper <name>` or changing
   `pppoe`/`l2tp` `shaper <name>` applies to new sessions only (matching existing
   `l2tp shaper`); already-running sessions change only via RADIUS CoA.
4. **One-sided WISPr attributes:** when RADIUS sends only one of
   `WISPr-Bandwidth-Max-Down` or `WISPr-Bandwidth-Max-Up`, apply the sent
   direction and leave the omitted direction from the configured `policy shaper`
   (or unlimited if none is configured).
