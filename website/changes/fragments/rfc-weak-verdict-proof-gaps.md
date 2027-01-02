---
spec: rfc-weak-verdict-proof-gaps
topic: IPsec
feature: ikev2-engine
pages: docs/guide/ipsec.md, docs/features/bgp-protocol.md
compare: none: searched docs/comparison.md and website/compare/ for rebind, NAT port, sa-init, EVPN length, own next hop, accept-own, error code 0, OPEN Message Error, RFC 7296, 7611, 7432, 9136, and 1332; no comparison page describes these faults
checked: website/compare/bgp.md, website/compare/nos.md, website/compare/nos/routing.md, website/developers/index.md, website/labs/ipsec-interop/index.html
found-by: rfc-check
---

## Before

A peer whose NAT moved it to a new port could lose its tunnel, because Ze answered a repeated request at the old port. A half-open IKE SA answered any `IKE_SA_INIT` that carried its SPI, and an answer for an unknown IKE SA let the kernel pick its source address. Ze accepted EVPN routes with an impossible Length field, elected a route whose next hop was an address of its own interface when no BGP session used that address (so an own VPN route could come back into its source VRF), and sent BGP error code 0 when a plugin refused an OPEN without giving a code.

## After

Ze answers an established IKE SA request at the address and port the request came from, and from the address and port it arrived on, after authenticating a repeat from any source other than the stored endpoint. A half-open IKE SA answers only an exact repeat of the opening message (and counts `sa-init-not-a-repeat` otherwise), and an answer for an unknown SA leaves from the address the message arrived on. A malformed EVPN route length resets the session and logs the error. `bgp-rib` receives every non-link-local interface address of each BGP network instance and excludes routes whose next hop is one of them, so routers sharing an anycast or VRRP address do not use routes of each other that name it. A plugin OPEN refusal without a code now sends OPEN Message Error.

## Corrects

none

## Exposure

On a Ze responder that answers IKE while a handshake was open, a stranger knowing or guessing the SPI could trigger an `IKE_SA_INIT` reply toward a chosen address. An unauthenticated repeat from a new source address now must pass the integrity check before Ze answers it.

## Upstream

none

## Asked by

none
