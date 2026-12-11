---
journal: unwired-feature 2026-09-05
topic: RBAC
found-by: review
---

## Before

The authorization guide promised two built-in profiles, `admin` and
`read-only`, that could be named without defining them, but Ze did not
provide them. Naming `read-only` on a local user or a TACACS+ privilege level
without defining it was refused at commit. On a box that authenticated by
RADIUS and defined or named no profile, a RADIUS login was allowed every
command whatever its Filter-Id said: `Filter-Id = read-only`, or a name Ze
does not hold, could clear counters and change the configuration.

## After

Every configuration that uses authorization holds the built-in `admin` and
`read-only` profiles. A user's `profile`, a `tacacs-profile`'s `profile` and
the RADIUS `default-profile` accept them with no definition, editor completion
offers them, and a profile the operator defines under the same name replaces
the built-in one. The built-in `read-only` allows operational commands except
`restart`, `kill`, `clear` and `debug`, and refuses every configuration
change. Commit still refuses a profile name that is neither defined nor built
in, and lists the names it accepts.

A RADIUS login is judged by the profiles its Filter-Id names even on a box
with no authorization configured: `admin` and `read-only` act as built in,
and any other name grants nothing and is reported in `ze show errors` under
`doctor-authz-profile-unknown`.

## Corrects

none

## Exposure

A box that authenticated operators by RADIUS and had no `system
authorization` profile defined or named gave every RADIUS login every
command, whatever profile its Filter-Id named. A user the RADIUS server
classed as `read-only`, or sent a profile name Ze does not hold, could run
`clear`, `restart` and any configuration change. A box that defined at least
one profile under `system authorization` was not exposed.

## Upstream

none

## Asked by

none
