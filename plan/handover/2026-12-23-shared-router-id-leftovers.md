# Handover: what is left of the shared router-id default

Commit `fa3f2bc0cc` made Ze accept, by default, a second session whose neighbor
presents a router-id that another neighbor of the same AS already uses, and warn
(`doctor-bgp-router-id-shared`). Decision: `plan/records/ruling-shared-router-id-default.md`.

The change is complete and tested. In a clean checkout of that commit on the
`claude` server, these pass: the `bgp-vpn-frr` lab, `redistribute-as112-announce`
and `shared-router-id-default-warns`. Three items remain, and no spec owns them.

| # | Item | What to do | Waits on |
|---|------|------------|----------|
| 1 | Lint of the three packages has given no result: two runs timed out, one lost its Go cache | Run `./le go lint run scope "./internal/component/bgp/config ./internal/component/bgp/reactor ./internal/test/fixture"`, or read the lint part of the next `./le push check`. Fix any finding on this change | a Mac token |
| 2 | The news fragment `website/changes/fragments/shared-router-id-default.md` is written and untracked | Commit it as it is. The committed `./le commit create` refuses its `change:` key | the commit that adds the `change` key to `internal/le/commit/newsfragment.go` |
| 3 | The audit verdict of RFC6286-2.1-1 is stale: `GlobalsFromTree` changed in this commit | Re-judge it with the `ze-rfc-audit` skill in an independent agent, then stamp it with `./le rfc audit-stamp` and run `./le rfc update` | the commit of the MD5 password length check in `parsePeerSettings`, which the same verdict covers |

CI run 51225868302 reported two more, also from this session's commits. Neither
changes behavior. The session named `green`, which works on the CI findings, took
both on 2026-12-23: check `git log` on the two files before touching them.

| # | Finding | Fix |
|---|---------|-----|
| 4 | Lint `rangeValCopy` in `sharedRouterIDWarnings` (`internal/component/bgp/reactor/routerid_shared_test.go`): each step copies 160 bytes | Keep the answer of `report.Warnings()` in a variable and range over its index |
| 5 | The arch enumeration check on `operations` in `internal/le/interoplab/bgp/register_teraplane.go`: it takes `commit` and `delete` for Ze's CLI verbs | Put `// enumeration: exempt (these are the words of Teraplane's own teractl command, not Ze's CLI verbs)` above the function |

Remove this file once all five have landed.
