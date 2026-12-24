---
spec: vpp-reply-deadline-iface-fib-static
topic: VPP
feature: interfaces
pages: docs/guide/vpp.md, docs/guide/environment-variables.md, docs/guide/static-routes.md, docs/guide/command-reference.md, docs/guide/health-checks.md, docs/features/interfaces.md
compare: none: website/compare/nos.md says only that Ze has a VPP backend, docs/comparison.md does not name VPP, and neither says anything about a VPP that does not answer
---

## Before

Ze waited without end for an answer of VPP. When VPP accepted a request for an interface or for a static route and then went silent, the commit never ended, and every later commit waited behind it.

A route that VPP did not take was only a line in the log: `show fib vpp` and `ze show doctor` did not name it.

When a commit was refused after VPP had taken its interfaces, Ze could put them into VPP again at the next start of VPP.

## After

Ze waits at most 10 seconds for one answer of VPP. `ze.vpp.reply-timeout` sets the limit, from 1 to 60 seconds, and it cannot be switched off. The firewall, `traffic control` and `fib vpp` keep a limit of their own.

- **Interfaces.** The commit fails, says that VPP did not answer and what to do, and is undone. When VPP does not answer the undo either, `ze show doctor` reports `doctor-iface-vpp-restore`, and Ze puts the earlier configuration back when VPP is connected again or at the next interface commit.
- **Routes of `fib vpp`.** `show fib vpp` lists each route that VPP did not take, with `skipped` and the reason, and `ze show doctor` reports `doctor-fib-vpp-route-failed`.
- **Static routes in a named table.** The commit succeeds after one wait. `show rib static | skipped` lists the routes that VPP does not have, `ze show warnings` reports `doctor-static-vpp-timeout`, and Ze sends them again at the next commit that concerns them and when VPP is connected again.

Three counters count the missing answers: `ze_iface_backend_timeouts_total`, `ze_fibvpp_reply_timeouts_total` and `ze_static_vpp_reply_timeouts_total`.

VPP comes after the first release. The first release does not support it.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
