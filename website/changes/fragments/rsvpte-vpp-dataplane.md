---
spec: rsvpte-vpp-dataplane
topic: RSVP-TE
feature: mpls-ldp-rsvp-te
pages: docs/architecture/testing/interop.md, docs/guide/dataplane-features.md, docs/guide/rsvp-te.md
compare: none: no comparison matrix or data file covers RSVP-TE facility-backup bypass gating or VPP transit swap forwarding
checked: docs/guide/mpls.md
---

## Before

On `interface { backend vpp; }`, `rsvp-te { bypass ... }` passed `ze config validate`, commit, and reload without warning and failed only later at runtime when `fib-vpp` rejected private-table label pushes. Starting `rsvp-te` on VPP also failed when `router-id` was not yet assigned on a Linux LCP TAP at startup (`EADDRNOTAVAIL`), VPP v26.06 dropped outbound IPv4 Router Alert packets on LCP TAPs in `ip4-punt`, and `fib-vpp` left recursive MPLS swaps over plain neighbor routes unresolved (`dpo-drop mpls`).

## After

`rsvp-te bypass` requires `interface { backend kernel; }`: Ze refuses `rsvp-te bypass` under `interface { backend vpp; }` at `ze config validate`, commit, reload, and `ze doctor` (`doctor-dataplane-mismatch`) naming `/rsvp-te/bypass` and `set interface backend kernel`, hides `rsvp-te bypass` from VPP CLI completion, and excludes only `rsvp-te/bypass` at `ze start` while head-end `rsvp-te tunnel ... fast-reroute` remains accepted on VPP. `rsvp-te` retries raw protocol-46 socket binding across `EADDRNOTAVAIL` until LCP TAP addresses appear, `fib-vpp` resolves directly connected normal next-hop interfaces on MPLS swaps so VPP MPLS table 0 swaps forward over `VNET_LINK_MPLS` adjacencies, and VPP v26.06 patch `0113` redirects outbound `ip4-punt` frames from LCP host TAPs to their paired physical interface so RSVP-TE transit signaling and `0x8847` label swaps forward end-to-end on real VPP.

## Corrects

none

## Exposure

none

## Upstream

FD.io VPP v26.06 `lcp_itf_pair_add` (`src/plugins/linux-cp/lcp_interface.c`) registered `ip4_punt_redirect_add_paths` only for `phy -> host` and omitted `host -> phy` on LCP host TAPs, dropping outbound IPv4 Router Alert packets in `ip4-punt`; fixed in Ze's Apache-2.0 patch `0113`.

## Asked by

none
