---
spec: firewall-vpp-apply-before-connect
topic: Firewall
feature: vpp-firewall-backend
pages: docs/guide/vpp.md, docs/guide/firewall.md, docs/features/interfaces.md, docs/guide/pppoe.md, docs/guide/traffic-control.md
compare: none: VPP is not presented as supported in docs/comparison.md, website/compare/bgp.md, or website/compare/nos.md
checked: website/labs/index.html, website/labs/vpp-dataplane/index.html
---

## Before

With `firewall { backend vpp; }`, Ze brought VPP links admin up during the
interface stage before the firewall bound any ACLs, leaving an unfiltered
forwarding window at boot, after every VPP restart, and on commits that added
new interfaces or tunnels without changing firewall rules. Committing firewall
or traffic-control configuration while VPP was disconnected stalled for up to
10 seconds under the reconcile lock and failed instead of queuing the change.

## After

When `firewall { backend vpp; }` is active, Ze keeps VPP interfaces, VLANs,
tunnels, and PPPoE subscriber sessions closed until the firewall binds their
ACLs (with parents raised before VLANs and waiting tunnels protected by a
`ze-hold/deny` ACL until released). Firewall and traffic-control commits made
while VPP is disconnected succeed immediately, surface `doctor-firewall-pending`
or `doctor-traffic-pending`, and apply automatically when VPP connects; if VPP
later refuses a queued firewall commit, Ze restores the previous firewall so
waiting links come up without locking out management access and reports
`doctor-firewall-late-refusal`. Unanswered firewall applies retry every 30
seconds without withdrawing routing adjacencies, while answered refusals stop
retrying and publish `interface/down`.

## Corrects

none

## Exposure

Routers configured with `firewall { backend vpp; }` previously forwarded
unfiltered traffic over newly created or restarted VPP links (and tunnels)
until the firewall apply finished. Routers using `firewall { backend kernel; }`
or running without a VPP firewall were unaffected. Links already up in an
external VPP before Ze connects, and links already up during a manual firewall
plugin restart, remain documented outside this hold.

## Upstream

none

## Asked by

none
