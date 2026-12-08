# A `show bgp` peer row carries `peer` for the name and `address` for the IP

Thomas Mangin, 2026-11-24, in the interview on the open questions of the
release-fix specs, recorded by commit `8be63d3119` ("plan: record owner
decisions on 35 release-fix specs"). His spoken answers were not kept; the
words below are the wording that commit recorded as his decision, in the
`## Owner decisions (2026-11-24)` table of
`plan/release/fixes/spec-show-bgp-one-name-for-the-peer-address.md`:

> | `peer` vs `address` field names across all five `show bgp` peer-row commands | Carry both fields with distinct meanings on all five commands (`show bgp`, `show bgp peer statistics`, `show bgp rs peers`, `show bgp peer capabilities`, `show bgp health`): `peer` holds the configured peer name (for example `"edge1"`) and `address` holds the peer's IP address (for example `"192.0.2.1"`). |

What it decides: every peer row of those answers carries both facts, each
under one key with one meaning: `peer` is the configured peer name and
`address` is the peer's IP address. Two of the five paths it names became pipe
operations on 2026-12-06 (`show bgp | capabilities`, `show bgp | statistics`;
`docs/architecture/api/commands.md`, Design decisions); their rows are
unchanged, so the decision applies to them as written. Whether the key `name`
those rows hold today is retired is not part of it: the spec above puts that
to Thomas.
