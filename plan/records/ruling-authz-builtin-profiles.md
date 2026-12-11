# Ruling: Ze provides the built-in admin and read-only profiles

- **Date:** 2026-12-09
- **Owner:** Thomas Mangin
- **Context:** `docs/guide/authorization.md` promised two built-in profiles, `admin` and `read-only`, that a user, a TACACS+ privilege level or the RADIUS `default-profile` could name without defining them. The code declared both (`builtinAdminProfile`, `builtinReadOnlyProfile` in `internal/component/authz/authz.go`) but no shipped path installed them: every caller was a test, and the store the configuration built held only the operator's profiles (`plan/journal/unwired-feature.md`, row of 2026-09-05). A user or TACACS+ mapping naming `read-only` without defining it was refused at commit by the leafref to `system authorization profile`, and a RADIUS Filter-Id or `default-profile` of `read-only` matched no profile. The reachability audit (`plan/handover/2026-12-09-reachability-audit-fixes.md`, section 1 item 3) put the choice to the main session: install the built-ins as the page promises, or move them into the tests and correct the page.

## Decision

The main session recommended: "Ze provides the built-in admin and read-only profiles as docs/guide/authorization.md promises; an operator profile with the same name replaces the built-in." Thomas's answer, as voice-transcribed:

> "ok"

The main session read it as approval of that recommendation as written.

## What this requires

1. Every authorization store the configuration builds holds the built-in `admin` and `read-only` profiles, beside the operator's own.
2. A profile the operator defines under the name `admin` or `read-only` replaces the built-in one; a built-in never overrides an operator definition.
3. A user's `profile`, a `tacacs-profile`'s `profile` and the RADIUS `default-profile` accept a built-in name with no definition, and commit still refuses a name that is neither defined nor built in, listing the names it accepts.
4. Naming a built-in profile puts authorization in use, as defining a profile does: the store exists, and a user with no applicable profile is denied.
5. The built-in names are declared once, in the authz component. The config engine reaches them through the `authz-profile` reference source and never names them itself.
