---
spec: vrf-4d-bfd
topic: BFD
feature: bfd-liveness-detection
pages: docs/guide/bfd.md, docs/guide/config-editor.md, docs/guide/health-checks.md, docs/guide/network-instances.md, docs/guide/static-routes.md
compare: website/compare/nos.md
checked: website/compare/nos/routing.md, website/use-cases/igp-edge/index.md, docs/guide/command-reference.md, docs/guide/policy-routing.md
---

## Before

Configured BFD sessions used the leaf `vrf` in configuration, JSON output, CLI columns, and the Prometheus label `ze_bfd_sessions{vrf=...}`, which only updated when an operator ran `show bfd` and retained stale counts after sessions went down or disappeared. Running `show bfd | limit address <peer>` returned a single arbitrarily chosen session when the same peer address existed in multiple network instances or on multiple links. Static routes inside a named network instance could not enable BFD at all, and an authenticated peer that remained silent for more than twice the Detection Time while incrementing its sequence numbers was permanently rejected until the session was recreated. When a Linux VRF device or a default-instance bound interface was deleted and recreated with a new kernel ifindex, BFD either stopped the loop and closed all client subscriptions (forgetting client sessions and allocating new discriminators) or left default-instance interface-bound sockets deaf until Ze restarted, and local discriminators were only unique per loop rather than system-wide.

## After

BFD sessions now use `network-instance` across configuration (`single-hop-session` and `multi-hop-session`, with `vrf` rejected at validation), `show bfd` JSON and table columns, and the `network_instance` label on `ze_bfd_sessions`. The `ze_bfd_sessions` gauge is pushed immediately on session creation, state transition, and removal so Prometheus scrapes reflect live state without running `show bfd`. `show bfd | limit address <peer>` returns every matching session across all network instances and links in deterministic order. Static route next hops inside a named network instance now accept `bfd { profile <name>; }`, opening a single-hop BFD session in the route's instance (using global profiles, moving on instance rename, and raising `doctor-static-bfd-untracked` if BFD refuses a session at apply time). All BFD loops share one system-wide local discriminator allocator (RFC 5880 §6.3), authenticated sessions reset `bfd.AuthSeqKnown` after twice the Detection Time without an accepted packet (RFC 5880 §6.8.1), and deleting or recreating a Linux VRF device or bound default-instance interface replaces only the underlying sockets while keeping the loop, sessions, discriminators, counters, and client subscriptions alive (`show bfd` lists waiting sessions as `down`, suppresses TX signing while the device is absent, and raises `doctor-bfd-instance-loop` until the device returns).

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
