---
journal: conflicting-feature-contracts 2026-12-23
topic: BGP
feature: dynamic-peer-groups
---

## Before

A single BGP peer could have an address inside the range of a dynamic group. The peer kept its own session and settings while Ze ran it. When Ze did not run the peer, the group admitted the neighbor, without the peer's own password and filters.

## After

An address belongs to a single peer or to a dynamic group, never to both. `ze config validate`, a commit and a reload refuse a configuration where the address of a peer is inside a group's range, and name the peer, its address, the group, the range and the command that removes the peer. `create bgp peer` refuses an address a running group accepts, and a reload refuses a range that contains the address of a peer that command added. `ze start` stops with the same refusal. The revert of a confirmed commit is never refused: when the range it brings back contains the address of a created peer, Ze removes that peer, which stays removed, and logs `doctor-bgp-created-peer-removed` with the command that creates it again. To keep a peer beside the group, write the range as prefixes, or as an address group, that leave its address out; the refusal names the member of the range to change. `ze doctor` reports the overlap as `doctor-bgp-peer-in-dynamic-range`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
