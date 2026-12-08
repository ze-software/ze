# `| resolve` and `| origin` keep the raw IP as the key and decorate inside the row

Thomas Mangin, 2026-11-24, in the interview on the open questions of the
release-fix specs, recorded by commit `8be63d3119` ("plan: record owner
decisions on 35 release-fix specs"). His spoken answers were not kept; the
words below are the wording that commit recorded as his decision, in the
`## Owner decisions (2026-11-24)` table of
`plan/release/fixes/spec-show-bgp-operators-over-identity-keyed-rows.md`:

> | `\| resolve` and `\| origin` decoration shape on identity-keyed maps | Keep the raw IP address as the map key and inject `<key>-name` / `<key>-origin` inside each row object. |

The commit body summarises it as "keep raw IP map keys with in-row decoration
for resolve/origin".

What it decides: on an answer whose rows sit under a map keyed by the peer's
IP address, `| resolve` and `| origin` leave the key as the raw address and
write their decoration inside the row that key names, under a name derived
from the key. It does not decide whether such an answer stays a keyed map:
the rulings of 2026-12-07 (`plan/records/ruling-cli-structured-tree-and-pipes.md`)
restructure the `show bgp` answers after the release, and the spec above reads
the two together (its D-0 and D-0b). Its D-3 reads `<key>-origin` as the
shorthand of the origin decoration under the key's name.
